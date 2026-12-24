// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

type example struct {
	name string
	in   []byte
	dict string
	out  string
	err  error
}

var (
	letters = strings.Repeat("abcdefghijklmnopqrstuvwxyz", 40)

	// The examples of FORMAT.md, and more.
	examples = []example{
		{name: "empty block", in: unhex("00")},
		{name: "empty block, low bits", in: unhex("0F")},
		{name: "1 literal", in: unhex("10 61"), out: "a"},
		{name: "low bits of the last token", in: unhex("1F 61"), out: "a"},
		{name: "14 literals", in: append(unhex("E0"), letters[:14]...), out: letters[:14]},
		{name: "15 literals", in: append(unhex("F0 00"), letters[:15]...), out: letters[:15]},
		{name: "269 literals", in: append(unhex("F0 FE"), letters[:269]...), out: letters[:269]},
		{name: "270 literals", in: append(unhex("F0 FF 00"), letters[:270]...), out: letters[:270]},
		{name: "offset 1", in: unhex("13 61 01 00 50 62 63 64 65 66"), out: "aaaaaaaabcdef"},
		{name: "offset 3", in: unhex("3F 61 62 63 03 00 05 50 76 77 78 79 7A"), out: strings.Repeat("abc", 9) + "vwxyz"},
		{name: "no literals", in: unhex("3F 61 62 63 03 00 00 05 02 00 50 76 77 78 79 7A"), out: "abcabcabcabcabcabcabcacacacacacvwxyz"},
		{name: "match of 18", in: unhex("1E 61 01 00 00"), out: strings.Repeat("a", 19)},
		{name: "match of 273", in: unhex("1F 61 01 00 FE 00"), out: strings.Repeat("a", 274)},
		{name: "match of 274", in: unhex("1F 61 01 00 FF 00 00"), out: strings.Repeat("a", 275)},
		{name: "dictionary", in: unhex("04 03 00 50 76 77 78 79 7A"), dict: "abcde", out: "cdecdecdvwxyz"},
		{name: "all of the dictionary", in: unhex("01 05 00 00"), dict: "abcde", out: "abcde"},
		{name: "no last literals", in: unhex("13 61 01 00 00"), out: "aaaaaaaa"},
		{name: "4 last literals", in: unhex("13 61 01 00 40 62 63 64 65"), out: "aaaaaaaabcde"},
		{name: "late match", in: unhex("12 61 01 00 50 62 63 64 65 66"), out: "aaaaaaabcdef"},

		{name: "no bytes", err: ErrTruncated},
		{name: "literals missing", in: unhex("20 61"), err: ErrTruncated},
		{name: "half an offset", in: unhex("10 61 62"), err: ErrTruncated},
		{name: "nothing after the match", in: unhex("13 61 01 00"), err: ErrTruncated},
		{name: "literal length does not end", in: unhex("F0 FF FF"), err: ErrTruncated},
		{name: "match length does not end", in: unhex("1F 61 01 00 FF"), err: ErrTruncated},
		{name: "offset too far", in: unhex("13 61 02 00 50 62 63 64 65 66"), err: ErrCorrupt},
		{name: "offset 0", in: unhex("13 61 00 00 50 62 63 64 65 66"), err: ErrCorrupt},
		{name: "offset before the dictionary", in: unhex("01 06 00 00"), dict: "abcde", err: ErrCorrupt},
	}
)

func TestExamples(t *testing.T) {
	for _, e := range examples {
		t.Run(e.name, func(t *testing.T) {
			for _, prefix := range []string{"", "some output"} {
				for _, spare := range []int{0, 5, 2000} {
					dst := append(make([]byte, 0, len(prefix)+spare), prefix...)
					for _, limit := range []int{len(e.out), len(e.out) + 1, math.MaxInt} {
						if e.err != nil {
							limit += 1000
						}
						if limit < 0 {
							continue
						}
						out, err := DecompressDict(dst, e.in, []byte(e.dict), limit)
						if err != e.err || string(out) != prefix+e.out {
							t.Errorf("limit %d: %q, %v", limit, out, err)
						}
					}
					if e.err != nil {
						continue
					}
					for limit := -1; limit < min(len(e.out), 40); limit++ {
						if out, err := DecompressDict(dst, e.in, []byte(e.dict), limit); err != ErrLimit || string(out) != prefix {
							t.Errorf("limit %d: %q, %v", limit, out, err)
						}
					}
					for n := range len(e.out) + 3 {
						out, err := DecompressPartial(dst, e.in, []byte(e.dict), n)
						if err != nil || string(out) != prefix+e.out[:min(n, len(e.out))] {
							t.Errorf("partial %d: %q, %v", n, out, err)
						}
					}
					out, used, err := DecompressSize(dst, append(bytes.Clone(e.in), "more"...), []byte(e.dict), len(e.out))
					if err != nil || used != len(e.in) || string(out) != prefix+e.out {
						t.Errorf("size: %q, %d of %d, %v", out, used, len(e.in), err)
					}
				}
			}
		})
	}
}

