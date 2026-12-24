// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

func compressorsLinux() []lz4test.Compressor {
	hc := func(level int) func(dst, src []byte) []byte {
		return func(dst, src []byte) []byte { return CompressLinuxHC(dst, src, level) }
	}
	old := func(machine Machine) func(dst, src []byte) []byte {
		return func(dst, src []byte) []byte { return CompressLinuxOldHC(dst, src, machine) }
	}
	return []lz4test.Compressor{
		{Name: "2017", Compress: CompressLinux, Program: "linux", Args: []string{"2017", "fast", "1"}},
		{Name: "2017-hc3", Compress: hc(3), Program: "linux", Args: []string{"2017", "hc", "3"}},
		{Name: "2017-hc9", Compress: hc(9), Program: "linux", Args: []string{"2017", "hc", "9"}},
		{Name: "2017-hc12", Compress: hc(12), Program: "linux", Args: []string{"2017", "hc", "12"}},
		{Name: "2013", Compress: CompressLinuxOld, Program: "linux", Args: []string{"2013", "fast", "1"}},
		{Name: "2013-hc", Compress: old(LittleEndian64), Program: "linux", Args: []string{"2013", "hc", "9"}},
		{Name: "2013-hc-32", Compress: old(LittleEndian32), Program: "linux", Args: []string{"2013-32", "hc", "9"}},
		{Name: "zfs", Compress: CompressLinuxOld, Program: "linux", Args: []string{"zfs-old", "fast", "1"}},
	}
}

func TestCompareLinux(t *testing.T) { lz4test.Compare(t, compressorsLinux(), lz4test.Groups) }

func TestGoldenLinux(t *testing.T) {
	lz4test.Golden(t, compressorsLinux(), lz4test.GoldenInputs(), "testdata/linux.txt", *update)
}

// The fault of "lz4hc" in Linux 3.11 to 4.10, as in SPEC-LINUX.md.
func TestLinuxOldHC(t *testing.T) {
	for _, e := range []struct {
		in, out64, back64, out32 string
	}{
		{"abcdcdeabcdeabcdeefghxyz", "96 61 62 63 64 63 64 65 61 62 05 00 50 67 68 78 79 7a", "abcdcdeabcdeabcdeabghxyz",
			"94 61 62 63 64 63 64 65 61 62 05 00 70 65 66 67 68 78 79 7a"},
		{"cdeabcdabcdeabcdbcdvwxyz", "92 63 64 65 61 62 63 64 61 62 09 00 90 64 62 63 64 76 77 78 79 7a", "cdeabcdabcdeabcdbcdvwxyz",
			"93 63 64 65 61 62 63 64 61 62 09 00 80 62 63 64 76 77 78 79 7a"},
	} {
		for _, m := range []struct {
			machine   Machine
			out, back string
		}{{LittleEndian64, e.out64, e.back64}, {LittleEndian32, e.out32, e.in}} {
			out := CompressLinuxOldHC(nil, []byte(e.in), m.machine)
			if string(out) != string(unhex(m.out)) {
				t.Errorf("%s: % x, want %s", e.in, out, m.out)
			}
			if back, err := Decompress(nil, out, len(e.in)); err != nil || string(back) != m.back {
				t.Errorf("%s: back to %q, %v", e.in, back, err)
			}
		}
	}
}
