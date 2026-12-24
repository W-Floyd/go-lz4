// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

var update = flag.Bool("update", false, "rewrite the golden files with what the programs in LZ4_ORACLES say")

func tag(r lz4.Release) string {
	if r < 1000 {
		return fmt.Sprintf("r%d", r)
	}
	return fmt.Sprintf("v%d.%d.%d", r/10000, r/100%100, r%100)
}

// releases are the first of each behaviour of the frame functions, some that differ in the
// compressors, and the last.
var releases = []lz4.Release{
	lz4.R123, lz4.R124, lz4.R128, lz4.R129, lz4.V1_7_5, lz4.V1_8_0, lz4.V1_8_1, lz4.V1_8_2, lz4.V1_8_3,
	lz4.V1_9_0, lz4.V1_9_3, lz4.V1_9_4, lz4.V1_10_0, lz4.V1_11_0, lz4.V1_11_1,
}

// parse makes Options of the arguments of the oracle.
func parse(flags []string) (o Options, chunks []string) {
	for _, f := range flags {
		name, value, _ := strings.Cut(f, "=")
		n, _ := strconv.Atoi(value)
		switch name {
		case "bs":
			o.BlockSize = BlockSize(n)
		case "ind":
			o.Independent = true
		case "csum":
			o.ContentChecksum = true
		case "bsum":
			o.BlockChecksum = true
		case "size":
			o.ContentSize = 1
		case "dictid":
			o.DictID = uint32(n)
		case "favor":
			o.FavorDecompressionSpeed = true
		case "af":
			o.AutoFlush = true
		case "stable":
			o.StableSource = true
		case "nb":
			o.Workers = true
		case "begindict", "dict":
			o.RawDict = name == "begindict"
			dict, err := os.ReadFile(value)
			if err != nil {
				panic(err)
			}
			o.Dict = dict
		case "chunks":
			chunks = strings.Split(value, ",")
		default:
			panic(f)
		}
	}
	return o, chunks
}