// A cut block either ends between two sequences or is truncated, and gives the
// start of the output.
func TestCut(t *testing.T) {
	for _, e := range examples {
		if e.err != nil {
			continue
		}
		for n := range e.in {
			out, err := DecompressPartial(nil, e.in[:n], []byte(e.dict), math.MaxInt)
			if err != nil && err != ErrTruncated || !strings.HasPrefix(e.out, string(out)) {
				t.Errorf("%s cut to %d: %q, %v", e.name, n, out, err)
			}
			if whole, err2 := DecompressDict(nil, e.in[:n], []byte(e.dict), math.MaxInt); err2 != err || err == nil && !bytes.Equal(whole, out) {
				t.Errorf("%s cut to %d: %q, %v", e.name, n, whole, err2)
			}
		}
	}
}

// reference decodes one byte at a time.
func reference(src, dict []byte, limit int) ([]byte, error) {
	all := bytes.Clone(dict)
	room := func(n int) bool { return len(all)-len(dict)+n <= limit }
	next := func() (int, bool) {
		if len(src) == 0 {
			return 0, false
		}
		b := src[0]
		src = src[1:]
		return int(b), true
	}
	length := func(n int) (int, bool) {
		for more := n == 15; more; {
			b, ok := next()
			if !ok {
				return 0, false
			}
			n += b
			more = b == 255
		}
		return n, true
	}
	for {
		token, ok := next()
		if !ok {
			return nil, ErrTruncated
		}
		run, ok := length(token >> 4)
		if !ok {
			return nil, ErrTruncated
		}
		for range run {
			b, ok := next()
			if !ok {
				return nil, ErrTruncated
			}
			all = append(all, byte(b))
		}
		if !room(0) {
			return nil, ErrLimit
		}
		if len(src) == 0 {
			return all[len(dict):], nil
		}
		low, _ := next()
		high, ok := next()
		if !ok {
			return nil, ErrTruncated
		}
		offset := high<<8 | low
		n, ok := length(token & 15)
		if !ok {
			return nil, ErrTruncated
		}
		if offset == 0 || offset > len(all) {
			return nil, ErrCorrupt
		}
		if !room(n + 4) {
			return nil, ErrLimit
		}
		for range n + 4 {
			all = append(all, all[len(all)-offset])
		}
	}
}

func FuzzDecompress(f *testing.F) {
	for _, e := range examples {
		f.Add(e.in, []byte(e.dict), 3000, 7)
	}
	f.Add(randomBlock(1, 400), []byte("abc"), 100000, 100)
	f.Fuzz(func(t *testing.T, src, dict []byte, limit, spare int) {
		limit = min(limit, 1<<20)
		want, wantErr := reference(src, dict, max(limit, -1))
		if limit < 0 {
			wantErr = ErrLimit
		}
		dst := make([]byte, 3, 3+uint(spare)%5000)
		out, err := DecompressDict(dst, src, dict, limit)
		// With several faults the two may meet different ones first.
		if (err == nil) != (wantErr == nil) {
			t.Fatalf("%v, want %v", err, wantErr)
		}
		if err == nil && !bytes.Equal(out[3:], want) {
			t.Fatalf("%x, want %x", out[3:], want)
		}
		if err != nil {
			if len(out) != 3 {
				t.Fatal("output with an error")
			}
			return
		}
		for _, n := range []int{len(want) / 3, max(len(want)-1, 0)} {
			if part, err := DecompressPartial(dst, src, dict, n); err != nil || !bytes.Equal(part[3:], want[:n]) {
				t.Fatalf("partial %d: %x, %v", n, part[3:], err)
			}
		}
	})
}

// randomBlock makes a valid block with offsets and lengths of all kinds.
func randomBlock(seed, sequences int) (b []byte) {
	r := lz4test.NewRNG(seed)
	extend := func(n int) {
		for n -= 15; n >= 0; n -= 255 {
			b = append(b, byte(min(n, 255)))
		}
	}
	size := 0
	for range sequences {
		run := []int{0, 1, 3, 8, 14, 15, 16, 40, 270}[r.N(9)]
		length := []int{0, 1, 4, 12, 14, 15, 16, 60, 270}[r.N(9)]
		if size == 0 {
			run++
		}
		b = append(b, byte(min(run, 15)<<4|min(length, 15)))
		extend(run)
		b = r.Noise(b, run, 256)
		size += run
		offset := 1 + r.N(min(size, 65535))
		if r.N(3) > 0 {
			offset = 1 + r.N(min(size, 20))
		}
		b = append(b, byte(offset), byte(offset>>8))
		extend(length)
		size += length + 4
	}
	return append(b, 0x10, 'z')
}

func TestReference(t *testing.T) {
	for seed := range 300 {
		b := randomBlock(seed, 1+seed*2)
		want, err := reference(b, nil, math.MaxInt)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := Decompress(nil, b, len(want)); err != nil || !bytes.Equal(out, want) {
			t.Errorf("seed %d: %v", seed, err)
		}
		if _, err := Decompress(nil, b, len(want)-1); !errors.Is(err, ErrLimit) {
			t.Errorf("seed %d: %v with a limit that is too low", seed, err)
		}
		out, used, err := DecompressSize(nil, append(bytes.Clone(b), 1, 2, 3), nil, len(want))
		if err != nil || used != len(b) || !bytes.Equal(out, want) {
			t.Errorf("seed %d: size: %d of %d, %v", seed, used, len(b), err)
		}
	}
}
