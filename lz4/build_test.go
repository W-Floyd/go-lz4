// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

// compressorsBuild are libraries that were built with other settings.
func compressorsBuild() (blocks, dicts, chains []lz4test.Compressor) {
	add := func(v Version, program string) {
		start := func(kind, mode string, level int) (string, []string) {
			args := []string{strconv.Itoa(v.MemoryUsage), strconv.Itoa(v.MaxDistance), kind, v.Release.tag(), mode, strconv.Itoa(level)}
			name, _, _ := strings.Cut(strings.TrimPrefix(program, "build-"), "build")
			return strings.TrimPrefix(name+"-", "-") + strings.Join(args, "-"), args
		}
		for _, level := range []int{1, 5} {
			mode := "fast"
			if v.Release < R129 {
				if level > 1 {
					continue
				}
				mode = "default"
			}
			name, args := start("fast", mode, level)
			blocks = append(blocks, lz4test.Compressor{Name: name, Program: program, Args: args,
				Compress: func(dst, src []byte) []byte { return v.CompressFast(dst, src, level) }})
		}
		if v.Release >= R129 {
			name, args := start("fast", "destsize:1000", 1)
			blocks = append(blocks, lz4test.Compressor{Name: name, Program: program, Args: args, Used: true,
				Compress: func(dst, src []byte) []byte {
					out, used := v.CompressDestSize(nil, src, 1000)
					return append(binary.LittleEndian.AppendUint32(dst, uint32(used)), out...)
				}})
		}
		for _, mode := range []string{"dict-prefix", "dict-ext", "dict-slow"} {
			if v.Release < R118 || v.Release < V1_10_0 && mode == "dict-slow" {
				continue
			}
			name, args := start("fast", mode, 1)
			dicts = append(dicts, lz4test.Compressor{Name: name, Program: program, Args: args,
				CompressDict: func(dst, src, dict []byte) []byte {
					s := v.NewStream()
					if mode == "dict-slow" {
						s.LoadDictSlow(dict)
					} else {
						s.LoadDict(dict)
					}
					return s.Compress(dst, src, 1, mode != "dict-prefix")
				}})
		}
		for _, mode := range []string{"chain-prefix", "chain-ext"} {
			if v.Release < R118 {
				continue
			}
			name, args := start("fast", mode+":5000", 1)
			chains = append(chains, lz4test.Compressor{Name: name, Program: program, Args: args, Block: 5000,
				Compress: func(dst, src []byte) []byte {
					s := v.NewStream()
					return chain(dst, src, 5000, func(dst, src []byte) []byte { return s.Compress(dst, src, 1, mode == "chain-ext") })
				}})
		}
		if v.MaxDistance == 0 {
			return // the rest is LZ4 HC, which has no other settings
		}
		for _, level := range []int{1, 3, 9, 10, 12} {
			if program != "build" && level > 9 {
				continue
			}
			name, args := start("hc", "default", level)
			blocks = append(blocks, lz4test.Compressor{Name: name, Program: program, Args: args,
				Compress: func(dst, src []byte) []byte { return v.CompressHC(dst, src, level) }})
			// Up to 100, v1.9.0 and v1.9.1 read behind a history that is apart.
			undefined := v.Release < V1_9_2 && v.MaxDistance <= 100
			for _, mode := range []string{"dict-prefix", "dict-ext", "dict-attach"} {
				if undefined && mode != "dict-prefix" {
					continue
				}
				name, args := start("hc", mode, level)
				dicts = append(dicts, lz4test.Compressor{Name: name, Program: program, Args: args,
					CompressDict: func(dst, src, dict []byte) []byte {
						s := v.NewStreamHC(level)
						if mode == "dict-attach" {
							d := v.NewStreamHC(level)
							d.LoadDict(dict)
							s.AttachDict(d)
						} else {
							s.LoadDict(dict)
						}
						return s.Compress(dst, src, mode != "dict-prefix")
					}})
			}
			for _, mode := range []string{"chain-prefix", "chain-ext"} {
				if undefined && mode == "chain-ext" {
					continue
				}
				name, args := start("hc", mode+":5000", level)
				chains = append(chains, lz4test.Compressor{Name: name, Program: program, Args: args, Block: 5000,
					Compress: func(dst, src []byte) []byte {
						s := v.NewStreamHC(level)
						return chain(dst, src, 5000, func(dst, src []byte) []byte { return s.Compress(dst, src, mode == "chain-ext") })
					}})
			}
		}
	}
	for _, r := range []Release{R116, R118, R129, V1_7_3, V1_8_2, V1_9_0, V1_9_2, V1_9_4, V1_11_1} {
		for _, usage := range []int{10, 12, 17, 20} {
			add(Version{Release: r, MemoryUsage: usage}, "build")
		}
	}
	for _, r := range []Release{V1_9_0, V1_9_1, V1_9_2, V1_9_3, V1_10_0, V1_11_1} {
		for _, distance := range []int{1, 7, 100, 1000, 32768, 65534} {
			add(Version{Release: r, MaxDistance: distance}, "build")
		}
		add(Version{Release: r, MemoryUsage: 12, MaxDistance: 4096}, "build")
	}
	for _, r := range []Release{R129, V1_8_2, V1_9_0, V1_9_2, V1_11_1} {
		for machine, program := range map[Machine]string{LittleEndian32: "build-386", BigEndian64: "build-s390x"} {
			add(Version{Release: r, Machine: machine, MemoryUsage: 12}, program)
			if r != R129 && r != V1_8_2 {
				add(Version{Release: r, Machine: machine, MemoryUsage: 12, MaxDistance: 4096}, program)
			}
		}
	}
	for _, all := range [][]lz4test.Compressor{blocks, dicts, chains} {
		slices.SortFunc(all, func(a, b lz4test.Compressor) int { return strings.Compare(a.Name, b.Name) })
	}
	return blocks, dicts, chains
}

