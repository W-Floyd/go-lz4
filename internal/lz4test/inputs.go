// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package lz4test holds what the tests of the formats share.
package lz4test

import "fmt"

// RNG is xorshift64*: golden vectors must not depend on the standard library.
type RNG uint64

func NewRNG(seed int) *RNG {
	r := RNG(uint64(seed+1) * 0x9E3779B97F4A7C15)
	return &r
}

func (r *RNG) next() uint64 {
	x := uint64(*r)
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	*r = RNG(x)
	return x * 0x2545F4914F6CDD1D >> 8
}

func (r *RNG) N(n int) int         { return int(r.next() % uint64(n)) }
func (r *RNG) pick(from []int) int { return from[r.N(len(from))] }
func (r *RNG) near(from []int) int { return max(r.pick(from)+r.N(5)-2, 1) }

func (r *RNG) Noise(b []byte, n, symbols int) []byte {
	for range n {
		b = append(b, byte(r.N(symbols)))
	}
	return b
}

func CopyBack(b []byte, dist, n int) []byte {
	if dist > len(b) {
		return b
	}
	for range n {
		b = append(b, b[len(b)-dist])
	}
	return b
}

var (
	edgeDist = []int{1, 2, 3, 4, 5, 7, 8, 9, 256, 4096, 16384, 32768, 65533, 65536}
	edgeLen  = []int{3, 4, 5, 6, 8, 12, 16, 18, 19, 20, 33, 36, 40, 64, 128, 273, 274, 529, 2048, 4097}
	edgeRun  = []int{1, 2, 3, 5, 13, 14, 15, 16, 64, 65, 269, 270, 271, 524, 525, 526}
)

func constant(_ *RNG, n int) []byte { return make([]byte, n) }

func Symbols(k int) func(*RNG, int) []byte {
	return func(r *RNG, n int) []byte { return r.Noise(nil, n, k) }
}

// copies alternates literal runs and copies with sizes at the format's limits.
func copies(r *RNG, n int) (b []byte) {
	k := r.pick([]int{4, 32, 256})
	for len(b) < n {
		b = r.Noise(b, r.near(edgeRun)*r.N(2)+r.N(5), k)
		b = CopyBack(b, r.near(edgeDist), r.near(edgeLen))
	}
	return b[:n]
}

// ladders plants ever longer prefixes of a string at ever greater distances,
// so that searches go through many steps.
func ladders(r *RNG, n int) (b []byte) {
	for len(b) < n {
		size := r.pick([]int{6, 10, 12, 36, 60, 140})
		s := r.Noise(nil, size, 256)
		gap := r.pick([]int{0, 3, 40, 700, 5000, 9000})
		for at := size; at > 1; at -= 1 + r.N(3) {
			b = append(b, s[:at]...)
			b = r.Noise(b, r.N(gap+1), r.pick([]int{16, 256}))
		}
		b = append(b, s...)
	}
	return b[:n]
}

// staggered plants, at each of a few offsets into a string, a longer copy than
// at the one before, which is what looking ahead is for.
func staggered(r *RNG, n int) (b []byte) {
	for len(b) < n {
		s := r.Noise(nil, 48, 256)
		far := r.pick([]int{0, 30, 1000, 2000, 6000, 16000})
		parts := 2 + r.N(4)
		for i := parts - 1; i >= 0; i-- {
			at := i * (1 + r.N(2))
			b = append(b, s[at:min(at+3+i*r.N(4)+r.N(6), len(s))]...)
			b = r.Noise(b, r.N(far+4), 256)
		}
		b = r.Noise(b, r.pick([]int{0, 1, 2, 3, 4, 16, 17, 18, 19}), 256)
		b = append(b, s[:r.N(len(s))]...)
	}
	return b[:n]
}

// margins sets up single decisions of the parse: a string is met again after a
// literal run of a size at a class limit, with a copy of its start and a copy
// from one or two bytes in planted earlier, close to the gain that is needed.
func margins(r *RNG, n int) (b []byte) {
	for len(b) < n {
		all := make([][]byte, 1+r.N(200))
		for i := range all {
			s := r.Noise(nil, 60, 256)
			held := r.pick([]int{4, 5, 6, 8, 12, 17, 18, 19, 20, 33})
			late := 1 + r.N(2)
			b = append(b, s[:held]...)
			b = r.Noise(b, 1+r.N(3), 256)
			end := late + held + r.N(7) - 1
			b = append(b, s[late:end]...)
			b = r.Noise(b, 1+r.N(3), 256)
			all[i] = s[:end] // to end in a match, so that the next run starts from 0
		}
		b = r.Noise(b, r.pick([]int{0, 500, 14000, 50000}), 256)
		for _, s := range all {
			b = append(b, s...)
			b = r.Noise(b, r.pick([]int{0, 1, 2, 3, 13, 14, 15, 16, 17}), 256)
		}
	}
	return b[:n]
}

