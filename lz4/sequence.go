// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"encoding/binary"
	"math"
	"math/bits"
)

const noLimit = math.MaxInt

const (
	lastLiterals = 5
	maxDistance  = 65535
	maxInput     = 0x7E000000
)

func load32(b []byte, i int) uint32 { return binary.LittleEndian.Uint32(b[i:]) }
func load64(b []byte, i int) uint64 { return binary.LittleEndian.Uint64(b[i:]) }

// Bound is the most that any compressor here writes for n bytes.
func Bound(n int) int { return n + n/255 + 16 }

func appendLength(dst []byte, n int) []byte {
	for ; n >= 255; n -= 255 {
		dst = append(dst, 255)
	}
	return append(dst, byte(n))
}

func appendLiterals(dst, literals []byte, low int) []byte {
	run := len(literals)
	dst = append(dst, byte(min(run, 15)<<4|low))
	if run >= 15 {
		dst = appendLength(dst, run-15)
	}
	return append(dst, literals...)
}

func appendSequence(dst, literals []byte, length, distance int) []byte {
	length -= minMatch
	dst = appendLiterals(dst, literals, min(length, 15))
	dst = append(dst, byte(distance), byte(distance>>8))
	if length >= 15 {
		dst = appendLength(dst, length-15)
	}
	return dst
}

// common counts the equal bytes from i and j on, i < j, up to position end of j.
func common(b []byte, i, j, end int) int {
	from := j
	for ; end-j >= 8; i, j = i+8, j+8 {
		if x := load64(b, i) ^ load64(b, j); x != 0 {
			return j - from + bits.TrailingZeros64(x)>>3
		}
	}
	for ; j < end && b[i] == b[j]; i, j = i+1, j+1 {
	}
	return j - from
}

// commonIn counts the equal bytes from a[i] and b[j] on, up to the end of a and position
// end of b.
func commonIn(a []byte, i int, b []byte, j, end int) int {
	n := 0
	for i+n < len(a) && j+n < end && a[i+n] == b[j+n] {
		n++
	}
	return n
}

// lastRun is how many literals the last run has if only room bytes are left for it.
func (r Release) lastRun(room int) int {
	m := room - 1
	if r < V1_9_3 {
		return max(0, m-(m+240)/255)
	}
	return max(0, m-(m+241)/256)
}

// output is what the parsers of LZ4 HC write.
type output struct {
	src     []byte
	at      int // up to here src is written
	dst     []byte
	limit   int  // of len(dst), or noLimit
	fill    bool // take what fits of src, instead of failing
	full    bool // a sequence was refused, and no other will be written
	release Release

	target *target // that dst must be, or nil
	wrong  bool    // it is not, and full is set
}

func (o *output) limited(limit int) {
	if limit < noLimit-len(o.dst) {
		o.limit = len(o.dst) + limit
	}
}

func (o *output) add(m match) {
	if o.full {
		return
	}
	if o.limit != noLimit {
		var ok bool
		if m, ok = o.fit(m); !ok {
			return
		}
	}
	o.dst = appendSequence(o.dst, o.src[o.at:m.start], m.length, m.distance)
	o.at = m.end()
	if o.target != nil && !o.target.begins(o.dst) {
		o.wrong, o.full = true, true
	}
}

// fit is "A given output size" of SPEC-HC-DICT.md. It returns the match to write, if any.
func (o *output) fit(m match) (match, bool) {
	left := o.limit - len(o.dst)
	run := m.start - o.at
	size := 1 + run + (run+240)/255
	unit, a, b := 255, 9, 6
	if o.release < V1_9_0 {
		unit = 256
	}
	if o.fill {
		a, b = 14, 11
	}
	if run+run/unit+a <= left && size+2+(m.length-minMatch)/unit+b <= left {
		return m, true
	}
	o.full = true
	if !o.fill || o.release < V1_9_3 || size+8 > left {
		return m, false
	}
	m.length = min(m.length, 18+255*(left-8-size))
	return m, left-size+m.length >= 15
}

// end writes the last run. It returns false if there is not enough room.
func (o *output) end() ([]byte, bool) {
	if o.wrong {
		return o.dst, false
	}
	run := len(o.src) - o.at
	if o.limit != noLimit {
		if o.full && !o.fill {
			return o.dst, false
		}
		if left := o.limit - len(o.dst); 1+run+(run+240)/255 > left {
			if !o.fill {
				return o.dst, false
			}
			run = o.release.lastRun(left)
		}
	}
	o.dst = appendLiterals(o.dst, o.src[o.at:o.at+run], 0)
	o.at += run
	return o.dst, true
}
