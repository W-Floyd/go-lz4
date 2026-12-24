// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"strconv"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

var benchmarks = []struct {
	name        string
	size, count int
}{{"4K", 4096, 64}, {"64K", 65536, 8}, {"4M", 4 << 20, 1}}

func eachInput(b *testing.B, f func(b *testing.B, all [][]byte)) {
	for _, m := range benchmarks {
		var all [][]byte
		for i := range m.count {
			r := lz4test.NewRNG(i)
			all = append(all, append(lz4test.Words(r, m.size/2), lz4test.Mixed(r, m.size/2)...))
		}
		b.Run(m.name, func(b *testing.B) {
			b.SetBytes(int64(m.size * m.count))
			b.ReportAllocs()
			f(b, all)
		})
	}
}

func BenchmarkCompress(b *testing.B) {
	run := func(name string, compress func(dst, src []byte) []byte) {
		b.Run(name, func(b *testing.B) {
			eachInput(b, func(b *testing.B, all [][]byte) {
				var dst []byte
				for b.Loop() {
					for _, src := range all {
						dst = compress(dst[:0], src)
					}
				}
			})
		})
	}
	run("fast", Compress)
	for _, level := range []int{1, 3, 9, 10, 12} {
		run("hc"+strconv.Itoa(level), func(dst, src []byte) []byte { return CompressHC(dst, src, level) })
	}
}

func BenchmarkDecompress(b *testing.B) {
	eachInput(b, func(b *testing.B, all [][]byte) {
		size := len(all[0])
		var packed [][]byte
		for _, src := range all {
			packed = append(packed, Compress(nil, src))
		}
		dst := make([]byte, 0, size)
		for b.Loop() {
			for _, src := range packed {
				if _, err := Decompress(dst, src, size); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
