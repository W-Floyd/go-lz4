// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

const windowSize = 4096

// cell is how to reach a position of the window: by a match of a length over 1 that
// ends there, or else by a literal. The run is of literals, and prices are in quarters
// of a byte.
type cell struct {
	price            int64
	run              int
	length, distance int32
}

func literalsPrice(run int) int64 {
	price := 4 * int64(run)
	if run >= 15 {
		price += 4 * int64(1+(run-15)/255)
	}
	return price
}

func matchPrice(length int) int64 {
	if length >= 19 {
		return 4 * int64(4+(length-19)/255)
	}
	return 4 * 3
}

// optimal is levels 10 to 12 of v1.8.1 on, SPEC-OPT.md.
func (f *finder) optimal(o *output, set settings) {
	last := len(f.buf) - f.release.margin()
	for p := o.at; p <= last && !o.full; {
		m := f.findFor(p, minMatch-1)
		if m.length == 0 {
			p++
			continue
		}
		f.path = f.path[:0]
		if m.length > set.enough {
			f.path = append(f.path, m)
			p = m.end()
		} else {
			p = f.window(m, p-o.at, last, set)
		}
		for i := len(f.path) - 1; i >= 0; i-- {
			o.add(f.path[i])
		}
	}
}

func (f *finder) findFor(p, floor int) match {
	m := f.find(p, p, floor)
	if f.speed && m.length > 18 && m.length <= 36 {
		m.length = 18
	}
	return m
}

// window leaves the matches in f.path, last first, and returns where they and the
// literals after them end.
func (f *finder) window(first match, pending, last int, set settings) int {
	cells := &f.cells
	p := first.start
	for c := range 4 {
		cells[c] = cell{price: literalsPrice(pending + c), run: pending + c, length: 1}
	}
	end := f.add(first, 0, 0)
	c := 1
	for ; c < end && p+c <= last; c++ {
		here, next := cells[c].price, cells[c+1].price
		floor := minMatch - 1
		f.tries = set.tries
		if f.release >= V1_11_0 {
			if next <= here {
				continue
			}
			if f.speed && next < here+4 {
				if end-c > 4 {
					continue
				}
				f.tries = set.small
			}
		} else if set.enough == windowSize-1 {
			if next <= here && cells[c+4].price < here+4*3 {
				continue
			}
		} else {
			if next <= here {
				continue
			}
			floor = end - c
		}
		m := f.findFor(p+c, floor)
		if m.length == 0 {
			continue
		}
		if m.length > set.enough || c+m.length >= windowSize {
			f.path = append(f.path, m)
			f.trace(p, c)
			f.tries = set.tries
			return m.end()
		}
		if f.release < V1_11_0 {
			run := cells[c].run
			for i := 1; i <= 3; i++ {
				price := here - literalsPrice(run) + literalsPrice(run+i)
				if price < cells[c+i].price {
					cells[c+i] = cell{price: price, run: run + i, length: 1}
				}
			}
		}
		end = f.add(m, c, end)
	}
	f.tries = set.tries
	f.trace(p, end)
	return p + end
}

// add enters a match at cell c. It returns the new farthest end of a match.
func (f *finder) add(m match, c, end int) int {
	cells := &f.cells
	run := cells[c].run
	var before int64
	if f.release < V1_11_0 && cells[c].length > 1 {
		run = 0
	}
	if run <= c {
		before = cells[c-run].price
	}
	before += literalsPrice(run)
	least := int64(1) // by how much a price must be less to replace an equal one
	if !f.speed {
		least = 0
	} else if f.release >= V1_11_0 {
		before++
	}
	after := 0
	if f.release < V1_11_0 {
		after = run
	}
	farthest := end
	for length := minMatch; length <= m.length; length++ {
		at := c + length
		price := before + matchPrice(length)
		if at > end+3 || price+least <= cells[at].price {
			cells[at] = cell{price, after, int32(length), int32(m.distance)}
			if length == m.length {
				farthest = max(end, at)
			}
		}
	}
	for i := 1; i <= 3; i++ {
		cells[farthest+i] = cell{price: cells[farthest].price + int64(4*i), run: i, length: 1}
	}
	return farthest
}

func (f *finder) trace(p, c int) {
	for c > 0 {
		m := f.cells[c]
		c -= int(m.length)
		if m.length > 1 {
			f.path = append(f.path, match{p + c, int(m.length), int(m.distance)})
		}
	}
}
