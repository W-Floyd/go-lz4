// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame_test

import (
	"bytes"
	"fmt"
	"io"

	"github.com/W-Floyd/go-lz4/lz4"
	"github.com/W-Floyd/go-lz4/lz4frame"
)

func ExampleProgram() {
	// lz4 of r128 and before did not make the block size less for a small file.
	fmt.Printf("%x\n", lz4frame.Program{Version: lz4.Version{Release: lz4.R128}}.Compress(nil, []byte("abc")))
	fmt.Printf("%x\n", lz4frame.Program{}.Compress(nil, []byte("abc")))
	// Output:
	// 04224d186470b90300008061626300000000ff53d132
	// 04224d186440a70300008061626300000000ff53d132
}

func Example() {
	var file bytes.Buffer
	w := lz4frame.Options{Level: 9, ContentChecksum: true}.NewWriter(&file)
	fmt.Fprint(w, "Hello, ")
	fmt.Fprint(w, "world!")
	if err := w.Close(); err != nil {
		panic(err)
	}
	data, err := io.ReadAll(lz4frame.NewReader(&file))
	fmt.Println(string(data), err)
	// Output: Hello, world! <nil>
}
