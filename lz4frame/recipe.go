// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"context"
	"encoding/binary"

	"github.com/W-Floyd/go-lz4/lz4"
)

// Chain is what each block of a linked frame has as its history, which depends on how the
// input was given to the library. The values will not change.
type Chain int

const (
	// Continuous is for blocks that each lie directly behind all before them: frames of
	// LZ4F_compressFrame, and of the program up to r124.
	Continuous Chain = 0
	// ByBlock is for an update for each block: the program from r125 to v1.9.4, and
	// with a block size in bytes.
	ByBlock Chain = 1
	// ByPiece is for updates of 4 MB: the program from v1.11.0 on with --single-thread.
	ByPiece Chain = 2
	// ByThread is for a new state for each 4 MB: the program of v1.10.0.
	ByThread Chain = 3
	// ByJob is for the jobs of workers: the program from v1.11.0 on.
	ByJob Chain = 4
)

// Recipe is how to make a frame again from what it holds.
type Recipe struct {
	// HeaderBytes is the header as it is in the frame, with the magic number. Compress
	// writes it unchanged. If it is empty, Compress makes one of Header.
	HeaderBytes []byte
	// Header is what that says.
	Header Header
	// BlockBytes is what each block but the last holds, if that is not all that Header
	// allows, or else 0.
	BlockBytes int
	// AppendedSize says that a legacy frame is followed by the length of what it holds,
	// 4 bytes, as in Linux kernels.
	AppendedSize bool

	// Encoder is what compresses the blocks. Its release is never 0.
	Encoder lz4.Encoder
	// Chain matters to linked frames only.
	Chain Chain
}

func (r Recipe) blockBytes() int {
	switch {
	case r.Header.Legacy:
		return legacyBlock
	case r.BlockBytes > 0:
		return r.BlockBytes
	}
	return r.Header.BlockSize.bytes()
}

// Compress appends to dst the frame that holds src. The header is not adapted to src, so
// with any but what the original held, a content size in it is wrong.
//
// The spare capacity of dst must not overlap src.
func (r Recipe) Compress(dst, src []byte) []byte {
	if len(r.HeaderBytes) > 0 {
		dst = append(dst, r.HeaderBytes...)
	} else {
		dst = r.Header.append(dst)
	}
	m := r.maker()
	size := r.blockBytes()
	for rest := src; len(rest) > 0; {
		n := min(size, len(rest))
		dst = m.block(dst, rest[:n])
		rest = rest[n:]
	}
	if r.Header.Legacy {
		if r.AppendedSize {
			dst = binary.LittleEndian.AppendUint32(dst, uint32(len(src)))
		}
		return dst
	}
	return m.e.end(dst, src)
}

// maker makes the blocks of a frame one by one.
type maker struct {
	Recipe
	e      *encoder
	size   int
	at     int64  // so much of the input is done
	before []byte // the last of it, if jobs need it
	direct bool   // the history is to be saved before a block from the buffer
}

func (r Recipe) maker() *maker {
	e := newEncoder(Options{Version: r.Encoder.Version})
	e.header = r.Header
	e.hc = r.Encoder.Level > 0
	e.Level = r.Encoder.Level
	e.acceleration = max(1, r.Encoder.Acceleration)
	if r.Header.Linked {
		e.reset(false)
	}
	return &maker{Recipe: r, e: e, size: r.blockBytes()}
}

// as returns a copy of m that goes on with another Chain. All of what m did must be the
// first block, src, which does not depend on it.
func (m *maker) as(chain Chain, src []byte) *maker {
	c, e := *m, *m.e
	if e.fast != nil {
		e.fast = e.fast.Clone()
	}
	if e.chain != nil {
		e.chain = e.chain.Clone()
	}
	c.e, c.Chain, c.at, c.before = &e, chain, 0, nil
	c.end(src, c.begin(src))
	return &c
}

// begin prepares for the next block, and says if it is apart from its history.
func (m *maker) begin(src []byte) (apart bool) {
	if !m.Header.Linked {
		return false
	}
	switch m.Chain {
	case ByBlock:
		return m.e.release < lz4.V1_11_0 || len(src) >= history
	case ByPiece:
		if len(src) == m.size {
			m.direct = true
			return m.at%threadPiece == 0
		}
		if m.direct {
			m.e.save()
		}
	case ByThread, ByJob:
		size := int64(threadPiece)
		if m.Chain == ByJob {
			size = int64(m.Header.job())
		}
		if m.at > 0 && m.at%size == 0 {
			m.e.job(m.before)
		}
	}
	return false
}

func (m *maker) end(src []byte, apart bool) {
	m.at += int64(len(src))
	if !m.Header.Linked {
		return
	}
	switch m.Chain {
	case ByBlock:
		if apart {
			m.e.save()
		}
	case ByPiece:
		if m.at%threadPiece == 0 {
			m.e.save()
			m.direct = false
		}
	case ByThread, ByJob:
		m.before = append(m.before, src[max(0, len(src)-history):]...)
		m.before = append(m.before[:0], m.before[max(0, len(m.before)-history):]...)
	}
}

func (m *maker) block(dst, src []byte) []byte {
	if m.Header.Legacy {
		at := len(dst)
		dst = m.Encoder.Compress(append(dst, 0, 0, 0, 0), src)
		binary.LittleEndian.PutUint32(dst[at:], uint32(len(dst)-at-4))
		return dst
	}
	apart := m.begin(src)
	dst = m.e.block(dst, src, apart)
	m.end(src, apart)
	return dst
}

// makes reports whether block gives b, without its length and checksum. If not, the maker
// is of no more use.
func (m *maker) makes(ctx context.Context, b block) bool {
	switch {
	case m.Header.Legacy:
		return m.Encoder.CompressesTo(ctx, b.packed, b.plain)
	case !m.Header.Linked && !b.stored:
		return len(b.packed) < len(b.plain) && m.Encoder.CompressesTo(ctx, b.packed, b.plain)
	}
	room := m.e.room(b.plain)
	apart := m.begin(b.plain)
	ok := false
	switch {
	case b.stored:
		_, fits := m.e.compress(nil, b.plain, apart, room)
		ok = !fits
	case m.e.hc:
		ok = m.e.chain.CompressesTo(ctx, b.packed, b.plain, apart, room)
	default:
		ok = m.e.fast.CompressesTo(ctx, b.packed, b.plain, m.e.acceleration, apart, room)
	}
	m.end(b.plain, apart)
	return ok
}

// block is one of a frame.
type block struct {
	packed, plain []byte
	stored        bool
}
