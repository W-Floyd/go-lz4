// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Compressor is one that reproduces another, which Program, in the directory named
// by the environment variable LZ4_ORACLES, runs when given Args.
type Compressor struct {
	Name     string
	Compress func(dst, src []byte) []byte
	Program  string
	Args     []string

	// CompressDict is instead of Compress, for inputs with a dictionary. The
	// oracle then gets [u32le n][n bytes] of that before each input.
	CompressDict func(dst, src, dict []byte) []byte

	// Block is for one that compresses an input in blocks of this size. The oracle
	// answers with a record for each, and Compress gives the same: [u32le n][n bytes].
	Block int

	// Used says that the output begins with how much of the input was used, as 4 bytes.
	Used bool
}

func (c Compressor) run(in Input) []byte {
	if c.CompressDict != nil {
		return c.CompressDict(nil, in.Data, in.Dict)
	}
	return c.Compress(nil, in.Data)
}

func (c Compressor) ask(t testing.TB, all []Input) [][]byte {
	return oracle(t, all, c.CompressDict != nil, c.Used, c.Block, filepath.Join(os.Getenv("LZ4_ORACLES"), c.Program), c.Args...)
}

// sums has the start of the SHA-256 of all outputs for each kind of input.
func sums(all []Input, outs func(i int) []byte) (names, sums []string) {
	for i := 0; i < len(all); {
		h := sha256.New()
		kind := all[i].kind()
		for ; i < len(all) && all[i].kind() == kind; i++ {
			out := outs(i)
			fmt.Fprintln(h, len(out))
			h.Write(out)
		}
		names = append(names, kind)
		sums = append(sums, fmt.Sprintf("%x", h.Sum(nil)[:5]))
	}
	return names, sums
}

func (in Input) kind() string {
	kind, _, _ := strings.Cut(in.Name, "-")
	return kind
}

// Golden checks the compressors against a file with a line for each: its name, and
// sums of what the original writes. In short mode it checks only some of them. The inputs
// must be sorted by kind. A line "=name"
// has the sums of the line of that name. With update it first makes the file.
func Golden(t *testing.T, compressors []Compressor, all []Input, file string, update bool) {
	if update {
		var b strings.Builder
		names := map[string]string{}
		lines := make([]string, len(compressors))
		var wg sync.WaitGroup
		slots := make(chan bool, 8)
		for i, c := range compressors {
			slots <- true
			wg.Go(func() {
				defer func() { <-slots }()
				outs := c.ask(t, all)
				_, all := sums(all, func(i int) []byte { return outs[i] })
				lines[i] = strings.Join(all, " ")
			})
		}
		wg.Wait()
		for i, c := range compressors {
			line := lines[i]
			if same, ok := names[line]; ok {
				line = "=" + same
			} else {
				names[line] = c.Name
			}
			fmt.Fprintln(&b, c.Name, line)
		}
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{}
	for line := range strings.Lines(string(golden)) {
		f := strings.Fields(line)
		if strings.HasPrefix(f[1], "=") {
			want[f[0]] = want[f[1][1:]]
			continue
		}
		want[f[0]] = f[1:]
	}
	if len(want) != len(compressors) {
		t.Errorf("%d golden lines for %d compressors", len(want), len(compressors))
	}
	for i, c := range compressors {
		if testing.Short() && i%8 > 0 {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			names, got := sums(all, func(i int) []byte { return c.run(all[i]) })
			want := want[c.Name]
			if len(want) != len(got) {
				t.Fatalf("%d sums for %d kinds", len(want), len(got))
			}
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("%s differs", names[i])
				}
			}
		})
	}
}

// Group is a set of inputs that go to one run of an oracle.
type Group struct {
	Name string
	All  []Input
}

