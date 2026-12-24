// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package xxh32 is the hash of LZ4 frames, as lz4frame/FORMAT.md describes it.
package xxh32

import (
	"encoding/binary"
	"math/bits"
)

const (
	a uint32 = 2654435761
	b uint32 = 2246822519
	c uint32 = 3266489917
	d uint32 = 668265263
	e uint32 = 374761393
)

// Digest hashes with seed 0. Its zero value is ready to use.
type Digest struct {
	lanes  [4]uint32
	size   uint32
	rest   [16]byte
	filled int
	begun  bool
	mixed  bool // at least 16 bytes were written; size wraps
}

func (h *Digest) Reset() { *h = Digest{} }

func (h *Digest) Write(p []byte) (int, error) {
	n := len(p)
	h.size += uint32(n)
	if !h.begun {
		h.begun = true
		first := a
		h.lanes = [4]uint32{first + b, b, 0, -first}
	}
	if h.filled > 0 {
		k := copy(h.rest[h.filled:], p)
		h.filled += k
		p = p[k:]
		if h.filled < 16 {
			return n, nil
		}
		h.mix(h.rest[:])
		h.filled = 0
	}
	whole := len(p) &^ 15
	h.mix(p[:whole])
	h.filled = copy(h.rest[:], p[whole:])
	return n, nil
}

func lane(v uint32, p []byte) uint32 {
	return bits.RotateLeft32(v+binary.LittleEndian.Uint32(p)*b, 13) * a
}

func (h *Digest) mix(p []byte) {
	h.mixed = h.mixed || len(p) > 0
	l0, l1, l2, l3 := h.lanes[0], h.lanes[1], h.lanes[2], h.lanes[3]
	for ; len(p) >= 16; p = p[16:] {
		l0 = lane(l0, p)
		l1 = lane(l1, p[4:])
		l2 = lane(l2, p[8:])
		l3 = lane(l3, p[12:])
	}
	h.lanes = [4]uint32{l0, l1, l2, l3}
}

func (h *Digest) Sum32() uint32 {
	v := e
	if h.mixed {
		v = bits.RotateLeft32(h.lanes[0], 1) + bits.RotateLeft32(h.lanes[1], 7) +
			bits.RotateLeft32(h.lanes[2], 12) + bits.RotateLeft32(h.lanes[3], 18)
	}
	v += h.size
	rest := h.rest[:h.filled]
	for ; len(rest) >= 4; rest = rest[4:] {
		v = bits.RotateLeft32(v+binary.LittleEndian.Uint32(rest)*c, 17) * d
	}
	for _, x := range rest {
		v = bits.RotateLeft32(v+uint32(x)*e, 11) * a
	}
	v = (v ^ v>>15) * b
	v = (v ^ v>>13) * c
	return v ^ v>>16
}

func Sum(p []byte) uint32 {
	var h Digest
	h.Write(p)
	return h.Sum32()
}
