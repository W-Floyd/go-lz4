// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package xxh32

import "testing"

func TestSum(t *testing.T) {
	hundred := make([]byte, 100)
	for i := range hundred {
		hundred[i] = byte(i)
	}
	for _, e := range []struct {
		in   string
		want uint32
	}{
		{"", 0x02CC5D05},
		{"a", 0x550D7456},
		{"abc", 0x32D153FF},
		{"0123456789abcdef", 0xC2C45B69},
		{string(hundred), 0x7F89BA44},
	} {
		if got := Sum([]byte(e.in)); got != e.want {
			t.Errorf("%q: %08x, want %08x", e.in, got, e.want)
		}
		for cut := range len(e.in) {
			var h Digest
			h.Write([]byte(e.in[:cut]))
			h.Write([]byte(e.in[cut : cut+(len(e.in)-cut)/2]))
			h.Write([]byte(e.in[cut+(len(e.in)-cut)/2:]))
			if got := h.Sum32(); got != e.want {
				t.Errorf("%q cut at %d: %08x, want %08x", e.in, cut, got, e.want)
			}
		}
	}
}
