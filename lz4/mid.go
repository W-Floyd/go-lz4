// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"math/bits"
	"sync"
)

const midHashBits = 14

// midTable holds positions plus 1, 0 being none.
type midTable [1 << midHashBits]int32

type midTables struct {
	short, long midTable
	buf         []byte
	low, piece  int // as in block
	release     Release
	bigEndian   bool
	dict        *StreamHC // that is referred to
	far         int       // the largest distance
}

var midPool = sync.Pool{New: func() any { return new(midTables) }}

func (t *midTables) prepare(v Version) {
	clear(t.short[:])
	clear(t.long[:])
	t.dict = nil
	t.far = v.maxDistance()
	t.release = v.Release.orLatest()
	t.bigEndian = v.Machine == BigEndian64
}

func (t *midTables) shortHash(p int) uint32 {
	w := load32(t.buf, p)
	if t.bigEndian {
		w = bits.ReverseBytes32(w)
	}
	return w * 2654435761 >> (32 - midHashBits)
}

func (t *midTables) longHash(p int) uint32 {
	return uint32(load64(t.buf, p) << 8 * 58295818150454627 >> (64 - midHashBits))
}

func (t *midTables) shortSlot(p int) *int32 { return &t.short[t.shortHash(p)] }
func (t *midTables) longSlot(p int) *int32  { return &t.long[t.longHash(p)] }

// inDict is a match of p in the attached dictionary.
func (t *midTables) inDict(p int) (length, distance int) {
	if t.far >= 8 && p-t.low >= t.far-8 {
		return 0, 0
	}
	d := t.dict
	gap := p - t.low + len(d.history.buf) // the distance is this less the position
	try := func(q int) int {
		if q < 0 || gap-q > t.far {
			return 0
		}
		if n := commonIn(d.history.buf, q, t.buf, p, len(t.buf)-lastLiterals); n >= minMatch {
			return n
		}
		return 0
	}
	if d.mid != nil {
		q := int(d.mid.long[t.longHash(p)]) - 1
		if length = try(q); length == 0 {
			q = int(d.mid.short[t.shortHash(p)]) - 1
			length = try(q)
		}
		return length, gap - q
	}
	f := d.finder
	q := int(f.head[f.hash(load32(t.buf, p))]) - 1
	for range 2 {
		if q < 0 {
			break
		}
		if n := try(q); n > length {
			length, distance = n, gap-q
		}
		q -= f.back(q)
	}
	return length, distance
}

func (t *midTables) match(p, q int) (length int) {
	if q < t.low || p-q > t.far || q >= p {
		return 0
	}
	end := len(t.buf) - lastLiterals
	if q < t.piece {
		end = min(end, p+t.piece-q)
	}
	if length = common(t.buf, q, p, end); length < minMatch {
		return 0
	}
	return length
}

// loadDict enters buf, which is a dictionary.
func (t *midTables) loadDict(buf []byte) {
	t.buf = buf
	last := len(buf) - 8
	for i := 0; i < last; i += 3 {
		*t.shortSlot(i) = int32(i + 1)
		*t.longSlot(i + 1) = int32(i + 2)
	}
	for i := max(0, last-32768); i < last; i++ {
		*t.longSlot(i) = int32(i + 1)
	}
	t.buf = nil
}

// compress is levels 1 and 2 from v1.10.0 on, SPEC-MID.md.
func (t *midTables) compress(o *output, low, piece int) bool {
	old := t.release < V1_11_0
	buf := o.src
	t.buf, t.low, t.piece = buf, low, piece
	defer func() { t.buf = nil }()
	if len(buf)-o.at < 13 {
		_, ok := o.end()
		return ok
	}

	for p := o.at; p <= len(buf)-12; {
		at := p
		slot := t.longSlot(p)
		q := int(*slot) - 1
		*slot = int32(p + 1)
		length := t.match(p, q)
		long := length > 0
		distance := 0 // if it is not p-q
		if !long {
			slot = t.shortSlot(p)
			q = int(*slot) - 1
			*slot = int32(p + 1)
			if length = t.match(p, q); length == 0 && t.dict != nil {
				length, distance = t.inDict(p)
			}
			if length == 0 {
				p += 1 + (p-o.at)>>9
				continue
			}
		}
		if distance > 0 {
			q = p - distance
		} else if p < len(buf)-12 && (old && !long && q >= t.piece || !old && length < 8) {
			slot := t.longSlot(p + 1)
			if q1 := int(*slot) - 1; old && q1 >= t.piece || !old && q1 != p {
				if l := t.match(p+1, q1); l > length {
					*slot = int32(p + 2)
					p, q, length = p+1, q1, l
				}
			}
		}
		for distance == 0 && p > o.at && q > t.piece && buf[p-1] == buf[q-1] {
			p--
			q--
			length++
		}
		if !old {
			at = p
		}
		*t.longSlot(p + 1) = int32(at + 2)
		*t.longSlot(p + 2) = int32(at + 3)
		*t.shortSlot(p + 1) = int32(at + 2)

		o.add(match{p, length, p - q})
		if o.full {
			break
		}
		p += length
		if p <= len(buf)-7 {
			if p > t.piece+5 {
				*t.longSlot(p - 5) = int32(p - 4)
			}
			*t.longSlot(p - 3) = int32(p - 2)
			*t.longSlot(p - 2) = int32(p - 1)
			*t.shortSlot(p - 2) = int32(p - 1)
			*t.shortSlot(p - 1) = int32(p)
		}
	}
	_, ok := o.end()
	return ok
}
