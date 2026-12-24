// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4_test

import (
	"fmt"
	"strings"

	"github.com/W-Floyd/go-lz4/lz4"
)

func Example() {
	block := []byte(strings.Repeat("LZ4 in pure Go. ", 20))
	out := lz4.CompressHC(nil, block, 9)
	back, err := lz4.Decompress(nil, out, len(block))
	fmt.Println(len(block), len(out), string(back) == string(block), err)
	// Output: 320 28 true <nil>
}

func ExampleVersion() {
	block := []byte("edabcdabcdefedabcdefabcdef-hbvwxyz")
	for _, r := range []lz4.Release{lz4.V1_7_3, lz4.V1_10_0, lz4.Latest} {
		fmt.Printf("%x\n", lz4.Version{Release: r}.CompressHC(nil, block, 1))
	}
	// Output:
	// 5165646162630400336566650800020600802d6862767778797a
	// 5165646162630400336566650800020e00802d6862767778797a
	// 5165646162630400336566650800020600802d6862767778797a
}

func ExampleVersion_CompressDestSize() {
	block := []byte(strings.Repeat("LZ4 in pure Go. ", 20))
	out, used := lz4.Version{}.CompressDestSize(nil, block, 24)
	fmt.Println(len(out), used)
	// Output: 24 22
}

func ExampleStream() {
	dict := []byte("The quick brown fox jumps over the lazy dog.")
	s := lz4.Version{}.NewStream()
	s.LoadDict(dict)
	out := s.Compress(nil, []byte("A quick brown fox jumps over the dog."), 1, true)
	block, err := lz4.DecompressDict(nil, out, dict, 100)
	fmt.Printf("%d %s %v\n", len(out), block, err)
	// Output: 11 A quick brown fox jumps over the dog. <nil>
}
