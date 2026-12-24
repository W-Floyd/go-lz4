// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"encoding/binary"
	"math/bits"
	"sync"
)

// smallInput is the longest that gets the table with more entries.
const smallInput = 65546

const maxAcceleration = 65537

// entry is how positions map to the table, "entry number" of SPEC-FAST.md.
type entry int

const (
	four entry = iota
	five
	fourBig
	fiveBig    // of v1.7.3 on
	fiveBigOld // of r129
)

func (h entry) number(buf []byte, p int, shift uint) uint32 {
	switch h {
	case four:
		return load32(buf, p) * 2654435761 >> (32 - shift)
	case five:
		return uint32(load64(buf, p) << 24 * 889523592379 >> (64 - shift))
	case fourBig:
		return bits.ReverseBytes32(load32(buf, p)) * 2654435761 >> (32 - shift)
	case fiveBig:
		return uint32(binary.BigEndian.Uint64(buf[p:]) >> 24 * 11400714785074694791 >> (64 - shift))
	}
	return uint32(binary.BigEndian.Uint64(buf[p:]) << 24 * 889523592379 >> (64 - shift))
}

type fast struct {
	table []int32 // a power of 2
	entry entry
	shift uint // the binary logarithm of its length
	far   int  // the largest distance

	release Release
	halved  bool // the lengths of r118 to r124 on 64-bit ARM

	fill bool // with a limit, take what fits of the input
	used int  // of buf, then

	target *target
}

var fasts = sync.Pool{New: func() any { return new(fast) }}

// set chooses the table for an input, or that for blocks of a stream if it is large. All
// its entries are then as if never written.
func (f *fast) set(v Version, small bool) {
	r := v.Release.orLatest()
	f.release = r
	f.shift = uint(v.memoryUsage() - 2)
	if small {
		f.shift++
	}
	f.far = v.maxDistance()
	f.entry = v.entry(small)
	f.fill = false
	f.halved = v.halved()
	if size := 1 << f.shift; cap(f.table) < size {
		f.table = make([]int32, size)
	} else {
		f.table = f.table[:size]
		clear(f.table)
	}
}

func (v Version) entry(small bool) entry {
	r := v.Release.orLatest()
	useFive := v.Machine != LittleEndian32 && r >= R129 && (!small || r < V1_7_3)
	switch {
	case v.Machine != BigEndian64 && useFive:
		return five
	case v.Machine != BigEndian64:
		return four
	case !useFive:
		return fourBig
	case r < V1_7_3:
		return fiveBigOld
	}
	return fiveBig
}

func (v Version) halved() bool {
	r := v.Release.orLatest()
	return v.Machine == ARM64 && r >= R118 && r < R125
}

// hide makes entries that were never written, and all others, hold nothing. Without it
// they hold position 0.
func (f *fast) hide() {
	for i := range f.table {
		f.table[i] = -1
	}
}

func (r Release) acceleration(a int) int {
	a = max(a, 1)
	if r < R129 {
		a = 1
	} else if r >= V1_9_3 {
		a = min(a, maxAcceleration)
	}
	return min(a, 1<<24) // against overflow
}

// CompressFast is LZ4_compress_fast: it appends the compressed form of src to dst. An
// acceleration below 1 is as 1, and from v1.9.3 on one above 65537 is as 65537. Before
// r129 the library had none, and it is taken as 1.
//
// It panics if src is longer than 2113929216 bytes. The spare capacity of dst must
// not overlap src. It is safe for concurrent use.
func (v Version) CompressFast(dst, src []byte, acceleration int) []byte {
	f := v.oneShot(src)
	defer fasts.Put(f)
	dst, _ = f.compress(dst, block{buf: src}, f.release.acceleration(acceleration), noLimit)
	return dst
}

// CompressDestSize is LZ4_compress_destSize, which r129 added: it compresses as much of
// the start of src as fits in size bytes, and returns how much that was.
func (v Version) CompressDestSize(dst, src []byte, size int) (out []byte, used int) {
	if size < 1 {
		return dst, 0
	}
	f := v.oneShot(src)
	defer fasts.Put(f)
	if size >= Bound(len(src)) {
		size = noLimit
	}
	f.fill = true
	dst, _ = f.compress(dst, block{buf: src}, 1, size)
	return dst, f.used
}

func (v Version) oneShot(src []byte) *fast {
	if len(src) > maxInput {
		panic("lz4: input too long")
	}
	f := fasts.Get().(*fast)
	small := len(src) <= smallInput
	f.set(v, small)
	if v.Machine == LittleEndian32 && !small {
		f.hide()
	}
	if small && v.loose() {
		f.far = maxDistance
	}
	return f
}

// Compress is LZ4_compress_default, and LZ4_compress of older releases. It is
// CompressFast with an acceleration of 1.
func (v Version) Compress(dst, src []byte) []byte { return v.CompressFast(dst, src, 1) }

