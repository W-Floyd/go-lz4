// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"context"
	"slices"
)

// StreamHC is a Stream for LZ4 HC, as LZ4_compress_HC_continue. SPEC-HC-DICT.md
// describes it.
//
// After a block that was apart, the history is that block and what was adjacent to
// the one before. Before r124 the library has only adjacent blocks and no dictionary.
type StreamHC struct {
	version Version
	level   settings
	speed   bool
	history history
	finder  *finder
	mid     *midTables
	tree    *matcher
	dict    *StreamHC // that is attached
}

// NewStreamHC returns a StreamHC without history.
//
// At levels 11 and 12 of v1.7.5, a block whose history is apart has an output that
// depends on what was in memory behind the history, and cannot always be reproduced.
func (v Version) NewStreamHC(level int) *StreamHC {
	r := v.Release.orLatest()
	if r == V1_8_1 {
		level = max(level, 1)
	}
	s := &StreamHC{version: v, level: r.level(level)}
	switch s.level.parser {
	case tree:
		s.tree = new(matcher)
	case mid:
		s.mid = new(midTables)
	default:
		s.finder = new(finder)
	}
	s.Reset()
	return s
}

// Clone returns a copy, which goes on by itself. An attached dictionary is shared.
func (s *StreamHC) Clone() *StreamHC {
	c := *s
	c.history.buf = slices.Clone(s.history.buf)
	switch {
	case s.mid != nil:
		mid := *s.mid
		c.mid = &mid
	case s.tree != nil:
		tree := *s.tree
		tree.found = nil
		c.tree = &tree
	default:
		finder := *s.finder
		finder.path = nil
		c.finder = &finder
	}
	return &c
}

// FavorDecompressionSpeed is LZ4_favorDecompressionSpeed, which v1.8.2 added. It
// matters to levels 10 to 12. A StreamHC has it until it is told otherwise; with the
// library, much switches it off, see SPEC-OPT.md.
func (s *StreamHC) FavorDecompressionSpeed(on bool) {
	s.speed = on && s.level.parser == optimal && s.version.Release.orLatest() >= V1_8_2
}

// Reset removes the history, and the attached dictionary.
func (s *StreamHC) Reset() {
	s.dict = nil
	s.history.reset()
	switch {
	case s.mid != nil:
		s.mid.prepare(s.version)
		return
	case s.tree != nil:
		s.tree.prepare(s.version, s.level)
		return
	}
	f := s.finder
	f.prepare(nil, s.version, s.level)
	// Of what is not entered, the links can be seen.
	unknown := uint16(0)
	if f.release < V1_9_3 {
		unknown = maxDistance
	}
	for i := range f.link {
		f.link[i] = unknown
	}
}

// LoadDict makes the last 65536 bytes of dict the history, like LZ4_loadDictHC. The
// next block normally is apart from it.
func (s *StreamHC) LoadDict(dict []byte) {
	s.Reset()
	h := &s.history
	h.buf = append(h.buf, dict[max(0, len(dict)-maxHistory):]...)
	switch {
	case s.mid != nil:
		s.mid.loadDict(h.buf)
	case s.tree != nil:
		s.tree.piece(h.buf, 0)
		s.tree.next = 0
	default:
		s.enter()
	}
}

// AttachDict is LZ4_attach_HC_dictionary, which v1.8.2 added: s, which must have no
// history, uses that of dict, into which a dictionary was loaded. It must not change as
// long as s is in use, but any number of streams can use it at once.
func (s *StreamHC) AttachDict(dict *StreamHC) {
	s.dict = nil
	if len(dict.history.buf) > 0 {
		s.dict = dict
	}
}

// Save is LZ4_saveDictHC: only the last n bytes of the history remain, at most 65536,
// and only what is adjacent.
func (s *StreamHC) Save(n int) {
	h := &s.history
	h.low = h.piece
	if n < minMatch {
		n = 0
	}
	h.cut(min(n, maxHistory))
	if s.tree != nil {
		s.tree.next = max(s.tree.next, h.low)
	}
}

// enter enters what is before the next block, but for the last three positions.
func (s *StreamHC) enter() {
	if buf := s.history.buf; len(buf) >= minMatch {
		s.finder.setInput(buf)
		s.finder.enter(len(buf) - minMatch)
	}
}

