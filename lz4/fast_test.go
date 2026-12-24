// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"strconv"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

// releasesFast has the first release of each behaviour of the fast compressor, and
// v1.9.3, the first with a limit to the acceleration.
var releasesFast = []Release{R116, R118, R125, R129, V1_7_3, V1_8_2, V1_9_3, V1_11_0}

var machines = []struct {
	machine Machine
	name    string
	program string
}{
	{LittleEndian64, "amd64", "fast-amd64"},
	{ARM64, "arm64", "fast"},
	{LittleEndian32, "386", "fast-386"},
	{BigEndian64, "s390x", "fast-s390x"},
}

func compressorsFast() (all []lz4test.Compressor) {
	for _, m := range machines {
		for _, r := range releasesFast {
			if m.machine == BigEndian64 && r >= R118 && r < R125 {
				continue // these do not work there
			}
			for _, a := range []int{1, 2, 3, 8, 17, 300, 100000} {
				if r < R129 && a > 1 {
					break
				}
				mode := "fast"
				if r < R129 {
					mode = "default"
				}
				all = append(all, lz4test.Compressor{
					Name: r.tag() + "-" + m.name + "-" + strconv.Itoa(a),
					Compress: func(dst, src []byte) []byte {
						return Version{Release: r, Machine: m.machine}.CompressFast(dst, src, a)
					},
					Program: m.program,
					Args:    []string{r.tag(), mode, strconv.Itoa(a)},
				})
			}
		}
	}
	return all
}

func TestCompareFast(t *testing.T) { lz4test.Compare(t, compressorsFast(), lz4test.Groups) }

func TestGoldenFast(t *testing.T) {
	lz4test.Golden(t, compressorsFast(), lz4test.GoldenInputs(), "testdata/fast.txt", *update)
}