// block is buf[start:], and what it can refer to begins at buf[low]. The last part of
// that, from buf[piece] on, lies directly before the block in memory.
type block struct {
	buf               []byte
	low, piece, start int
}

// compress returns false, and dst as it was, if the output is more than limit bytes.
func (f *fast) compress(dst []byte, b block, acceleration, limit int) ([]byte, bool) {
	src, low := b.buf, b.low
	n := len(src)
	from := len(dst)
	last := n - 11 // of the next probe
	if f.release < V1_8_2 {
		last--
	}
	gaps := acceleration << 6
	if f.release < R118 {
		gaps = 68
	}
	table, h, shift, far := f.table, f.entry, f.shift, f.far
	mask := uint32(len(table) - 1)
	written := b.start
	end := func() ([]byte, bool) {
		run := n - written
		if limit != noLimit && len(dst)-from+1+run+(run+240)/255 > limit {
			if !f.fill {
				return dst[:from], false
			}
			run = f.release.lastRun(limit - (len(dst) - from))
		}
		f.used = written + run
		return appendLiterals(dst, src[written:written+run], 0), true
	}
	if n-b.start <= 12 {
		return end()
	}

	table[h.number(src, b.start, shift)&mask] = int32(b.start)
	p := b.start + 1
	for {
		var q int
		// Search.
		gap, count := 1, gaps
		for {
			next := p + gap
			gap = count >> 6
			count++
			if next > last {
				return end()
			}
			slot := &table[h.number(src, p, shift)&mask]
			q = int(*slot)
			*slot = int32(p)
			if q >= low && p-q <= far && load32(src, q) == load32(src, p) {
				break
			}
			p = next
		}
		first := low
		if q >= b.piece {
			first = b.piece
		}
		for p > written && q > first && src[p-1] == src[q-1] {
			p--
			q--
		}
		if run := p - written; limit != noLimit && !f.fill && len(dst)-from+run+9+run/255 > limit {
			return dst[:from], false
		}

		for {
			length := minMatch + common(src, q+minMatch, p+minMatch, n-lastLiterals)
			if f.halved {
				length = f.halve(b, p, q)
			}
			if limit != noLimit && f.fill {
				room := limit - (len(dst) - from)
				run := p - written
				if 12+run+(run+240)/255 > room {
					return end()
				}
				if short := f.release.shorten(length, room-(1+run+(run+240)/255+2)); short < length {
					dst = appendSequence(dst, src[written:p], short, p-q)
					written = p + short
					return end()
				}
			} else if limit != noLimit && (length >= 19 || f.release < R118 || f.release >= R125) {
				run := p - written
				size := len(dst) - from + 1 + run + (run+240)/255 + 2
				more := (length - minMatch + 240) / 255
				if f.release < V1_9_2 {
					more = (length - minMatch) / 256
				}
				if size+6+more > limit {
					return dst[:from], false
				}
			}
			dst = appendSequence(dst, src[written:p], length, p-q)
			if f.target != nil && !f.target.begins(dst[from:]) {
				return dst[:from], false
			}
			p += length
			written = p
			if p >= n-11 {
				return end()
			}

			before := -1
			if f.release < V1_11_0 {
				table[h.number(src, p-2, shift)&mask] = int32(p - 2)
			} else {
				slot := &table[h.number(src, p-1, shift)&mask]
				before = int(*slot) + 1
				*slot = int32(p - 1)
				if before == 0 || before < b.piece && before+8 > b.piece {
					before = -1
				}
			}
			slot := &table[h.number(src, p, shift)&mask]
			q = int(*slot)
			*slot = int32(p)
			if before >= low && p-before <= far && load64(src, before) == load64(src, p) {
				q = before
			} else if q < low || p-q > far || load32(src, q) != load32(src, p) {
				p++
				break
			}
		}
	}
}

// shorten is "When a match is shortened" of SPEC-DESTSIZE.md, with room bytes left for
// the length and all after it.
func (r Release) shorten(length, room int) int {
	long := length - minMatch
	if r >= V1_8_2 && r < V1_9_2 {
		if long/256 > room-6 {
			return minMatch + 14 + 255*(room-8)
		}
	} else if k := room - 6; (long+240)/255 > k {
		return minMatch + 14 + 255*k
	}
	return length
}

// halve is the length of a match as r118 to r124 have it on 64-bit ARM, which look only
// at half of the last eight bytes they compare.
func (f *fast) halve(b block, p, q int) int {
	count := func(q, from, end int) int {
		x := common(b.buf, q, from, end)
		if x%8 >= 5 && from+x/8*8+8 <= end {
			return x/8*8 + 4
		}
		return x
	}
	end := len(b.buf) - lastLiterals
	seam := p + b.piece - q
	if q >= b.piece || seam >= end {
		return minMatch + count(q+minMatch, p+minMatch, end)
	}
	length := minMatch + count(q+minMatch, p+minMatch, seam)
	if p+length == seam {
		length += count(b.piece, seam, end)
	}
	return length
}