func (o Options) run(dst, src []byte, chunks []string) []byte {
	if chunks == nil {
		return o.Compress(dst, src)
	}
	if o.ContentSize != 0 {
		o.ContentSize = uint64(len(src))
	}
	out := bytes.NewBuffer(dst)
	w := o.NewWriter(out)
	for i := 0; len(src) > 0; i++ {
		chunk := chunks[i%len(chunks)]
		if chunk == "f" {
			w.Flush()
			continue
		}
		chunk, raw := strings.CutSuffix(chunk, "u")
		n, _ := strconv.Atoi(chunk)
		n = min(n, len(src))
		if raw {
			w.WriteStored(src[:n])
		} else {
			w.Write(src[:n])
		}
		src = src[n:]
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func compressors(dict string) (all []lz4test.Compressor) {
	add := func(r lz4.Release, level int, flags string) {
		args := strings.Fields(flags)
		o, chunks := parse(args)
		o.Version = lz4.Version{Release: r, Machine: lz4.ARM64}
		o.Level = level
		name := tag(r) + "," + strconv.Itoa(level) + "," + strings.ReplaceAll(flags, " ", ",")
		all = append(all, lz4test.Compressor{
			Name:     strings.ReplaceAll(name, dict, "DICT"),
			Compress: func(dst, src []byte) []byte { return o.run(dst, src, chunks) },
			Program:  "frame",
			Args:     append([]string{tag(r), strconv.Itoa(level)}, args...),
		})
	}
	for _, r := range releases {
		for _, level := range []int{-5, 0, 2, 3, 9, 10, 12} {
			if r == lz4.R123 && level != 0 {
				continue
			}
			for _, flags := range []string{
				"",
				"bs=5 csum",
				"ind bs=7",
				"chunks=5000,70000,f,200000",
				"ind chunks=5000,70000,f,200000 csum",
				"af chunks=1000,66000,30000,140000",
				"af stable chunks=1000,66000,30000,140000",
				"stable chunks=5000,70000,200000,f,65536",
			} {
				if r == lz4.V1_7_5 && level > 10 && strings.Contains(flags, "chunks") {
					continue // that depends on leftover memory
				}
				add(r, level, flags)
			}
			if r >= lz4.R128 {
				add(r, level, "size")
				add(r, level, "size chunks=100000")
			}
			if r >= lz4.V1_8_0 {
				add(r, level, "bsum dictid=77 dict="+dict)
				add(r, level, "ind dict="+dict)
				add(r, level, "chunks=3000,f,150000 dict="+dict)
			}
			if r >= lz4.V1_8_2 && level >= 10 {
				for _, flags := range []string{"", "ind", "ind dict=" + dict, "dict=" + dict} {
					add(r, level, strings.TrimSpace("favor "+flags))
				}
			}
			if r >= lz4.V1_9_4 {
				add(r, level, "ind chunks=5000,3000u,70000u,2000,200000,100000u")
			}
			if r >= lz4.V1_10_0 {
				add(r, level, "chunks=3000,f,150000 begindict="+dict)
				add(r, level, "chunks=150000 begindict="+dict)
			}
			if r >= lz4.V1_11_0 {
				add(r, level, "ind chunks=3000,f,150000 begindict="+dict)
				add(r, level, "chunks=5000,3000u,70000u,2000,200000,100000u")
				add(r, level, "nb=2")
				add(r, level, "nb=2 bs=5 dict="+dict)
				add(r, level, "nb=2 chunks=5000,f,70000,2000u,100000 begindict="+dict)
				add(r, level, "nb=2 af chunks=5000,170000")
			}
		}
	}
	return all
}

// compressorsBuild are for libraries that were built with other settings.
func compressorsBuild() (all []lz4test.Compressor) {
	for _, r := range []lz4.Release{lz4.V1_9_0, lz4.V1_9_2, lz4.V1_10_0, lz4.V1_11_1} {
		for _, b := range []struct{ usage, distance int }{{12, 0}, {17, 0}, {0, 1000}, {0, 32768}, {12, 4096}} {
			for _, level := range []int{0, 2, 9, 11} {
				for _, flags := range []string{"ind", "bs=5 csum", "chunks=5000,70000,f,200000"} {
					args := strings.Fields(flags)
					o, chunks := parse(args)
					o.Level = level
					o.Version = lz4.Version{Release: r, MemoryUsage: b.usage, MaxDistance: b.distance}
					args = append([]string{strconv.Itoa(b.usage), strconv.Itoa(b.distance), "frame", tag(r), strconv.Itoa(level)}, args...)
					all = append(all, lz4test.Compressor{
						Name:     strings.Join(args, ","),
						Compress: func(dst, src []byte) []byte { return o.run(dst, src, chunks) },
						Program:  "build",
						Args:     args,
					})
				}
			}
		}
	}
	return all
}

func TestCompareBuild(t *testing.T) {
	lz4test.Compare(t, compressorsBuild(), func(seed, seeds int) []lz4test.Group {
		return []lz4test.Group{{Name: "all", All: lz4test.Generate([]int{100, 5000, 65537, 140000, 300000}, seed, seeds)}}
	})
}

// dictFile is one for the inputs of Generate.
func dictFile(t *testing.T) string {
	file := filepath.Join(t.TempDir(), "dict")
	rng := lz4test.NewRNG(3)
	if err := os.WriteFile(file, append(lz4test.Words(rng, 5000), lz4test.Mixed(rng, 3000)...), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestCompareFrame(t *testing.T) {
	lz4test.Compare(t, compressors(dictFile(t)), func(seed, seeds int) []lz4test.Group {
		return []lz4test.Group{
			{Name: "small", All: lz4test.Generate([]int{0, 1, 2, 5, 13, 14, 30, 100, 3001, 4097, 5000}, seed, 3*seeds)},
			{Name: "large", All: lz4test.Generate([]int{65535, 65536, 65537, 140000, 300000}, seed, seeds)},
			{Name: "huge", All: []lz4test.Input{
				{Name: "mixed-2500000", Data: lz4test.Mixed(lz4test.NewRNG(seed), 2500000)},
				{Name: "words-2500000", Data: lz4test.Words(lz4test.NewRNG(seed), 2500000)},
			}},
		}
	})
}

// programs has a row for each kind of file of each program.
func programs() (all []struct {
	p    Program
	args []string
}) {
	add := func(r lz4.Release, p Program, args string) {
		p.Version = lz4.Version{Release: r, Machine: lz4.ARM64}
		all = append(all, struct {
			p    Program
			args []string
		}{p, append([]string{tag(r)}, strings.Fields(args)...)})
	}
	for _, r := range []lz4.Release{
		lz4.R116, lz4.R117, lz4.R118, lz4.R123, lz4.R124, lz4.R125, lz4.R128, lz4.R129, lz4.V1_7_3, lz4.V1_7_5, lz4.V1_8_0,
		lz4.V1_8_1, lz4.V1_8_2, lz4.V1_8_3, lz4.V1_9_0, lz4.V1_9_4, lz4.V1_10_0, lz4.V1_11_0, lz4.V1_11_1,
	} {
		add(r, Program{}, "")
		add(r, Program{Level: 2, BlockSize: Block1M}, "-2 -B6")
		add(r, Program{Level: 3}, "-3")
		add(r, Program{Level: 9, BlockSize: Block64K}, "-9 -B4")
		add(r, Program{BlockSize: Block256K, Linked: true}, "-B5 -BD")
		add(r, Program{Linked: true}, "-BD")
		add(r, Program{Level: 5, BlockSize: Block64K, Linked: true, BlockChecksum: true}, "-5 -B4 -BD -BX")
		add(r, Program{Legacy: true}, "-l")
		add(r, Program{Legacy: true, Level: 2}, "-l -2")
		add(r, Program{Legacy: true, Level: 4}, "-l -4")
		if r >= lz4.R118 && r != lz4.V1_7_5 { // that depends on leftover memory
			add(r, Program{Level: 11, Linked: true, BlockSize: Block64K}, "-11 -BD -B4")
		}
		if r >= lz4.R128 {
			add(r, Program{ContentSize: true, NoContentChecksum: true}, "--content-size --no-frame-crc")
		}
		if r >= lz4.V1_8_1 {
			add(r, Program{Dict: []byte("DICT")}, "-D DICT")
			add(r, Program{Dict: []byte("DICT"), Level: 9, BlockSize: Block64K, Linked: true}, "-D DICT -9 -B4 -BD")
			add(r, Program{Dict: []byte("DICT"), Level: 1, Linked: true}, "-D DICT -1 -BD")
		}
		if r >= lz4.V1_8_2 {
			add(r, Program{FavorDecompressionSpeed: true, Level: 12, BlockSize: Block64K}, "--favor-decSpeed -12 -B4")
		}
		if r >= lz4.V1_8_3 {
			add(r, Program{Level: -4}, "--fast=4")
			add(r, Program{Level: -4, Legacy: true}, "--fast=4 -l")
		}
		if r >= lz4.V1_9_0 {
			add(r, Program{BlockBytes: 1000}, "-B1000")
			add(r, Program{BlockBytes: 100000, Linked: true, Level: 9}, "-B100000 -BD -9")
		}
		if r >= lz4.V1_11_0 {
			add(r, Program{SingleThread: true, Linked: true, BlockSize: Block1M}, "--single-thread -BD -B6")
		}
	}
	return all
}

// Some programs fail with some files, and those are left out.
func TestCompareProgram(t *testing.T) {
	oracles := os.Getenv("LZ4_ORACLES")
	if oracles == "" {
		t.Skip("LZ4_ORACLES is not set")
	}
	dict := dictFile(t)
	dictionary, _ := os.ReadFile(dict)
	dir := t.TempDir()
	rng := lz4test.NewRNG(5)
	sizes := []int{0, 1, 13, 5000, 65535, 65536, 70000, 300000, 1<<20 + 1, 4 << 20, 9000000}
	inputs := make([][]byte, len(sizes))
	files := make([]string, len(sizes))
	for i, n := range sizes {
		inputs[i] = append(lz4test.Words(rng, n/2), lz4test.Mixed(rng, n-n/2)...)
		files[i] = filepath.Join(dir, strconv.Itoa(n))
		if err := os.WriteFile(files[i], inputs[i], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range programs() {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			t.Parallel()
			args := append([]string{"-c"}, c.args[1:]...)
			for i, arg := range args {
				if arg == "DICT" {
					args[i] = dict
				}
			}
			if c.p.Dict != nil {
				c.p.Dict = dictionary
			}
			failed := 0
			for i, src := range inputs {
				want, err := exec.Command(filepath.Join(oracles, "cli", c.args[0]), append(args, files[i])...).Output()
				if err != nil {
					failed++
					continue
				}
				if got := c.p.Compress(nil, src); !bytes.Equal(got, want) {
					t.Errorf("%d bytes: differs, length %d of %d", len(src), len(got), len(want))
				}
			}
			t.Logf("the program failed %d times", failed)
		})
	}
}

// TestGoldenProgram has the XXH32 of what the programs make of a few inputs.
func TestGoldenProgram(t *testing.T) {
	const file = "testdata/program.txt"
	dict := dictFile(t)
	dictionary, _ := os.ReadFile(dict)
	rng := lz4test.NewRNG(5)
	var inputs [][]byte
	for _, n := range []int{0, 1, 13, 5000, 65535, 70000, 300000} {
		inputs = append(inputs, append(lz4test.Words(rng, n/2), lz4test.Mixed(rng, n-n/2)...))
	}
	if *update {
		var b strings.Builder
		in := filepath.Join(t.TempDir(), "in")
		for _, c := range programs() {
			fmt.Fprint(&b, strings.Join(c.args, "_"))
			args := []string{"-c"}
			for _, arg := range c.args[1:] {
				args = append(args, strings.ReplaceAll(arg, "DICT", dict))
			}
			for _, src := range inputs {
				if err := os.WriteFile(in, src, 0o644); err != nil {
					t.Fatal(err)
				}
				out, err := exec.Command(filepath.Join(os.Getenv("LZ4_ORACLES"), "cli", c.args[0]), append(args, in)...).Output()
				if err != nil {
					fmt.Fprint(&b, " fails")
				} else {
					fmt.Fprintf(&b, " %08x", xxh32.Sum(out))
				}
			}
			fmt.Fprintln(&b)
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
		want[f[0]] = f[1:]
	}
	for i, c := range programs() {
		if testing.Short() && i%8 > 0 {
			continue
		}
		name := strings.Join(c.args, "_")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if len(want[name]) != len(inputs) {
				t.Fatalf("%d sums", len(want[name]))
			}
			if c.p.Dict != nil {
				c.p.Dict = dictionary
			}
			for i, src := range inputs {
				out := c.p.Compress(nil, src)
				if sum := fmt.Sprintf("%08x", xxh32.Sum(out)); sum != want[name][i] && want[name][i] != "fails" {
					t.Errorf("%d bytes: %s, want %s", len(src), sum, want[name][i])
				}
				back, err := io.ReadAll(NewReaderDict(bytes.NewReader(out), c.p.Dict))
				if err != nil || !bytes.Equal(back, src) {
					t.Errorf("%d bytes: cannot be read, %v", len(src), err)
				}
			}
		})
	}
}

func TestGoldenFrame(t *testing.T) {
	var some []lz4test.Compressor
	for _, c := range compressors(dictFile(t)) {
		if level := c.Args[1]; level == "-5" || level == "2" || level == "9" || level == "12" && strings.Contains(c.Name, "favor") {
			some = append(some, c)
		}
	}
	inputs := lz4test.Generate([]int{0, 1, 14, 3001, 66000, 150000}, 0, 1)
	inputs = slices.DeleteFunc(inputs, func(in lz4test.Input) bool {
		return len(in.Data) > 5000 && !strings.HasPrefix(in.Name, "mixed") && !strings.HasPrefix(in.Name, "words")
	})
	lz4test.Golden(t, some, inputs, "testdata/frame.txt", *update)
	for i, c := range some {
		if testing.Short() && i%8 > 0 {
			continue
		}
		t.Run(c.Name+"/read", func(t *testing.T) {
			t.Parallel()
			o, _ := parse(c.Args[2:])
			for _, in := range inputs {
				back, err := io.ReadAll(NewReaderDict(bytes.NewReader(c.Compress(nil, in.Data)), o.Dict))
				if err != nil || !bytes.Equal(back, in.Data) {
					t.Errorf("%s: %v", in.Name, err)
				}
			}
		})
	}
}

// numbers is the text of SPEC.md's larger examples.
func numbers(n int) []byte {
	b := make([]byte, 0, n+4)
	for s := uint64(1); len(b) < n; {
		s = (s*1103515245 + 12345) % (1 << 31)
		b = strconv.AppendUint(b, (s>>16)%1000, 10)
		b = append(b, ' ')
	}
	return b[:n]
}

func TestExamples(t *testing.T) {
	library := func(r lz4.Release, o Options, chunk int) func([]byte) []byte {
		o.Version.Release = r
		return func(src []byte) []byte {
			var chunks []string
			if chunk > 0 {
				chunks = []string{strconv.Itoa(chunk)}
			}
			return o.run(nil, src, chunks)
		}
	}
	program := func(r lz4.Release, p Program) func([]byte) []byte {
		p.Version.Release = r
		return func(src []byte) []byte { return p.Compress(nil, src) }
	}
	level1 := Options{Level: 1}
	alone := Options{Level: 1, Independent: true}
	level9 := Options{Level: 9}
	fast5 := Options{Level: -5}
	flushed := Options{Level: 9, AutoFlush: true}
	linked := Program{Linked: true}
	small := Program{Linked: true, BlockSize: Block64K, Level: 9}
	for _, x := range []struct {
		name     string
		compress func([]byte) []byte
		n        int
		length   int
		sum      uint32
	}{
		{"r128, 1", library(lz4.R128, level1, 0), 300000, 216840, 0x305283E7},
		{"r129, 1", library(lz4.R129, level1, 0), 300000, 223201, 0xBA7DA80E},
		{"latest, 1", library(0, level1, 0), 300000, 220647, 0x7C29DEC3},
		{"r128, independent", library(lz4.R128, alone, 0), 300000, 218222, 0x6240075D},
		{"r131, independent", library(lz4.R131, alone, 0), 300000, 212049, 0x62B82CA6},
		{"v1.10.0, independent", library(lz4.V1_10_0, alone, 0), 300000, 218222, 0x6240075D},
		{"latest, independent", library(0, alone, 0), 300000, 218200, 0x3F63B404},
		{"r124, 9", library(lz4.R124, level9, 0), 300000, 173116, 0x6B4363D8},
		{"v1.8.0, 9", library(lz4.V1_8_0, level9, 0), 300000, 166608, 0x5E596183},
		{"latest, 9", library(0, level9, 0), 300000, 166607, 0xB3BE4861},
		{"r124, -5", library(lz4.R124, fast5, 0), 300000, 173116, 0x6B4363D8},
		{"r128, -5", library(lz4.R128, fast5, 0), 300000, 166608, 0x5E596183},
		{"v1.7.5, -5", library(lz4.V1_7_5, fast5, 0), 300000, 223201, 0xBA7DA80E},
		{"v1.8.2, -5", library(lz4.V1_8_2, fast5, 0), 300000, 266881, 0x57EEBDED},
		{"v1.8.3, -5", library(lz4.V1_8_3, fast5, 0), 300000, 275431, 0x11303984},
		{"latest, -5", library(0, fast5, 0), 300000, 274967, 0xF09F4CB2},
		{"r124, flushed", library(lz4.R124, flushed, 100000), 300000, 171654, 0xD69BCE7C},
		{"v1.8.0, flushed", library(lz4.V1_8_0, flushed, 100000), 300000, 166618, 0x44053811},
		{"v1.8.1, flushed", library(lz4.V1_8_1, flushed, 100000), 300000, 166614, 0x0C4950D3},
		{"latest, flushed", library(0, flushed, 100000), 300000, 166611, 0x32B58832},

		{"lz4 r117", program(lz4.R117, Program{}), 9000000, 6491012, 0xAE83057C},
		{"lz4 r128", program(lz4.R128, Program{}), 9000000, 6490767, 0xD40F8AFC},
		{"lz4 v1.10.0", program(lz4.V1_10_0, Program{}), 9000000, 6660880, 0xB7409E18},
		{"lz4", program(0, Program{}), 9000000, 6587280, 0x1237F375},
		{"lz4 r116 -BD", program(lz4.R116, linked), 9000000, 6491012, 0xAE83057C},
		{"lz4 r117 -BD", program(lz4.R117, linked), 9000000, 6489585, 0x473CB343},
		{"lz4 r128 -BD", program(lz4.R128, linked), 9000000, 6489684, 0x6A6EA25C},
		{"lz4 v1.9.4 -BD", program(lz4.V1_9_4, linked), 9000000, 6659368, 0xD46BF9E6},
		{"lz4 v1.10.0 -BD", program(lz4.V1_10_0, linked), 9000000, 6658711, 0x824E962A},
		{"lz4 -BD", program(0, linked), 9000000, 6586035, 0xE5CA1E4D},
		{"lz4 r127 -B4 -BD -9", program(lz4.R127, small), 9000000, 4982073, 0x4A587BD7},
		{"lz4 -B4 -BD -9", program(0, small), 9000000, 4890044, 0xA745A59A},
		{"lz4 r124 -l -9", program(lz4.R124, Program{Legacy: true, Level: 9}), 9000000, 5087158, 0x7571A101},
		{"lz4 -l -9", program(0, Program{Legacy: true, Level: 9}), 9000000, 4892279, 0xC6C76AD0},
		{"lz4 --content-size", program(0, Program{ContentSize: true}), 9000000, 6587288, 0x8529C52C},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			if testing.Short() && x.n > 1<<20 {
				t.Skip("slow")
			}
			out := x.compress(numbers(x.n))
			if sum := xxh32.Sum(out); len(out) != x.length || sum != x.sum {
				t.Errorf("length %d, sum %08X", len(out), sum)
			}
		})
	}
}

func TestWriter(t *testing.T) {
	src := numbers(5000)
	for _, x := range []struct {
		name string
		do   func(*Writer) error
		size uint64
		ok   bool
	}{
		{"nothing", func(w *Writer) error { return nil }, 0, true},
		{"right size", func(w *Writer) error { w.Write(src); return nil }, 5000, true},
		{"wrong size", func(w *Writer) error { w.Write(src); return nil }, 5001, false},
		{"closed twice", func(w *Writer) error { w.Write(src); return w.Close() }, 0, true},
		{"written after the end", func(w *Writer) error { w.Close(); w.Write(src); return nil }, 0, false},
	} {
		w := Options{ContentSize: x.size}.NewWriter(io.Discard)
		err := x.do(w)
		if err == nil {
			err = w.Close()
		}
		if (err == nil) != x.ok {
			t.Errorf("%s: %v", x.name, err)
		}
	}
}
