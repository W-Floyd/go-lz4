// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"math"
	"math/bits"
	"sync"
)

const (
	treeDistance = 65534
	treeCells    = windowSize + 1
)

// matcher is the tree search of SPEC-OPT.md. Positions are kept plus 1, 0 being none.
type matcher struct {
	buf      []byte
	root     [1 << chainHashBits]int32
	child    [1 << 16][2]int32 // the lower and the higher, by position mod 65536
	next     int               // all before it are entered, or never will be
	low, end int
	margin   int
	settings
	bigEndian bool
	found     []match

	cells [treeCells + 1]cell
}

var matchers = sync.Pool{New: func() any { return new(matcher) }}

// search enters p and leaves the matches in t.found, each longer than the one before.
func (t *matcher) search(p int) { t.searchTo(p, t.end) }

// enter is search if the matches do not matter. How much longer than windowSize one is does
// not matter to the tree, and to find out takes long in a long run of one byte.
func (t *matcher) enter(p int) { t.searchTo(p, min(t.end, p+windowSize+1)) }

func (t *matcher) searchTo(p, end int) {
	buf := t.buf
	t.found = t.found[:0]
	t.next = p + 1
	w := load32(buf, p)
	if t.bigEndian {
		w = bits.ReverseBytes32(w)
	}
	root := &t.root[hashHC(w)]
	q := int(*root) - 1
	if q >= p {
		q = -1 // a dictionary is entered twice
	}
	*root = int32(p + 1)
	lower, higher := &t.child[p&maxDistance][0], &t.child[p&maxDistance][1]
	longest := minMatch - 1
	for tries := t.tries; q >= max(t.low, p-treeDistance) && tries > 0; tries-- {
		length := common(buf, q, p, end)
		if length > longest {
			longest = length
			t.found = append(t.found, match{p, length, p - q})
			if length > windowSize {
				break
			}
		}
		if p+length >= end {
			break
		}
		at := &t.child[q&maxDistance]
		if buf[p+length] < buf[q+length] {
			*higher = int32(q + 1)
			higher = &at[0]
			q = int(at[0]) - 1
		} else {
			*lower = int32(q + 1)
			lower = &at[1]
			q = int(at[1]) - 1
		}
	}
	*lower, *higher = 0, 0
}

// piece enters what is left of buf, which ends a piece of the history.
func (t *matcher) piece(buf []byte, low int) {
	t.buf, t.low = buf, low
	t.end = len(buf) - lastLiterals
	for t.tries > 0 && t.next <= len(buf)-t.margin {
		t.enter(t.next)
	}
	t.buf = nil
}

func (t *matcher) prepare(v Version, set settings) {
	clear(t.root[:])
	t.next = 0
	t.settings = set
	t.margin = v.Release.margin()
	t.bigEndian = v.Machine == BigEndian64
}

// compress does all from o.at on. What it can refer to begins at low.
func (t *matcher) compress(o *output, low int) bool {
	defer func() { t.buf = nil }()
	t.buf, t.low = o.src, low
	t.end = len(o.src) - lastLiterals
	last := len(o.src) - t.margin
	if t.tries == 0 {
		last = 0
	}
	all := t.tries > 128 // level 12 enters every position

	search := func(p int) match {
		for all && t.next < p {
			t.enter(t.next)
		}
		t.search(p)
		if len(t.found) == 0 {
			return match{}
		}
		return t.found[len(t.found)-1]
	}

	var path []match
	for p := o.at + 1; p <= last && !o.wrong; {
		longest := search(p)
		if longest.length == 0 {
			p++
			continue
		}
		path = path[:0]
		c := 0
		if longest.length <= t.enough {
			c, longest = t.window(p, p-o.at, last, t.enough, search)
		}
		start := p
		p += c
		if longest.length > 0 {
			path = append(path, longest)
			p = longest.end()
		}
		for c > 0 {
			m := t.cells[c]
			c -= int(m.length)
			if m.length > 1 {
				path = append(path, match{start + c, int(m.length), int(m.distance)})
			}
		}
		for i := len(path) - 1; i >= 0; i-- {
			o.add(path[i])
		}
	}
	_, ok := o.end()
	return ok
}

// window starts from the matches in t.found. It returns the cell where the list ends,
// and a match to follow it if one is long enough.
func (t *matcher) window(p, pending, last, enough int, search func(int) match) (int, match) {
	cells := &t.cells
	opening := func(run int) int64 { return literalsPrice(pending+run) - literalsPrice(pending) }
	each := func(most int, f func(length, distance int)) {
		i := 0
		for length := minMatch; length <= min(most, t.found[len(t.found)-1].length); length++ {
			for t.found[i].length < length {
				i++
			}
			f(length, t.found[i].distance)
		}
	}

	cells[0] = cell{length: 1}
	for c := 1; c < minMatch; c++ {
		cells[c] = cell{price: math.MaxInt64, length: 1}
	}
	each(windowSize, func(length, distance int) {
		cells[length] = cell{price: matchPrice(length), length: int32(length), distance: int32(distance)}
	})
	end := t.found[len(t.found)-1].length
	for c := 1; ; c++ {
		run, price := 1, cells[c-1].price+4
		if cells[c-1].length == 1 {
			run = cells[c-1].run + 1
			if run < c {
				price = cells[c-run].price + literalsPrice(run)
			} else {
				price = opening(run)
			}
		}
		if price < cells[c].price {
			cells[c] = cell{price: price, run: run, length: 1}
		}
		if c == end || p+c > last {
			return end, match{}
		}

		longest := search(p + c)
		if longest.length == 0 {
			continue
		}
		if longest.length > enough {
			return c, longest
		}
		here := cells[c]
		before := here.price
		if here.length == 1 {
			if here.run < c {
				before = cells[c-here.run].price + literalsPrice(here.run)
			} else {
				before = opening(here.run)
			}
		}
		each(windowSize-c, func(length, distance int) {
			at := c + length
			price := before + matchPrice(length)
			if at > end || price < cells[at].price {
				for end < at {
					end++
					cells[end] = cell{price: math.MaxInt64, length: 1}
				}
				cells[at] = cell{price, here.run, int32(length), int32(distance)}
			}
		})
	}
}