// copies says if the attached dictionary becomes history for a block of n bytes.
func (s *StreamHC) copies(n int) bool {
	if s.history.size() > 0 || s.version.Release.orLatest() >= V1_10_0 && (s.mid == nil) != (s.dict.mid == nil) {
		return false
	}
	least := 4097
	if s.version.Release.orLatest() >= V1_11_0 {
		least = 4096
		if s.level.parser == optimal {
			least = min(least, 1<<20/s.level.tries) // 2048 at level 11
			least = max(least, 1024)
		}
	}
	return n >= least
}

// Compress appends the compressed form of a block to dst. Apart says that the history
// is not directly before it.
func (s *StreamHC) Compress(dst, src []byte, apart bool) []byte {
	dst, _ = s.CompressLimit(dst, src, apart, noLimit)
	return dst
}

// CompressLimit is Compress for a limited size of the output. If that is too small it
// returns dst as it was and false. The block is part of the history even so.
func (s *StreamHC) CompressLimit(dst, src []byte, apart bool, limit int) ([]byte, bool) {
	return s.compress(dst, src, apart, limit, nil)
}

// CompressesTo reports whether CompressLimit gives packed. If not, it mostly finds out
// early, and leaves the StreamHC in no useful state but for Reset. It also gives up, and
// returns false, when ctx is done.
func (s *StreamHC) CompressesTo(ctx context.Context, packed, src []byte, apart bool, limit int) bool {
	t := &target{ctx: ctx, want: packed}
	out, ok := s.compress(nil, src, apart, limit, t)
	return ok && t.is(out)
}

func (s *StreamHC) compress(dst, src []byte, apart bool, limit int, t *target) ([]byte, bool) {
	if len(src) > maxInput-slideAt {
		panic("lz4: input too long")
	}
	release := s.version.Release.orLatest()
	h := &s.history
	if d := s.dict; d != nil {
		switch {
		case h.size() >= maxHistory:
			s.dict = nil
		case s.copies(len(src)):
			s.LoadDict(d.history.buf[d.history.piece:])
			apart = true
			if release < V1_11_0 {
				s.speed = d.speed
			}
		case apart && h.size() > 0 && release >= V1_9_2:
			s.dict = nil
		}
	}

	if s.finder != nil && (apart || len(h.buf) >= slideAt) {
		s.enter()
	}
	if s.tree != nil && apart {
		s.tree.piece(h.buf, h.low)
	}
	if n := h.slide(); n > 0 {
		s.slide(n)
	}
	start := len(h.buf)
	if apart {
		h.low, h.piece = h.piece, start
		if f := s.finder; f != nil {
			if f.release >= V1_11_0 {
				for q := max(f.next, h.low); q < start; q++ {
					f.link[q&maxDistance] = 0
				}
			}
			f.next = start
		}
		if s.tree != nil {
			s.tree.next = start
		}
	}
	h.buf = append(h.buf, src...)

	o := output{src: h.buf, at: start, dst: dst, limit: noLimit, release: release, target: t}
	if limit < Bound(len(src)) {
		o.limited(limit)
	}
	var ok bool
	switch {
	case s.mid != nil:
		s.mid.dict = s.dict
		ok = s.mid.compress(&o, h.low, h.piece)
	case s.tree != nil:
		ok = s.tree.compress(&o, h.low)
	default:
		f := s.finder
		f.setInput(h.buf)
		f.low, f.piece = h.low, h.piece
		f.speed = s.speed
		f.dict = s.dict
		ok = f.compress(&o, s.level)
	}
	if !ok {
		return dst, false
	}
	return o.dst, true
}

func (s *StreamHC) slide(n int) {
	lower := func(table []int32) {
		for i, p := range table {
			table[i] = max(p-int32(n), 0)
		}
	}
	switch {
	case s.mid != nil:
		lower(s.mid.short[:])
		lower(s.mid.long[:])
	case s.tree != nil:
		lower(s.tree.root[:])
		for i := range s.tree.child {
			lower(s.tree.child[i][:])
		}
		s.tree.next = max(s.tree.next-n, 0)
	default:
		lower(s.finder.head[:])
		s.finder.next -= n
		s.finder.forced -= n
	}
}