func TestCompareBuild(t *testing.T) {
	blocks, dicts, chains := compressorsBuild()
	t.Run("block", func(t *testing.T) { lz4test.Compare(t, blocks, lz4test.Groups) })
	t.Run("dict", func(t *testing.T) { lz4test.Compare(t, dicts, lz4test.DictGroups) })
	t.Run("chain", func(t *testing.T) { lz4test.Compare(t, chains, lz4test.ChainGroups) })
}

func TestGoldenBuild(t *testing.T) {
	blocks, dicts, chains := compressorsBuild()
	slow := func(c lz4test.Compressor) bool {
		return c.Args[2] == "hc" && c.Args[5] != "1" && c.Args[5] != "9" && c.Args[5] != "10" ||
			c.Args[1] == "0" && c.Args[0] != "10" && c.Args[0] != "17"
	}
	lz4test.Golden(t, slices.DeleteFunc(blocks, slow), lz4test.GoldenInputs(), "testdata/build.txt", *update)
	lz4test.Golden(t, slices.DeleteFunc(dicts, slow), lz4test.GoldenDicts(), "testdata/build-dict.txt", *update)
	lz4test.Golden(t, slices.DeleteFunc(chains, slow), lz4test.GoldenChains(), "testdata/build-chain.txt", *update)
}

// Decoders need not know how the library was built.
func TestBuildDecompress(t *testing.T) {
	inputs := lz4test.GoldenInputs()
	for _, r := range []Release{V1_9_0, Latest} {
		for _, v := range []Version{{MemoryUsage: 10, MaxDistance: 1000}, {MemoryUsage: 17, MaxDistance: 7}} {
			v.Release = r
			for _, in := range inputs {
				for level, out := range [][]byte{v.Compress(nil, in.Data), v.CompressHC(nil, in.Data, 1), v.CompressHC(nil, in.Data, 9)} {
					if back, err := Decompress(nil, out, len(in.Data)); err != nil || !bytes.Equal(back, in.Data) {
						t.Errorf("%+v, %d, %s: %v", v, level, in.Name, err)
					}
				}
			}
		}
	}
}

// The examples of SPEC-BUILD.md, and what is out of range.
func TestBuild(t *testing.T) {
	letters := bytes.Repeat([]byte("abcdefgh"), 4)
	squares := make([]byte, 24, 40)
	for i := range squares {
		squares[i] = byte(i + 34*i*i)
	}
	squares = append(append(squares, 0x8a, 0x35, 0x24, 0x57), make([]byte, 12)...)
	literals := func(b []byte) string { return "\xf0" + string(rune(len(b)-15)) + string(b) }
	const near = "\x8fabcdefgh\x08\x00\x00\x50defgh"
	const found = "\xf0\x09\x00\x23\x8a\x35\x24\x57\xce\x89\x88\xcb\x52\x1d\x2c\x7f\x16\xf1\x10\x73\x1a\x05\x34\xa7\x5e\x59" +
		"\x16\x00\xc0\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	for _, x := range []struct {
		name  string
		v     Version
		level int // 0 is fast
		src   []byte
		want  string
	}{
		{"default", Version{}, 0, letters, near},
		{"v1.9.0, 7", Version{Release: V1_9_0, MaxDistance: 7}, 0, letters, near},
		{"v1.9.0, 7, HC", Version{Release: V1_9_0, MaxDistance: 7}, 3, letters, near},
		{"v1.9.0, 7, HC 12", Version{Release: V1_9_0, MaxDistance: 7}, 12, letters, "\x9eabcdefgha\x08\x00\x50defgh"},
		{"v1.9.2, 7", Version{Release: V1_9_2, MaxDistance: 7}, 0, letters, literals(letters)},
		{"7, HC", Version{MaxDistance: 7}, 3, letters, literals(letters)},
		{"none", Version{MaxDistance: -1}, 0, letters, literals(letters)},
		{"none, HC 1", Version{MaxDistance: -1}, 1, letters, literals(letters)},
		{"none, HC 12", Version{MaxDistance: -1}, 12, letters, literals(letters)},
		{"before v1.9.0", Version{Release: V1_8_3, MaxDistance: 7}, 0, letters, near},
		{"usage 14", Version{MemoryUsage: 14}, 0, squares, found},
		{"usage 12", Version{MemoryUsage: 12}, 0, squares, found},
		{"usage 10", Version{MemoryUsage: 10}, 0, squares, literals(squares)},
	} {
		compress := func() []byte {
			if x.level > 0 {
				return x.v.CompressHC(nil, x.src, x.level)
			}
			return x.v.Compress(nil, x.src)
		}
		if got := compress(); string(got) != x.want {
			t.Errorf("%s: %x, want %x", x.name, got, x.want)
		}
	}
	for _, v := range []Version{{MemoryUsage: 2}, {MemoryUsage: 32}, {MemoryUsage: -1}, {MaxDistance: 65536}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%+v: no panic", v)
				}
			}()
			v.Compress(nil, letters)
		}()
	}
}
