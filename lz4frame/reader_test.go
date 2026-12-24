// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"bytes"
	"encoding/hex"
	"io"
	"math"
	"strings"
	"testing"
	"testing/iotest"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

const (
	plain  = "04 22 4D 18 60 40 82"
	short  = "0A 00 00 00 13 61 01 00 50 62 63 64 65 66"
	legacy = "02 21 4C 18 0A 00 00 00 13 61 01 00 50 62 63 64 65 66"
	linked = "08 00 00 80 61 62 63 64 65 66 67 68 09 00 00 00 04 08 00 50 56 56 56 56 56 00 00 00 00"
)

// The examples of FORMAT.md, and more.
var frames = []struct {
	name, in, out string
	err           error
}{
	{"nothing", plain + "00 00 00 00", "", nil},
	{"stored", plain + "03 00 00 80 61 62 63 00 00 00 00", "abc", nil},
	{"one block", plain + short + "00 00 00 00", "aaaaaaaabcdef", nil},
	{"content checksum", "04 22 4D 18 64 40 A7 03 00 00 80 61 62 63 00 00 00 00 FF 53 D1 32", "abc", nil},
	{"block checksum", "04 22 4D 18 70 40 AD" + short + "51 05 9E D9 00 00 00 00", "aaaaaaaabcdef", nil},
	{"content size", "04 22 4D 18 68 40 03 00 00 00 00 00 00 00 87 03 00 00 80 61 62 63 00 00 00 00", "abc", nil},
	{"dictionary id", "04 22 4D 18 69 40 03 00 00 00 00 00 00 00 07 00 00 00 0A 03 00 00 80 61 62 63 00 00 00 00", "abc", nil},
	{"linked", "04 22 4D 18 40 40 C0" + linked, "abcdefghabcdefghVVVVV", nil},
	{"stored block of 0", plain + "03 00 00 80 61 62 63 00 00 00 80 03 00 00 80 64 65 66 00 00 00 00", "abcdef", nil},
	{"skippable", "50 2A 4D 18 05 00 00 00 68 65 6C 6C 6F", "", nil},
	{"legacy", legacy, "aaaaaaaabcdef", nil},
	{"legacy, appended size", legacy + "0D 00 00 00", "aaaaaaaabcdef", nil},
	{"legacy, nothing", "02 21 4C 18", "", nil},
	{"legacy twice, appended size", legacy + legacy + "1A 00 00 00", "aaaaaaaabcdefaaaaaaaabcdef", nil},
	{"all kinds", plain + short + "00 00 00 00 5F 2A 4D 18 00 00 00 00" + legacy + plain + short + "00 00 00 00", strings.Repeat("aaaaaaaabcdef", 3), nil},

	{"no input", "", "", ErrTruncated},
	{"other data", "61 62 63 64 65", "", ErrFormat},
	{"wrong header check", "04 22 4D 18 60 40 00 00 00 00 00", "", ErrChecksum},
	{"wrong version", "04 22 4D 18 A0 40 82 00 00 00 00", "", ErrCorrupt},
	{"reserved flag", "04 22 4D 18 62 40 82 00 00 00 00", "", ErrCorrupt},
	{"block size code 3", "04 22 4D 18 60 30 82 00 00 00 00", "", ErrCorrupt},
	{"block too large", plain + "01 00 01 80", "", ErrCorrupt},
	{"wrong content checksum", "04 22 4D 18 64 40 A7 03 00 00 80 61 62 63 00 00 00 00 FF 53 D1 33", "abc", ErrChecksum},
	{"wrong block checksum", "04 22 4D 18 70 40 AD" + short + "51 05 9E D8 00 00 00 00", "", ErrChecksum},
	{"wrong content size", "04 22 4D 18 68 40 03 00 00 00 00 00 00 00 87 02 00 00 80 61 62 00 00 00 00", "ab", ErrChecksum},
	{"independent, but refers back", plain + linked, "abcdefgh", ErrCorrupt},
	{"no end mark", plain + short, "aaaaaaaabcdef", ErrTruncated},
	{"trailing", plain + short + "00 00 00 00 01", "aaaaaaaabcdef", ErrTrailing},
	{"trailing zeros", plain + short + "00 00 00 00 00 00 00 00", "aaaaaaaabcdef", ErrTrailing},
	{"legacy, zeros", legacy + "00 00 00 00 00 00 00 00", "aaaaaaaabcdef", ErrTrailing},
	{"legacy, trailing", legacy + "FF FF FF 7F 00", "aaaaaaaabcdef", ErrTrailing},
	{"legacy, wrong appended size", legacy + "0E 00 00 00", "aaaaaaaabcdef", ErrTruncated},
}

func TestReader(t *testing.T) {
	for _, f := range frames {
		t.Run(f.name, func(t *testing.T) {
			in := unhex(f.in)
			out, err := Decompress([]byte("x"), in, math.MaxInt)
			if string(out) != "x"+f.out || err != f.err {
				t.Errorf("Decompress: %q, %v", out, err)
			}
			if out, err := Decompress(nil, in, len(f.out)); string(out) != f.out || err != f.err {
				t.Errorf("Decompress to the exact size: %q, %v", out, err)
			}
			if f.out != "" {
				if out, err := Decompress(nil, in, len(f.out)-1); string(out) != f.out[:len(f.out)-1] || err != ErrLimit {
					t.Errorf("Decompress to less: %q, %v", out, err)
				}
			}
			out, err = io.ReadAll(iotest.OneByteReader(NewReader(iotest.HalfReader(bytes.NewReader(in)))))
			if string(out) != f.out || err != f.err {
				t.Errorf("Reader: %q, %v", out, err)
			}
			var b bytes.Buffer
			if _, err := NewReader(iotest.DataErrReader(bytes.NewReader(in))).WriteTo(&b); b.String() != f.out || err != f.err {
				t.Errorf("WriteTo: %q, %v", &b, err)
			}
			if f.err != nil {
				return
			}
			for n := range in {
				if out, err := Decompress(nil, in[:n], math.MaxInt); !strings.HasPrefix(f.out, string(out)) || n < 4 && err == nil {
					t.Errorf("cut to %d: %q, %v", n, out, err)
				}
			}
		})
	}
}

func FuzzReader(f *testing.F) {
	for _, e := range frames {
		f.Add(unhex(e.in))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		out, err := Decompress(nil, in, 1<<20)
		if len(out) > 1<<20 {
			t.Fatal("over the limit")
		}
		if err == ErrLimit {
			return
		}
		again, err2 := io.ReadAll(NewReader(bytes.NewReader(in)))
		if err != err2 || !bytes.Equal(out, again) {
			t.Fatalf("%v, %v", err, err2)
		}
	})
}
