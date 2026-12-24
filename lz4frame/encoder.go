// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"encoding/binary"

	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

// encoder makes the blocks of a frame. It knows what is history, but not how the input
// is cut.
type encoder struct {
	Options
	release      lz4.Release
	header       Header
	hc           bool
	acceleration int
	fast         *lz4.Stream
	chain        *lz4.StreamHC
	loaded       *lz4.StreamHC // with the dictionary
	begun        bool          // blocks have used the dictionary, if they should
	forgot       bool          // FavorDecompressionSpeed
}

func newEncoder(o Options) *encoder {
	r := o.Version.Release
	if r == 0 {
		r = lz4.Latest
	}
	e := &encoder{Options: o, release: r, acceleration: 1}
	e.header = Header{
		BlockSize:       max(o.BlockSize, Block64K),
		Linked:          !o.Independent,
		BlockChecksum:   o.BlockChecksum && r >= lz4.V1_8_0,
		ContentChecksum: o.ContentChecksum,
	}
	if r >= lz4.R128 {
		e.header.ContentSize = o.ContentSize
	}
	if r >= lz4.V1_8_0 {
		e.header.DictID = o.DictID
		e.header.HasDictID = o.DictID != 0
	} else {
		e.Dict = nil
	}
	if r < lz4.V1_10_0 {
		e.RawDict = false
	}

	switch {
	case r < lz4.R124:
	case r < lz4.R129:
		e.hc = o.Level < 0 || o.Level >= 3
		if o.Level < 0 && r < lz4.R128 {
			e.Level = 16
		}
	case r < lz4.V1_10_0:
		e.hc = o.Level >= 3
	default:
		e.hc = o.Level >= 2
	}
	if r == lz4.V1_8_0 && e.hc && len(e.Dict) > 0 {
		e.Level = 10 // it means to change that of what it copies to the one asked for
	}
	switch {
	case o.Level >= 0:
	case r >= lz4.V1_8_3:
		e.acceleration = 1 - o.Level
	case r >= lz4.V1_8_0:
		e.acceleration = max(1, -o.Level)
	}
	return e
}

// alone says that no block has a history or dictionary.
func (e *encoder) alone() bool {
	return !e.header.Linked && (len(e.Dict) == 0 || e.RawDict && e.release < lz4.V1_11_0)
}

// reset removes all history. With dict, the next block has that.
func (e *encoder) reset(dict bool) {
	e.begun = !dict || len(e.Dict) == 0
	if !e.hc {
		if e.fast == nil {
			e.fast = e.Version.NewStream()
		}
		e.fast.Reset()
		if !e.begun {
			if e.RawDict || e.release < lz4.V1_10_0 {
				e.fast.LoadDict(e.Dict)
			} else {
				e.fast.LoadDictSlow(e.Dict)
			}
		}
		return
	}
	if e.chain == nil {
		e.chain = e.Version.NewStreamHC(e.Level)
		e.chain.FavorDecompressionSpeed(e.FavorDecompressionSpeed)
	}
	e.chain.Reset()
	if e.begun {
		return
	}
	if e.release < lz4.V1_8_2 || e.RawDict && e.header.Linked && !e.Workers {
		e.chain.LoadDict(e.Dict)
		return
	}
	if e.loaded == nil {
		level := 9
		if e.RawDict {
			level = e.Level
		}
		e.loaded = e.Version.NewStreamHC(level)
		e.loaded.LoadDict(e.Dict)
	}
	e.chain.AttachDict(e.loaded)
}

// job starts anew with some input as history, which is directly before the next block.
func (e *encoder) job(before []byte) {
	e.reset(false)
	if e.hc {
		e.chain.LoadDict(before)
	} else {
		e.fast.LoadDict(before)
	}
}

func (e *encoder) save() {
	if e.hc {
		e.chain.Save(history)
	} else {
		e.fast.Save(history)
	}
}

