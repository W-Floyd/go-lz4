// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"math/bits"
	"sync"
)

const chainHashBits = 15

func hashHC(w uint32) uint32 { return w * 2654435761 >> (32 - chainHashBits) }

// match covers buf[start:start+length].
type match struct{ start, length, distance int }

func (m match) end() int { return m.start + m.length }

// chains links each position to the nearest earlier one with the same hash.
type chains struct {
	head [1 << chainHashBits]int32 // the last such position plus 1
	link [1 << 16]uint16           // the distance, at most 65535; by position mod 65536
	next int                       // all before it are entered
}

// finder is the search of SPEC-HC.md and SPEC-OPT.md.
type finder struct {
	chains
	buf        []byte
	low, piece int // as in block
	end        int // matches end here at the latest
	release    Release
	tries      int
	runs       bool // "repeated bytes"
	sparse     bool // "sparser chains"
	speed      bool // favour decompression speed
	bigEndian  bool
	forced     int // up to here, r116 links to forcedBack
	forcedBack int
	fault      int       // the bytes that Linux 3.11 compares at once, or 0
	dict       *StreamHC // that is referred to
	far        int       // the largest distance
	loose      bool      // "v1.9.0 and v1.9.1" of SPEC-BUILD.md

	cells [windowSize + 4]cell
	path  []match
}

var finders = sync.Pool{New: func() any { return new(finder) }}

func (f *finder) prepare(buf []byte, v Version, set settings) {
	clear(f.head[:])
	f.next = 0
	f.forced = -1
	f.low, f.piece = 0, 0
	f.setInput(buf)
	f.release = v.Release.orLatest()
	f.tries = set.tries
	f.runs = set.runs
	f.sparse = set.parser == optimal && f.release >= V1_8_2
	f.speed = false
	f.fault = 0
	f.dict = nil
	f.far = v.maxDistance()
	f.loose = v.loose()
	f.bigEndian = v.Machine == BigEndian64
}

func (f *finder) setInput(buf []byte) {
	f.buf = buf
	f.end = len(buf) - lastLiterals
}

// done lets go of the caller's memory.
func (f *finder) done() { f.buf = nil }

// back is the distance from q to the one before it in its chain.
func (f *finder) back(q int) int { return int(f.link[q&maxDistance]) }

func (f *finder) hash(w uint32) uint32 {
	if f.bigEndian {
		w = bits.ReverseBytes32(w)
	}
	return hashHC(w)
}

// enter enters all positions up to p.
func (f *finder) enter(p int) {
	for x := f.next; x <= p; x++ {
		head := &f.head[f.hash(load32(f.buf, x))]
		d := x + 1 - int(*head)
		if *head == 0 || d > maxDistance {
			d = maxDistance
		}
		if f.loose {
			d = min(d, f.far)
		}
		if x <= f.forced {
			d = f.forcedBack
		}
		f.link[x&maxDistance] = uint16(d)
		*head = int32(x + 1)
	}
	f.next = max(f.next, p+1)
}

