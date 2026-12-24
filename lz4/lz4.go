// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package lz4 compresses to LZ4 blocks exactly as the LZ4 library does, any of its
// releases from r116 on: the same input gives the same bytes. It also decompresses
// blocks of any compressor.
//
// A block has no header, checksum or length. For .lz4 files, which have, there is
// package lz4frame.
package lz4

// Compress appends the compressed form of src to dst, as LZ4_compress_default does in
// the latest release on a 64-bit machine. Version has it for others.
func Compress(dst, src []byte) []byte { return Version{}.Compress(dst, src) }

// CompressFast is Compress with an acceleration, as LZ4_compress_fast has it.
func CompressFast(dst, src []byte, acceleration int) []byte {
	return Version{}.CompressFast(dst, src, acceleration)
}

// CompressHC is LZ4_compress_HC of the latest release, with levels 1 to 12.
func CompressHC(dst, src []byte, level int) []byte { return Version{}.CompressHC(dst, src, level) }