func (e *encoder) compress(dst, src []byte, apart bool, limit int) ([]byte, bool) {
	speed := e.hc && e.FavorDecompressionSpeed && !e.forgot
	if e.alone() && !speed {
		at := len(dst)
		if e.hc {
			dst = e.Version.CompressHC(dst, src, e.Level)
		} else {
			dst = e.Version.CompressFast(dst, src, e.acceleration)
		}
		return dst, len(dst)-at <= limit
	}
	if !e.header.Linked || e.fast == nil && e.chain == nil {
		e.reset(!e.alone())
	}
	if !e.begun && (!e.RawDict || !e.header.Linked || e.release < lz4.V1_11_0 || e.Workers) {
		apart = true
	}
	if speed && !e.begun && !e.RawDict && len(src) > 4096 && e.release < lz4.V1_11_0 {
		speed = false
		e.forget(true)
	}
	e.begun = true
	if !e.hc {
		return e.fast.CompressLimit(dst, src, e.acceleration, apart, limit)
	}
	dst, ok := e.chain.CompressLimit(dst, src, apart, limit)
	if !ok && speed && !e.header.Linked && e.release >= lz4.V1_9_0 && e.release < lz4.V1_11_0 {
		e.forget(true)
	}
	return dst, ok
}

// forget is for the releases that lose FavorDecompressionSpeed along the way.
func (e *encoder) forget(yes bool) {
	e.forgot = yes
	if e.chain != nil {
		e.chain.FavorDecompressionSpeed(e.FavorDecompressionSpeed && !yes)
	}
}

// room is how long a block may get before it is stored instead.
func (e *encoder) room(src []byte) int {
	room := len(src) - 1
	if e.release >= lz4.V1_11_0 {
		room = max(room, 1)
	}
	return room
}

// block appends a block of a frame.
func (e *encoder) block(dst, src []byte, apart bool) []byte {
	at := len(dst)
	dst, ok := e.compress(append(dst, 0, 0, 0, 0), src, apart, e.room(src))
	if !ok {
		return e.store(dst[:at], src)
	}
	binary.LittleEndian.PutUint32(dst[at:], uint32(len(dst)-at-4))
	return e.sum(dst, at+4)
}

func (e *encoder) store(dst, src []byte) []byte {
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(src))|stored)
	return e.sum(append(dst, src...), len(dst))
}

func (e *encoder) sum(dst []byte, from int) []byte {
	if e.header.BlockChecksum {
		dst = binary.LittleEndian.AppendUint32(dst, xxh32.Sum(dst[from:]))
	}
	return dst
}

// blocks appends the blocks of src, each directly after the one before.
func (e *encoder) blocks(dst, src []byte) []byte {
	size := e.header.BlockSize.bytes()
	for len(src) > 0 {
		n := min(size, len(src))
		dst = e.block(dst, src[:n], false)
		src = src[n:]
	}
	return dst
}

// jobs is blocks for pieces of src that each have a new state.
func (e *encoder) jobs(dst, src []byte, size int) []byte {
	for from := 0; from < len(src); from += size {
		if from > 0 && e.header.Linked {
			e.job(src[max(0, from-history):from])
		}
		e.forget(false)
		dst = e.blocks(dst, src[from:min(from+size, len(src))])
	}
	return dst
}

// end appends what follows the blocks of all.
func (e *encoder) end(dst, all []byte) []byte {
	sum := uint32(0)
	if e.header.ContentChecksum {
		sum = xxh32.Sum(all)
	}
	return e.header.end(dst, sum)
}

func (h Header) end(dst []byte, sum uint32) []byte {
	dst = append(dst, 0, 0, 0, 0)
	if h.ContentChecksum {
		dst = binary.LittleEndian.AppendUint32(dst, sum)
	}
	return dst
}

// frame is LZ4F_compressFrame.
func (e *encoder) frame(dst, src []byte) []byte {
	h := &e.header
	asked := h.BlockSize
	h.BlockSize = Block64K
	for h.BlockSize < asked && h.BlockSize.bytes() < len(src) {
		h.BlockSize++
	}
	if len(src) <= h.BlockSize.bytes() {
		h.Linked = false
	}
	if h.ContentSize != 0 {
		h.ContentSize = uint64(len(src))
	}
	dst = h.append(dst)
	if e.Workers && e.release >= lz4.V1_11_0 {
		dst = e.jobs(dst, src, h.job())
	} else {
		dst = e.blocks(dst, src)
	}
	return e.end(dst, src)
}

// job is the size of the jobs of v1.11.0.
func (h Header) job() int { return max(h.BlockSize.bytes(), 1<<20) }