// Compare compares each compressor with the original on groups of inputs. It skips
// if LZ4_ORACLES is not set.
func Compare(t *testing.T, compressors []Compressor, groups func(seed, seeds int) []Group) {
	if os.Getenv("LZ4_ORACLES") == "" {
		t.Skip("LZ4_ORACLES is not set")
	}
	all := groups(number("LZ4_SEED", 1000), number("LZ4_SEEDS", 1))
	for _, c := range compressors {
		for _, g := range all {
			t.Run(c.Name+"/"+g.Name, func(t *testing.T) {
				t.Parallel()
				wrong := 0
				for i, want := range c.ask(t, g.All) {
					if got := c.run(g.All[i]); !bytes.Equal(got, want) {
						if wrong++; wrong <= 3 {
							at := 0
							for at < min(len(got), len(want)) && got[at] == want[at] {
								at++
							}
							t.Errorf("%s: differs at %d of %d, length %d", g.All[i].Name, at, len(want), len(got))
						}
					}
				}
				t.Logf("%d cases, %d wrong", len(g.All), wrong)
			})
		}
	}
}

func number(name string, otherwise int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return otherwise
}

// UpTo is 0 to n-1.
func UpTo(n int) []int {
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	return all
}

// Edge has sizes around the ones where the compressors change their table.
var Edge = []int{4095, 4096, 65534, 65535, 65536, 65537, 65545, 65546, 65547, 65548, 65549}

// GoldenInputs are few, as each is compressed by every release.
func GoldenInputs() []Input {
	return Generate([]int{0, 1, 5, 6, 11, 12, 13, 14, 15, 16, 18, 20, 40, 300, 4096, 4097, 4098, 30000, 65546, 65547, 80000}, 0, 1)
}

// Dicts gives each input a dictionary: its own first part.
func Dicts(all []Input) (split []Input) {
	for i, in := range all {
		sizes := []int{0, 3, 7, 8, 9, 100, 4096, 65535, 65536, 70000}
		n := min(sizes[i%len(sizes)], len(in.Data)*2/3)
		split = append(split, Input{Name: fmt.Sprintf("%s-dict-%d", in.Name, n), Dict: in.Data[:n], Data: in.Data[n:]})
	}
	return split
}

// GoldenDicts and DictGroups are GoldenInputs and Groups with dictionaries.
func GoldenDicts() []Input {
	return Dicts(Generate([]int{13, 20, 33, 60, 101, 300, 301, 4096, 9000, 9001, 110001}, 0, 1))
}

func DictGroups(seed, seeds int) []Group {
	return []Group{
		{"tiny", Dicts(Generate(append(UpTo(60), UpTo(60)...), seed, 10*seeds))},
		{"small", Dicts(Generate(UpTo(600), seed, seeds))},
		{"pages", Dicts(Generate([]int{4096, 4999, 9001, 12289}, seed, 10*seeds))},
		{"large", Dicts(Generate([]int{65546, 70001, 140002, 200003}, seed, 3*seeds))},
	}
}

func GoldenChains() []Input {
	return Generate([]int{1, 13, 100, 1001, 20000, 70001}, 0, 1)
}

func ChainGroups(seed, seeds int) []Group {
	return []Group{
		{"small", Generate(UpTo(300)[1:], seed, seeds)},
		{"pages", Generate([]int{4096, 9001, 12289}, seed, 10*seeds)},
		{"large", Generate([]int{70001, 140002, 200003}, seed, 3*seeds)},
		{"huge", Generate([]int{1500000}, seed, 1)},
	}
}

func Groups(seed, seeds int) []Group {
	return []Group{
		{"tiny", Tiny(map[int]int{2: 15, 3: 8})},
		{"small", Generate(UpTo(300), seed, seeds)},
		{"pages", Generate([]int{4096}, seed, 20*seeds)},
		{"edges", Generate(Edge, seed, seeds)},
		{"large", Generate([]int{17000, 100000, 200000}, seed, seeds)},
		{"huge", []Input{
			{Name: "mixed-1500000", Data: Mixed(NewRNG(seed), 1500000)},
			{Name: "words-1500000", Data: Words(NewRNG(seed), 1500000)},
		}},
	}
}
