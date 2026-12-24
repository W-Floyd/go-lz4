// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"bytes"
	"encoding/binary"

	"github.com/W-Floyd/go-lz4/lz4"
)

// Program is the command lz4 with its options. The zero value is that of the latest
// release without any.
type Program struct {
	Version lz4.Version

	// Level is N for -N, and -N for --fast=N, which v1.8.3 added.
	Level int

	BlockSize BlockSize // -B4 to -B7; 0 is Block4M
	// BlockBytes is a size of 32 or more for -B, from v1.9.0 on. It is instead of
	// BlockSize.
	BlockBytes int

	Linked                  bool // -BD
	BlockChecksum           bool // -BX
	NoContentChecksum       bool // --no-frame-crc
	ContentSize             bool // --content-size
	FavorDecompressionSpeed bool // --favor-decSpeed
	SingleThread            bool // --single-thread of v1.11.0

	Dict []byte // the file for -D, from v1.8.1 on

	// Legacy is -l. It leaves only the Level.
	Legacy bool
}

// threadPiece is what v1.10.0 gives to a thread.
const threadPiece = 4 << 20

// Compress appends to dst the .lz4 file that the program makes of a file src.
//
// The spare capacity of dst must not overlap src.
func (p Program) Compress(dst, src []byte) []byte {
	if p.Legacy {
		return p.legacy(dst, src)
	}
	r := p.Version.Release
	if r == 0 {
		r = lz4.Latest
	}
	o := Options{
		Version:                 p.Version,
		Level:                   p.Level,
		BlockSize:               p.BlockSize,
		Independent:             !p.Linked,
		BlockChecksum:           p.BlockChecksum,
		ContentChecksum:         !p.NoContentChecksum,
		Dict:                    p.Dict,
		FavorDecompressionSpeed: p.FavorDecompressionSpeed,
		AutoFlush:               true,
	}
	if o.BlockSize == 0 {
		o.BlockSize = Block4M
	}
	if p.ContentSize {
		o.ContentSize = uint64(len(src))
	}
	if r < lz4.V1_8_1 {
		o.Dict = nil
	}
	if r < lz4.R125 {
		return p.old(o, r, dst, src)
	}
	most := o.BlockSize.bytes()
	updates := most
	if p.BlockBytes > 0 && r >= lz4.V1_9_0 {
		most = min(max(p.BlockBytes, 32), Block4M.bytes())
		for o.BlockSize = Block64K; o.BlockSize.bytes() < most; o.BlockSize++ {
		}
		updates = most
	}

	switch {
	case r < lz4.R129:
	case r >= lz4.V1_10_0 && r < lz4.V1_11_0:
		e := newEncoder(o)
		if len(src) < threadPiece {
			return e.frame(dst, src)
		}
		return e.end(e.jobs(e.header.append(dst), src, threadPiece), src)
	case len(src) < most:
		return newEncoder(o).frame(dst, src)
	case r >= lz4.V1_11_0 && p.BlockBytes == 0 && !p.SingleThread:
		e := newEncoder(o)
		return e.end(e.jobs(e.header.append(dst), src, e.header.job()), src)
	case r >= lz4.V1_11_0 && p.BlockBytes == 0:
		o.AutoFlush = false
		updates = threadPiece
	}
	out := bytes.NewBuffer(dst)
	w := o.NewWriter(out)
	for rest := src; len(rest) > 0; {
		n := min(updates, len(rest))
		w.Write(rest[:n])
		rest = rest[n:]
	}
	w.Close()
	return out.Bytes()
}

// old is the program up to r124, which does not use the library's frames.
func (p Program) old(o Options, r lz4.Release, dst, src []byte) []byte {
	if r < lz4.R117 {
		o.Independent = true
	}
	e := newEncoder(o)
	e.header.BlockChecksum = p.BlockChecksum
	e.acceleration = 1
	e.Level = p.Level
	e.hc = p.Level >= 4
	if e.header.Linked {
		e.hc = p.Level >= 3
		if r < lz4.R118 {
			e.Level = 0
		}
	}
	return e.end(e.blocks(e.header.append(dst), src), src)
}

func (p Program) legacy(dst, src []byte) []byte {
	r := p.Version.Release
	if r == 0 {
		r = lz4.Latest
	}
	level, acceleration := p.Level, 1
	if r < lz4.R129 {
		level = 0
	}
	if p.Level < 0 && r >= lz4.V1_10_0 {
		acceleration = -p.Level
		if r >= lz4.V1_11_0 {
			acceleration++
		}
	}
	dst = Header{Legacy: true}.append(dst)
	for len(src) > 0 {
		n := min(len(src), legacyBlock)
		at := len(dst)
		dst = append(dst, 0, 0, 0, 0)
		if p.Level > 2 || p.Level == 2 && r >= lz4.V1_11_0 {
			dst = p.Version.CompressHC(dst, src[:n], level)
		} else {
			dst = p.Version.CompressFast(dst, src[:n], acceleration)
		}
		binary.LittleEndian.PutUint32(dst[at:], uint32(len(dst)-at-4))
		src = src[n:]
	}
	return dst
}
