// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package lz4frame reads and writes .lz4 files: the LZ4 frame, and the legacy frame
// that Linux kernels use.
package lz4frame

import (
	"encoding/binary"
	"errors"

	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

var (
	// ErrFormat means that the input does not begin with a frame.
	ErrFormat = errors.New("lz4frame: not an LZ4 frame")
	// ErrCorrupt means that the input breaks the format, or that a block does.
	ErrCorrupt = errors.New("lz4frame: corrupt input")
	// ErrChecksum means that a checksum or the content size is wrong.
	ErrChecksum = errors.New("lz4frame: checksum mismatch")
	// ErrTruncated means that the input ends within a frame.
	ErrTruncated = errors.New("lz4frame: truncated input")
	// ErrLimit means that the output is larger than the limit.
	ErrLimit = errors.New("lz4frame: output exceeds the limit")
	// ErrTrailing means that complete frames are followed by something else, which may
	// be padding.
	ErrTrailing = errors.New("lz4frame: bytes after the last frame")
)

const (
	magicFrame     = 0x184D2204
	magicSkippable = 0x184D2A50 // to 0x184D2A5F
	magicLegacy    = 0x184C2102

	legacyBlock = 8 << 20
	history     = 64 << 10
	stored      = 1 << 31

	flagVersion         = 1 << 6
	flagIndependent     = 1 << 5
	flagBlockChecksum   = 1 << 4
	flagContentSize     = 1 << 3
	flagContentChecksum = 1 << 2
	flagDictID          = 1 << 0
)

// BlockSize is the most bytes that a block of a frame expands to, as the frame has it.
type BlockSize int

const (
	Block64K  BlockSize = 4
	Block256K BlockSize = 5
	Block1M   BlockSize = 6
	Block4M   BlockSize = 7
)

func (s BlockSize) bytes() int { return 1 << (8 + 2*s) }

// Header is what the header of a frame says.
type Header struct {
	// Legacy is for the legacy frame, which has none of the rest.
	Legacy bool

	BlockSize       BlockSize
	Linked          bool // blocks refer to those before them
	BlockChecksum   bool
	ContentChecksum bool
	ContentSize     uint64 // 0 if it is not known
	HasDictID       bool
	DictID          uint32
}

func (h Header) append(dst []byte) []byte {
	if h.Legacy {
		return binary.LittleEndian.AppendUint32(dst, magicLegacy)
	}
	dst = binary.LittleEndian.AppendUint32(dst, magicFrame)
	from := len(dst)
	flags := byte(flagVersion)
	set := func(on bool, flag byte) {
		if on {
			flags |= flag
		}
	}
	set(!h.Linked, flagIndependent)
	set(h.BlockChecksum, flagBlockChecksum)
	set(h.ContentSize != 0, flagContentSize)
	set(h.ContentChecksum, flagContentChecksum)
	set(h.HasDictID, flagDictID)
	dst = append(dst, flags, byte(h.BlockSize<<4))
	if h.ContentSize != 0 {
		dst = binary.LittleEndian.AppendUint64(dst, h.ContentSize)
	}
	if h.HasDictID {
		dst = binary.LittleEndian.AppendUint32(dst, h.DictID)
	}
	return append(dst, byte(xxh32.Sum(dst[from:])>>8))
}

// headerSize is the size of a header with these flags, after the magic.
func headerSize(flags byte) int {
	n := 3
	if flags&flagContentSize != 0 {
		n += 8
	}
	if flags&flagDictID != 0 {
		n += 4
	}
	return n
}

// parseHeader wants headerSize bytes.
func parseHeader(b []byte) (h Header, err error) {
	flags, code := b[0], b[1]
	h = Header{
		BlockSize:       BlockSize(code >> 4),
		Linked:          flags&flagIndependent == 0,
		BlockChecksum:   flags&flagBlockChecksum != 0,
		ContentChecksum: flags&flagContentChecksum != 0,
		HasDictID:       flags&flagDictID != 0,
	}
	if flags&0xC2 != flagVersion || code&0x8F != 0 || h.BlockSize < Block64K {
		return h, ErrCorrupt
	}
	last := len(b) - 1
	if byte(xxh32.Sum(b[:last])>>8) != b[last] {
		return h, ErrChecksum
	}
	b = b[2:last]
	if flags&flagContentSize != 0 {
		h.ContentSize = binary.LittleEndian.Uint64(b)
		b = b[8:]
	}
	if h.HasDictID {
		h.DictID = binary.LittleEndian.Uint32(b)
	}
	return h, nil
}

var legacyBound = uint32(lz4.Bound(legacyBlock))
