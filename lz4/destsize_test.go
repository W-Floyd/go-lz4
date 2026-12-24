// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

func compressorsDestSize() (all []lz4test.Compressor) {
	add := func(name, program string, args []string, compress func(dst, src []byte) ([]byte, int)) {
		all = append(all, lz4test.Compressor{
			Name: name,
			Compress: func(dst, src []byte) []byte {
				at := len(dst)
				dst, used := compress(append(dst, 0, 0, 0, 0), src)
				binary.LittleEndian.PutUint32(dst[at:], uint32(used))
				return dst
			},
			Used:    true,
			Program: program,
			Args:    args,
		})
	}
	for _, size := range []int{1, 2, 13, 20, 37, 64, 270, 290, 600, 1000, 4096, 40000} {
		n := strconv.Itoa(size)
		for _, m := range machines {
			for _, r := range []Release{R129, V1_7_3, V1_8_2, V1_9_2, V1_9_3, V1_11_0} {
				v := Version{Release: r, Machine: m.machine}
				add(r.tag()+"-"+m.name+"-"+n, m.program, []string{r.tag(), "destsize:" + n, "1"}, func(dst, src []byte) ([]byte, int) {
					return v.CompressDestSize(dst, src, size)
				})
			}
		}
		for _, r := range []Release{V1_8_0, V1_8_1, V1_8_2, V1_8_3, V1_9_0, V1_9_2, V1_9_3, V1_10_0, V1_11_0} {
			for _, level := range []int{1, 3, 9, 10, 11, 12} {
				l := strconv.Itoa(level)
				add(r.tag()+"-hc-"+n+"-"+l, "hc", []string{r.tag(), "destsize:" + n, l}, func(dst, src []byte) ([]byte, int) {
					return Version{Release: r}.CompressHCDestSize(dst, src, size, level)
				})
			}
		}
	}
	return all
}

func TestCompareDestSize(t *testing.T) {
	lz4test.Compare(t, compressorsDestSize(), lz4test.Groups)
}

func TestGoldenDestSize(t *testing.T) {
	var some []lz4test.Compressor
	for _, c := range compressorsDestSize() {
		if c.Program == "fast" || c.Program == "hc" && c.Args[2] != "9" && c.Args[2] != "11" || c.Args[1] == "destsize:40000" {
			continue
		}
		some = append(some, c)
	}
	lz4test.Golden(t, some, lz4test.GoldenInputs(), "testdata/destsize.txt", *update)
}

func TestDestSize(t *testing.T) {
	src := bytes.Repeat([]byte("The quick brown fox. "), 100)
	for _, size := range []int{-1, 0, 1, 12, 30, 1000, 5000} {
		for name, compress := range map[string]func() ([]byte, int){
			"fast": func() ([]byte, int) { return Version{}.CompressDestSize([]byte("x"), src, size) },
			"3":    func() ([]byte, int) { return Version{}.CompressHCDestSize([]byte("x"), src, size, 3) },
			"1":    func() ([]byte, int) { return Version{}.CompressHCDestSize([]byte("x"), src, size, 1) },
			"12":   func() ([]byte, int) { return Version{}.CompressHCDestSize([]byte("x"), src, size, 12) },
		} {
			out, used := compress()
			if size < 1 {
				if string(out) != "x" || used != 0 {
					t.Errorf("%s, %d: %q, %d", name, size, out, used)
				}
				continue
			}
			back, err := Decompress(nil, out[1:], len(src))
			if len(out)-1 > size || err != nil || !bytes.Equal(back, src[:used]) {
				t.Errorf("%s, %d: %d bytes for %d, %v", name, size, len(out)-1, used, err)
			}
		}
	}
}