// find looks for a match longer than best that covers p and starts at floor or
// later. Without one its result has length 0.
func (f *finder) find(p, floor, best int) (found match) {
	buf := f.buf
	low := max(f.low, p-f.far)
	newest := -1
	if f.loose {
		if p < f.low+maxHistory {
			low = f.low
		}
		if f.next <= p {
			f.enter(p - 1)
			newest = int(f.head[f.hash(load32(buf, p))]) - 1
		}
	}
	f.enter(p)
	first := load32(buf, p)
	run := -1 // the length of the run of one byte at p, once it is known
	at := 0   // the chain in use is that of the candidate plus this
	q := p - f.back(p)
	if f.loose {
		q = newest
	}
	tries := f.tries
	if floor == p && f.release < R124 && p-q <= 4 {
		tries++
		if q >= f.low && load32(buf, q) == first {
			f.forced = p + common(buf, q+4, p+4, f.end)
			f.forcedBack = p - q
		}
	}
	for ; q >= low && tries > 0; tries-- {
		apart := q < f.piece
		if load32(buf, q) == first && (floor < p || apart || buf[q+best] == buf[p+best]) &&
			!(f.speed && p-q < 8) && !f.lost(q) {
			back := 0
			if floor < p {
				first := f.piece
				if apart {
					first = f.low
					if f.release < V1_8_2 {
						first = low
					}
				} else if f.release >= R124 && f.release < R128 {
					first = max(first, floor)
				}
				for p-back > floor && q-back > first && buf[q-back-1] == buf[p-back-1] {
					back++
				}
			}
			length := back
			if f.fault == 0 || floor == p {
				length += 4 + common(buf, q+4, p+4, f.end)
			} else if at := floor + best; buf[at] == buf[at-(p-q)] {
				length += f.miscount(q, p)
			}
			tie := apart && length == best
			if length > best {
				best = length
				found = match{p - back, length, p - q}
				if best >= f.end-floor {
					return found // none is longer
				}
				tie = true
			}
			if tie && f.sparse && q+length <= p {
				if i, d := f.sparsest(q, length); d > 1 {
					at = i
					q -= d
					continue
				}
			}
		}
		if f.runs && at == 0 && f.back(q) == 1 && first == bits.RotateLeft32(first, 8) && f.runBefore(p, q, floor) &&
			load32(buf, q-1) == first {
			q--
			if run < 0 {
				run = 4 + common(buf, p+3, p+4, f.end)
			}
			after := 4 + common(buf, q+3, q+4, f.end)
			before := 0
			first := low
			if f.release < V1_9_2 {
				first = max(first, f.piece)
			}
			if f.loose {
				first = max(first, p-f.far)
			}
			for q-before > first && buf[q-before-1] == buf[p] {
				before++
			}
			if after <= run && before+after >= run {
				q += after - run
				if f.lost(q) {
					q = f.piece
				}
				continue
			}
			q -= before
			if f.lost(q) {
				q = f.piece
				continue
			}
			if floor == p && f.release >= V1_8_2 {
				if length := min(run, before+after); length > best {
					if p-q > f.far {
						return found
					}
					best = length
					found = match{p, length, p - q}
				}
				q -= f.back(q)
			}
			continue
		}
		q -= f.back(q + at)
	}
	if f.dict != nil && tries > 0 && !(f.loose && p-f.low >= f.far) {
		return f.inDict(p, floor, tries, found, best)
	}
	return found
}

// inDict goes on with the search of find in the attached dictionary.
func (f *finder) inDict(p, floor, tries int, found match, best int) match {
	d := f.dict
	old := d.history.buf
	gap := p - f.low + len(old) // the distance is this less the position
	h := f.hash(load32(f.buf, p))
	q, chained := 0, d.finder != nil
	if chained {
		q = int(d.finder.head[h]) - 1
	} else if h < 1<<midHashBits {
		q = int(d.mid.short[h]) - 1
	} else {
		q = int(d.mid.long[h-1<<midHashBits]) - 1
	}
	for ; q >= 0 && gap-q <= f.far && tries > 0; tries-- {
		if length := commonIn(old, q, f.buf, p, f.end); length >= minMatch {
			back := 0
			for p-back > floor && q-back > 0 && old[q-back-1] == f.buf[p-back-1] {
				back++
			}
			if length += back; length > best {
				best = length
				found = match{p - back, length, gap - q}
			}
		}
		if !chained {
			break
		}
		q -= d.finder.back(q)
	}
	return found
}

// lost says if q is one of the last three positions of the history that is apart,
// which are not entered.
func (f *finder) lost(q int) bool { return q < f.piece && q >= f.piece-3 }

// runBefore says if "repeated bytes" may look at q-1.
func (f *finder) runBefore(p, q, floor int) bool {
	q--
	if q < f.low || f.lost(q) || f.release < V1_9_2 && q < f.piece {
		return false
	}
	return p-q <= f.far || f.loose || f.release == V1_8_2 && floor == p
}

// miscount is the length of a match at p with q in Linux 3.11 to 4.10, SPEC-LINUX.md.
func (f *finder) miscount(q, p int) int {
	buf, end := f.buf, f.end
	x := p + 4
	left := (end - x) % f.fault
	x += common(buf, q+4, x, end-left)
	if x < end-left {
		return x - p
	}
	y := x - (p - q)
	if f.fault == 8 {
		if left >= 4 && load32(buf, x) == load32(buf, y) {
			x += 4
			y += 4
		}
		x += 2
	}
	if x <= end-2 && buf[x] == buf[y] && buf[x+1] == buf[y+1] {
		y += 2
	}
	if x < end && buf[x] == buf[y] {
		x++
	}
	return x - p
}

// sparsest looks among the chains through a match of a length at q for the one with
// the farthest next candidate. It returns that chain's place in the match.
func (f *finder) sparsest(q, length int) (at, distance int) {
	distance = 1
	step := 16
	for i := 0; i <= length-minMatch; {
		d := f.back(q + i)
		next := i + 1
		if f.release >= V1_9_2 {
			next = i + step>>4
			step++
		}
		if d > distance {
			at, distance = i, d
			step = 16
		}
		i = next
	}
	return at, distance
}
