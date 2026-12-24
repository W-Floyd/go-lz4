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

// chain compresses blocks of a size with one stream, in the form of an oracle's answer.
func chain(dst, src []byte, size int, compress func(dst, src []byte) []byte) []byte {
	for ; len(src) > 0; src = src[min(size, len(src)):] {
		at := len(dst)
		dst = compress(append(dst, 0, 0, 0, 0), src[:min(size, len(src))])
		binary.LittleEndian.PutUint32(dst[at:], uint32(len(dst)-at-4))
	}
	return dst
}

var releasesStream = []Release{R118, R125, R129, V1_7_3, V1_8_2, V1_9_0, V1_9_2, V1_10_0, V1_11_0}

func compressorsStream() (dicts, chains []lz4test.Compressor) {
	for _, m := range machines {
		for _, r := range releasesStream {
			if m.machine == BigEndian64 && r < R125 {
				continue
			}
			v := Version{Release: r, Machine: m.machine}
			name := r.tag() + "-" + m.name + "-"
			for _, a := range []int{1, 5} {
				if a > 1 && r < R129 {
					continue
				}
				for _, mode := range []string{"dict-prefix", "dict-ext", "dict-slow", "dict-attach"} {
					if mode == "dict-slow" && r < V1_10_0 || mode == "dict-attach" && r < V1_8_2 {
						continue
					}
					dicts = append(dicts, lz4test.Compressor{
						Name: name + mode + "-" + strconv.Itoa(a),
						CompressDict: func(dst, src, dict []byte) []byte {
							s := v.NewStream()
							if mode == "dict-slow" {
								s.LoadDictSlow(dict)
							} else {
								s.LoadDict(dict)
							}
							return s.Compress(dst, src, a, mode != "dict-prefix")
						},
						Program: m.program,
						Args:    []string{r.tag(), mode, strconv.Itoa(a)},
					})
				}
				for _, mode := range []string{"chain-prefix", "chain-ext", "chain-prefix-1", "chain-ext-1"} {
					mode, limited := strings.CutSuffix(mode, "-1")
					suffix := ""
					if limited {
						suffix = ":1"
					}
					for _, size := range []int{5, 100, 5000, 65536} {
						chains = append(chains, lz4test.Compressor{
							Name: name + mode + "-" + strconv.Itoa(size) + suffix + "-" + strconv.Itoa(a),
							Compress: func(dst, src []byte) []byte {
								s := v.NewStream()
								return chain(dst, src, size, func(dst, src []byte) []byte {
									limit := noLimit
									if limited {
										limit = len(src) - 1
									}
									dst, _ = s.CompressLimit(dst, src, a, mode == "chain-ext", limit)
									return dst
								})
							},
							Block:   size,
							Program: m.program,
							Args:    []string{r.tag(), mode + ":" + strconv.Itoa(size) + suffix, strconv.Itoa(a)},
						})
					}
				}
			}
		}
	}
	return dicts, chains
}

func TestCompareDict(t *testing.T) {
	dicts, _ := compressorsStream()
	lz4test.Compare(t, dicts, lz4test.DictGroups)
}

func TestCompareChain(t *testing.T) {
	_, chains := compressorsStream()
	lz4test.Compare(t, chains, lz4test.ChainGroups)
}

func TestGoldenStream(t *testing.T) {
	dicts, chains := compressorsStream()
	lz4test.Golden(t, dicts, lz4test.GoldenDicts(), "testdata/dict.txt", *update)
	lz4test.Golden(t, chains, lz4test.GoldenChains(), "testdata/chain.txt", *update)
}

// What a stream makes can be read back.
func TestStream(t *testing.T) {
	dicts, chains := compressorsStream()
	readBack(t, dicts, chains)
}

func readBack(t *testing.T, dicts, chains []lz4test.Compressor) {
	inputs, chained := lz4test.GoldenDicts(), lz4test.GoldenChains()
	newest := func(c lz4test.Compressor) bool { return !strings.HasPrefix(c.Name, V1_11_0.tag()) }
	dicts, chains = slices.DeleteFunc(dicts, newest), slices.DeleteFunc(chains, newest)
	for _, c := range dicts {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, in := range inputs {
				out, err := DecompressDict(nil, c.CompressDict(nil, in.Data, in.Dict), in.Dict, len(in.Data))
				if err != nil || !bytes.Equal(out, in.Data) {
					t.Errorf("%s: %v", in.Name, err)
				}
			}
		})
	}
	for _, c := range chains {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, in := range chained {
				var out []byte
				for packed := c.Compress(nil, in.Data); len(packed) > 0; {
					n := 4 + int(binary.LittleEndian.Uint32(packed))
					if n == 4 { // it did not fit
						out = append(out, in.Data[len(out):min(len(out)+c.Block, len(in.Data))]...)
						packed = packed[n:]
						continue
					}
					var err error
					if out, err = DecompressDict(out, packed[4:n], out, len(in.Data)-len(out)); err != nil {
						t.Fatalf("%s: %v", in.Name, err)
					}
					packed = packed[n:]
				}
				if !bytes.Equal(out, in.Data) {
					t.Errorf("%s differs", in.Name)
				}
			}
		})
	}
}
