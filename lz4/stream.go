// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"context"
	"slices"
)

// Stream compresses blocks that refer to a dictionary or to the blocks before them, as
// LZ4_compress_fast_continue does. The decoder needs the same history, see
// DecompressDict. SPEC-DICT.md describes it.
//
// The output depends on whether the history was directly before the block in the
// library's memory (adjacent), or elsewhere (apart). A Stream keeps a copy of the
// history, so it is up to the caller to say which. What counts as history after a
// block depends on it, too: after one that was apart, it is that block only.
type Stream struct {
	version Version
	fast    fast
	history history
}

// history is what a stream knows of the bytes before its next block. Positions are
// indices of buf.
type history struct {
	buf        []byte
	low, piece int // as in block
}

func (h *history) size() int { return len(h.buf) - h.low }

func (h *history) reset() { h.buf, h.low, h.piece = h.buf[:0], 0, 0 }

// cut makes the last n bytes the history.
func (h *history) cut(n int) {
	h.low = max(h.low, len(h.buf)-n)
	h.piece = max(h.piece, h.low)
}

const (
	maxHistory = 1 << 16
	slideAt    = 1 << 20
)

// slide returns by how much all positions become less, to make room in buf. It is a
// multiple of 65536. The position before the history stays, as an entry may hold it.
func (h *history) slide() int {
	if len(h.buf) < slideAt {
		return 0
	}
	n := max(h.low-1, len(h.buf)-maxHistory-1, 0) &^ (maxHistory - 1)
	h.buf = h.buf[:copy(h.buf, h.buf[n:])]
	h.low = max(h.low-n, 0)
	h.piece = max(h.piece-n, h.low)
	return n
}

// NewStream returns a Stream without history.
func (v Version) NewStream() *Stream {
	s := &Stream{version: v}
	s.Reset()
	return s
}

// Clone returns a copy, which goes on by itself.
func (s *Stream) Clone() *Stream {
	c := *s
	c.fast.table = slices.Clone(s.fast.table)
	c.history.buf = slices.Clone(s.history.buf)
	return &c
}

// Reset makes the Stream as new, like LZ4_resetStream and LZ4_initStream.
func (s *Stream) Reset() {
	s.history.reset()
	s.fast.set(s.version, false)
}

// ResetFast is LZ4_resetStream_fast. After it, output can differ from that of a new
// Stream.
func (s *Stream) ResetFast() {
	if len(s.history.buf) > 0 {
		s.history.reset()
		s.fast.hide()
	}
}

// word is how many bytes the library reads at once.
func (v Version) word() int {
	if v.Machine == LittleEndian32 {
		return 4
	}
	return 8
}

// LoadDict makes the last 65536 bytes of dict the history, like LZ4_loadDict and, on a
// new Stream, LZ4_attach_dictionary. The next block normally is apart from it.
func (s *Stream) LoadDict(dict []byte) { s.load(dict, false) }

// LoadDictSlow is LZ4_loadDictSlow, which v1.10.0 added.
func (s *Stream) LoadDictSlow(dict []byte) { s.load(dict, true) }

func (s *Stream) load(dict []byte, slow bool) {
	dict = dict[max(0, len(dict)-maxHistory):]
	f, h := &s.fast, &s.history
	least := s.version.word()
	switch {
	case f.release < R129:
		least = 4
		h.cut(0)
		if len(dict) < least {
			return
		}
		s.slide()
		h.cut(0)
	case f.release < V1_8_2:
		if len(dict) < least {
			h.cut(0)
			return
		}
		h.reset()
		f.hide()
	default:
		h.reset()
		f.hide()
		if len(dict) < least && f.release >= V1_9_2 {
			return
		}
	}
	h.buf = append(h.buf, dict...)
	last := len(h.buf) - least
	padded := append(h.buf, 0, 0, 0, 0) // as number reads 8 bytes
	for p := h.low; p <= last; p += 3 {
		f.table[f.entry.number(padded, p, f.shift)] = int32(p)
	}
	if slow {
		for p := h.low; p <= last; p++ {
			if slot := &f.table[f.entry.number(padded, p, f.shift)]; *slot < 0 {
				*slot = int32(p)
			}
		}
	}
}

// Save is LZ4_saveDict: only the last n bytes of the history remain, at most 65536.
func (s *Stream) Save(n int) { s.history.cut(max(0, n)) }

func (s *Stream) slide() {
	if n := int32(s.history.slide()); n > 0 {
		table := s.fast.table
		for i, p := range table {
			table[i] = max(p-n, -1)
		}
	}
}

// Compress appends the compressed form of a block to dst. Apart says that the history
// is not directly before it.
func (s *Stream) Compress(dst, src []byte, acceleration int, apart bool) []byte {
	dst, _ = s.CompressLimit(dst, src, acceleration, apart, noLimit)
	return dst
}

// CompressLimit is Compress for a limited size of the output. If that is too small it
// returns dst as it was and false. The block is part of the history even so.
func (s *Stream) CompressLimit(dst, src []byte, acceleration int, apart bool, limit int) ([]byte, bool) {
	if len(src) > maxInput-slideAt {
		panic("lz4: input too long")
	}
	f, h := &s.fast, &s.history
	if f.release >= V1_11_0 && h.size() == 0 && len(src) >= 1<<s.version.memoryUsage()/16 {
		s.Reset()
	}
	s.slide()
	if apart {
		least := 4
		if f.release >= V1_8_2 && f.release < V1_9_0 {
			least = 5
		}
		if h.size() < least {
			h.cut(0)
		}
		h.piece = len(h.buf)
	}
	start := len(h.buf)
	h.buf = append(h.buf, src...)
	dst, ok := f.compress(dst, block{h.buf, h.low, h.piece, start}, f.release.acceleration(acceleration), limit)
	if apart {
		h.low = start
	}
	return dst, ok
}

// CompressesTo reports whether CompressLimit gives packed. If not, it mostly finds out
// early, and leaves the Stream in no useful state but for Reset. It also gives up, and
// returns false, when ctx is done.
func (s *Stream) CompressesTo(ctx context.Context, packed, src []byte, acceleration int, apart bool, limit int) bool {
	t := &target{ctx: ctx, want: packed}
	s.fast.target = t
	defer func() { s.fast.target = nil }()
	out, ok := s.CompressLimit(nil, src, acceleration, apart, limit)
	return ok && t.is(out)
}