// shortcuts plants strings and then, nearer, their starts one or two bytes
// shorter, at lengths where the nearer one may be preferred.
func shortcuts(r *RNG, n int) (b []byte) {
	for len(b) < n {
		all := make([][]byte, 1+r.N(300))
		for i := range all {
			all[i] = r.Noise(nil, r.pick([]int{4, 5, 8, 9, 10, 11, 12, 33, 34, 35, 36}), 256)
			b = r.Noise(append(b, all[i]...), 1+r.N(2), 256)
		}
		b = r.Noise(b, r.pick([]int{0, 1000, 20000, 55000}), 256)
		for _, cut := range []int{1 + r.N(2), 1, 0} {
			for _, s := range all {
				b = r.Noise(append(b, s[:len(s)-cut]...), 1+r.N(2), 256)
			}
			b = r.Noise(b, r.pick([]int{0, 0, 1500}), 256)
		}
	}
	return b[:n]
}

func Words(r *RNG, n int) (b []byte) {
	var dict [][]byte
	for range 300 {
		w := r.Noise(nil, 1+r.N(9), 26)
		for i := range w {
			w[i] += 'a'
		}
		dict = append(dict, append(w, ' '))
	}
	for len(b) < n {
		b = append(b, dict[r.N(1+r.N(len(dict)))]...)
	}
	return b[:n]
}

func records(r *RNG, n int) (b []byte) {
	size := 8 + 4*r.N(12)
	row := r.Noise(nil, size, 256)
	for len(b) < n {
		row[0]++
		row[r.N(size)] = byte(r.N(8))
		if r.N(20) == 0 {
			b = append(b, make([]byte, r.N(100))...)
		}
		b = append(b, row...)
	}
	return b[:n]
}

// sparse has long hash chains that are not all of one string.
func sparse(r *RNG, n int) []byte {
	b := make([]byte, n)
	every := r.pick([]int{4, 12, 40, 200})
	for i := r.N(every); i < n; i += 1 + r.N(2*every) {
		b[i] = byte(1 + r.N(3))
	}
	return b
}

// edited repeats a block with a few bytes changed each time.
func edited(r *RNG, n int) (b []byte) {
	block := r.Noise(nil, 20+r.N(400), r.pick([]int{2, 5, 64}))
	for len(b) < n {
		for range 1 + r.N(4) {
			block[r.N(len(block))] = byte(r.N(64))
		}
		b = append(b, block[r.N(8):]...)
	}
	return b[:n]
}

// Mixed joins pieces of all kinds and copies from anywhere in the window.
func Mixed(r *RNG, n int) (b []byte) {
	for len(b) < n {
		k := kinds[r.N(len(kinds)-1)]
		b = append(b, k.make(r, 1+r.N(1+n/6))...)
		for range r.N(12) {
			b = CopyBack(b, 1+r.N(65600), r.near(edgeLen))
			b = r.Noise(b, r.N(6), 256)
		}
	}
	return b[:n]
}

type kind struct {
	name string
	make func(r *RNG, n int) []byte
}

var kinds []kind

func init() {
	kinds = []kind{
		{"constant", constant},
		{"symbols2", Symbols(2)},
		{"symbols3", Symbols(3)},
		{"symbols6", Symbols(6)},
		{"symbols20", Symbols(20)},
		{"symbols256", Symbols(256)},
		{"copies", copies},
		{"ladders", ladders},
		{"staggered", staggered},
		{"margins", margins},
		{"shortcuts", shortcuts},
		{"words", Words},
		{"records", records},
		{"sparse", sparse},
		{"edited", edited},
		{"mixed", Mixed}, // last: it draws on the others
	}
}

type Input struct {
	Name string
	Data []byte
	Dict []byte
}

// Generate makes one input of each kind for each size and seed.
func Generate(sizes []int, seed, seeds int) (all []Input) {
	for _, k := range kinds {
		for _, n := range sizes {
			for s := seed; s < seed+seeds; s++ {
				all = append(all, Input{Name: fmt.Sprintf("%s-%d-%d", k.name, n, s), Data: k.make(NewRNG(s*1000+n), n)})
				if k.name == "constant" {
					break
				}
			}
		}
	}
	return all
}

// Tiny makes every string over a small alphabet, up to a length for each
// alphabet size.
func Tiny(longest map[int]int) (all []Input) {
	for k, most := range longest {
		for n := 0; n <= most; n++ {
			b := make([]byte, n)
			for more := true; more; {
				all = append(all, Input{Name: fmt.Sprintf("tiny%d-%x", k, b), Data: append([]byte(nil), b...)})
				more = false
				for i := range b {
					if b[i]++; int(b[i]) < k {
						more = true
						break
					}
					b[i] = 0
				}
			}
		}
	}
	return all
}
