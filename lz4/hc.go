// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

// parser is what a level of LZ4 HC does.
type parser int

const (
	lazy    parser = iota // SPEC-HC.md
	optimal               // SPEC-OPT.md
	tree                  // SPEC-OPT.md, up to v1.8.0
	mid                   // SPEC-MID.md
)

// settings are those of a level. enough is the length that the optimal parsers take
// without looking further, and small the tries of their small searches.
type settings struct {
	parser               parser
	tries, enough, small int
	runs                 bool
}

func (r Release) level(level int) settings {
	switch {
	case r < R124:
		if level < 1 {
			level = 9
		}
		return settings{tries: 1 << (min(level, 17) - 1)}
	case r < R125:
		if level < 1 {
			level = 8
		}
		return settings{tries: 1 << min(level, 16)}
	case r < R128 && level < 1:
		level = 8
	case level < 1:
		level = 9
	}
	if r < V1_7_5 {
		return settings{tries: 1 << (min(level, 16) - 1)}
	}
	if r < V1_8_1 {
		switch {
		case level < 10:
			return settings{tries: 1 << (level - 1)}
		case level == 10 && r == V1_7_5:
			return settings{tries: 32768}
		case level == 10:
			return settings{tries: 4096}
		case level == 11:
			return settings{parser: tree, tries: 128, enough: 128}
		case level > 12 && r == V1_7_5:
			return settings{parser: tree}
		case r == V1_7_5:
			return settings{parser: tree, tries: 1024, enough: 4096}
		}
		return settings{parser: tree, tries: 1024, enough: 4095}
	}
	switch {
	case level <= 2 && r >= V1_10_0:
		return settings{parser: mid}
	case level == 1:
		return settings{tries: 2}
	case level < 10:
		return settings{tries: 1 << (level - 1), runs: level == 9 || level == 8 && r < V1_8_2}
	case level == 10:
		return settings{parser: optimal, tries: 96, enough: 64, small: 1, runs: true}
	case level == 11:
		return settings{parser: optimal, tries: 512, enough: 128, small: 2, runs: true}
	case r < V1_8_2:
		return settings{parser: optimal, tries: 8192, enough: 4095, runs: true}
	}
	return settings{parser: optimal, tries: 16384, enough: 4095, small: 64, runs: true}
}

// CompressHC is LZ4_compress_HC and what it was called before: it appends the
// compressed form of src to dst. Its levels are 1 to 12, of older releases up to 17;
// SPEC-HC.md has a table. Any other is taken as the default or as the highest.
//
// It panics if src is longer than 2113929216 bytes. The spare capacity of dst must
// not overlap src. It is safe for concurrent use.
func (v Version) CompressHC(dst, src []byte, level int) []byte {
	if len(src) > maxInput {
		panic("lz4: input too long")
	}
	o := output{src: src, dst: dst, limit: noLimit, release: v.Release.orLatest()}
	v.compressHC(&o, o.release.level(level))
	return o.dst
}

// CompressHCDestSize is LZ4_compress_HC_destSize, which v1.8.0 added: it compresses as
// much of the start of src as fits in size bytes, and returns how much that was.
func (v Version) CompressHCDestSize(dst, src []byte, size, level int) (out []byte, used int) {
	if len(src) > maxInput {
		panic("lz4: input too long")
	}
	if size < 1 {
		return dst, 0
	}
	o := output{src: src, dst: dst, limit: noLimit, fill: true, release: v.Release.orLatest()}
	o.limited(size)
	if o.release < V1_8_1 {
		level = min(level, 10)
	}
	v.compressHC(&o, o.release.level(level))
	return o.dst, o.at
}

func (v Version) compressHC(o *output, set settings) {
	switch set.parser {
	case tree:
		t := matchers.Get().(*matcher)
		defer matchers.Put(t)
		t.prepare(v, set)
		t.compress(o, 0)
	case mid:
		t := midPool.Get().(*midTables)
		defer midPool.Put(t)
		t.prepare(v)
		t.compress(o, 0, 0)
	default:
		f := finders.Get().(*finder)
		defer finders.Put(f)
		f.prepare(o.src, v, set)
		defer f.done()
		f.compress(o, set)
	}
}

func (f *finder) compress(o *output, set settings) bool {
	n := len(o.src) - o.at
	switch {
	case n < 12 || n == 12 && (set.parser == lazy || f.release >= V1_11_0):
	case set.parser == optimal:
		f.optimal(o, set)
	default:
		f.lazy(o)
	}
	_, ok := o.end()
	return ok
}

// margin is how far before the end the last search is.
func (r Release) margin() int {
	if r < V1_8_2 {
		return 13
	}
	return 12
}

func (f *finder) lazy(o *output) {
	last := len(f.buf) - f.release.margin()
	none := match{}
	second := 0
	if f.release < V1_7_3 {
		second = 1
	}

	p := o.at
	if f.release < V1_8_1 {
		p++
	}
	for p <= last && !o.full {
		a := f.find(p, p, minMatch-1)
		if a == none {
			p++
			continue
		}
		p = f.weigh(a, last, second, o)
	}
}

// weigh is steps 1 and 2 of SPEC-HC.md for a match of the outer search. It returns
// where that goes on.
func (f *finder) weigh(a match, last, second int, o *output) int {
	none := match{}
	cut := func(a, b match) match {
		a.length = min(a.length, b.start-a.start)
		return a
	}
	spare := a
	for {
		b := none
		if a.end() <= last {
			b = f.find(a.end()-2, a.start+second, a.length)
		}
		if b == none {
			o.add(a)
			return a.end()
		}
		if spare.start < a.start && b.start < a.start+spare.length {
			a = spare
		}
		if b.start-a.start < 3 {
			a = b
			continue
		}

		for {
			if gap := b.start - a.start; gap < 18 {
				if n := min(a.length, 18, gap+b.length-minMatch) - gap; n > 0 {
					b.start += n
					b.length -= n
				}
			}
			c := none
			if b.end() <= last {
				c = f.find(b.end()-3, b.start, b.length)
			}
			if c == none {
				o.add(cut(a, b))
				o.add(b)
				return b.end()
			}
			if c.start < a.end() {
				b = c
				continue
			}
			if c.start < a.end()+3 {
				if n := a.end() - b.start; n > 0 {
					b.start += n
					b.length -= n
					if b.length < minMatch {
						b = c
					}
				}
				o.add(a)
				spare, a = b, c
				break
			}
			o.add(cut(a, b))
			a, b = b, c
		}
	}
}
