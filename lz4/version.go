// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

// Release is a release of the LZ4 library. Its value is the library's own version
// number: 116 for r116, 10904 for v1.9.4. The zero value is Latest.
//
// Other values are taken as the last release before them, so a later release than
// is known here has the output of Latest.
type Release int

// Releases before r116 were not looked at.
const (
	R116    Release = 116
	R117    Release = 117
	R118    Release = 118
	R119    Release = 119
	R120    Release = 120
	R121    Release = 121
	R122    Release = 122
	R123    Release = 123
	R124    Release = 124
	R125    Release = 125
	R126    Release = 126
	R127    Release = 127
	R128    Release = 128
	R129    Release = 129
	R130    Release = 130
	R131    Release = 131
	V1_7_3  Release = 10703
	V1_7_4  Release = 10704 // also v1.7.4.2
	V1_7_5  Release = 10705
	V1_8_0  Release = 10800
	V1_8_1  Release = 10801 // also v1.8.1.2
	V1_8_2  Release = 10802
	V1_8_3  Release = 10803
	V1_9_0  Release = 10900
	V1_9_1  Release = 10901
	V1_9_2  Release = 10902
	V1_9_3  Release = 10903
	V1_9_4  Release = 10904
	V1_10_0 Release = 11000
	V1_11_0 Release = 11100
	V1_11_1 Release = 11101

	Latest = V1_11_1
)

func (r Release) orLatest() Release {
	if r == 0 {
		return Latest
	}
	return r
}

// Machine is the kind of machine that a compressor ran on, where it matters.
type Machine int

const (
	// LittleEndian64 is x86-64 and most others.
	LittleEndian64 Machine = iota
	// LittleEndian32 is 32-bit x86 and ARM.
	LittleEndian32
	// ARM64 is 64-bit ARM. It differs from LittleEndian64 only in r118 to r124, which
	// did not know it.
	ARM64
	// BigEndian64 is s390x, and older 64-bit PowerPC.
	BigEndian64
)

// Version is a build of the LZ4 library, whose compressors its methods reproduce. The
// zero value is the latest release on a 64-bit little-endian machine.
type Version struct {
	Release Release
	Machine Machine
}
