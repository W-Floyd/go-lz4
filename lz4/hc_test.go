// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"flag"
	"fmt"
	"strconv"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

var update = flag.Bool("update", false, "rewrite the golden files with what the programs in LZ4_ORACLES say")

func (r Release) tag() string {
	if r < 1000 {
		return fmt.Sprintf("r%d", r)
	}
	return fmt.Sprintf("v%d.%d.%d", r/10000, r/100%100, r%100)
}

// releasesHC has the first release of each behaviour of LZ4 HC, with its levels.
var releasesHC = []struct {
	release  Release
	from, to int
}{
	{R116, 0, 17}, {R124, 0, 16}, {R125, 0, 16}, {R128, 0, 16}, {V1_7_3, 0, 16}, {V1_7_5, 0, 13}, {V1_8_0, 0, 12},
	{V1_8_1, 0, 12}, {V1_8_2, 0, 12}, {V1_8_3, 0, 12}, {V1_9_2, 0, 12}, {V1_10_0, 0, 12}, {V1_11_0, 0, 12},
}

func compressorsHC(machine Machine) (all []lz4test.Compressor) {
	name, program := "", "hc"
	if machine == BigEndian64 {
		name, program = "s390x-", "hc-s390x"
	}
	for _, r := range releasesHC {
		for level := r.from; level <= r.to; level++ {
			all = append(all, lz4test.Compressor{
				Name: r.release.tag() + "-" + name + strconv.Itoa(level),
				Compress: func(dst, src []byte) []byte {
					return Version{Release: r.release, Machine: machine}.CompressHC(dst, src, level)
				},
				Program: program,
				Args:    []string{r.release.tag(), "default", strconv.Itoa(level)},
			})
		}
	}
	return all
}

func TestCompareHC(t *testing.T) {
	lz4test.Compare(t, append(compressorsHC(LittleEndian64), compressorsHC(BigEndian64)...), lz4test.Groups)
}

func TestGoldenHC(t *testing.T) {
	var some []lz4test.Compressor
	for _, c := range append(compressorsHC(LittleEndian64), compressorsHC(BigEndian64)...) {
		if c.Program == "hc-s390x" && c.Args[2] != "3" && c.Args[2] != "1" && c.Args[2] != "11" {
			continue
		}
		switch c.Args[2] {
		case "0", "1", "3", "8", "9", "10", "11", "12":
			some = append(some, c)
		}
	}
	lz4test.Golden(t, some, lz4test.GoldenInputs(), "testdata/hc.txt", *update)
}
