// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"slices"
	"strconv"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
)

var releasesStreamHC = []Release{R116, R124, R126, R128, V1_7_3, V1_7_5, V1_8_0, V1_8_1, V1_8_2, V1_8_3, V1_9_0, V1_9_2, V1_9_3, V1_9_4, V1_10_0, V1_11_0}

func compressorsStreamHC() (dicts, chains []lz4test.Compressor) {
	for _, r := range releasesStreamHC {
		v := Version{Release: r}
		for _, level := range []int{1, 3, 8, 9, 10, 11, 12} {
			name := r.tag() + "-"
			l := strconv.Itoa(level)
			for _, mode := range []string{"dict-prefix", "dict-ext"} {
				if r < R124 || r == V1_7_5 && level > 10 && mode == "dict-ext" {
					continue
				}
				dicts = append(dicts, lz4test.Compressor{
					Name: name + mode + "-" + l,
					CompressDict: func(dst, src, dict []byte) []byte {
						s := v.NewStreamHC(level)
						s.LoadDict(dict)
						return s.Compress(dst, src, mode == "dict-ext")
					},
					Program: "hc",
					Args:    []string{r.tag(), mode, l},
				})
			}
			for _, mode := range []string{"chain-prefix", "chain-ext"} {
				if mode == "chain-ext" && (r < R124 || r == V1_7_5 && level > 10) {
					continue
				}
				for _, size := range []int{5, 100, 5000, 65536} {
					chains = append(chains, lz4test.Compressor{
						Name: name + mode + "-" + strconv.Itoa(size) + "-" + l,
						Compress: func(dst, src []byte) []byte {
							s := v.NewStreamHC(level)
							return chain(dst, src, size, func(dst, src []byte) []byte {
								return s.Compress(dst, src, mode == "chain-ext")
							})
						},
						Block:   size,
						Program: "hc",
						Args:    []string{r.tag(), mode + ":" + strconv.Itoa(size), l},
					})
				}
			}
		}
	}
	return dicts, chains
}

func compressorsAttach() (dicts, chains []lz4test.Compressor) {
	for _, r := range releasesStreamHC {
		if r < V1_8_2 {
			continue
		}
		v := Version{Release: r}
		for _, level := range []int{1, 3, 9, 10, 11, 12} {
			l := strconv.Itoa(level)
			for _, dictLevel := range []int{1, 9} {
				dicts = append(dicts, lz4test.Compressor{
					Name: r.tag() + "-" + strconv.Itoa(dictLevel) + "-" + l,
					CompressDict: func(dst, src, dict []byte) []byte {
						d, s := v.NewStreamHC(dictLevel), v.NewStreamHC(level)
						d.LoadDict(dict)
						s.AttachDict(d)
						return s.Compress(dst, src, true)
					},
					Program: "hc",
					Args:    []string{r.tag(), "attach-mix:" + strconv.Itoa(dictLevel), l},
				})
			}
			for _, mode := range []string{"attach-chain", "attach-ext"} {
				if mode == "attach-ext" && r < V1_9_2 {
					continue // the output of the library is wrong
				}
				for _, size := range []int{100, 1000, 5000} {
					chains = append(chains, lz4test.Compressor{
						Name: r.tag() + "-" + mode + "-" + strconv.Itoa(size) + "-" + l,
						CompressDict: func(dst, src, dict []byte) []byte {
							d, s := v.NewStreamHC(level), v.NewStreamHC(level)
							d.LoadDict(dict)
							s.AttachDict(d)
							return chain(dst, src, size, func(dst, src []byte) []byte {
								return s.Compress(dst, src, mode == "attach-ext")
							})
						},
						Block:   size,
						Program: "hc",
						Args:    []string{r.tag(), mode + ":" + strconv.Itoa(size), l},
					})
				}
			}
		}
	}
	return dicts, chains
}

// compressorsLimitHC have too little room for some blocks.
func compressorsLimitHC() (all []lz4test.Compressor) {
	for _, r := range []Release{V1_7_3, V1_8_2, V1_10_0, V1_11_0} {
		for _, level := range []int{1, 2, 4, 11} {
			for _, size := range []int{20, 100, 5000} {
				all = append(all, lz4test.Compressor{
					Name: r.tag() + "-" + strconv.Itoa(size) + "-" + strconv.Itoa(level),
					Compress: func(dst, src []byte) []byte {
						s := Version{Release: r}.NewStreamHC(level)
						return chain(dst, src, size, func(dst, src []byte) []byte {
							dst, _ = s.CompressLimit(dst, src, false, len(src)*3/4+1)
							return dst
						})
					},
					Block:   size,
					Program: "hc",
					Args:    []string{r.tag(), "chain-lim:" + strconv.Itoa(size), strconv.Itoa(level)},
				})
			}
		}
	}
	return all
}

func TestCompareAttach(t *testing.T) {
	dicts, chains := compressorsAttach()
	lz4test.Compare(t, append(dicts, chains...), func(seed, seeds int) []lz4test.Group {
		all := lz4test.DictGroups(seed, seeds)
		for i := range all { // the oracle has a block for an empty input, unlike chain
			all[i].All = slices.DeleteFunc(all[i].All, func(in lz4test.Input) bool { return len(in.Data) == 0 })
		}
		return all
	})
}

func TestCompareLimitHC(t *testing.T) {
	lz4test.Compare(t, compressorsLimitHC(), lz4test.ChainGroups)
}

func TestCompareDictHC(t *testing.T) {
	dicts, _ := compressorsStreamHC()
	lz4test.Compare(t, dicts, lz4test.DictGroups)
}

func TestCompareChainHC(t *testing.T) {
	_, chains := compressorsStreamHC()
	lz4test.Compare(t, chains, lz4test.ChainGroups)
}

// storedStreamHC leaves out what is slow and shows little more.
func storedStreamHC() (dicts, chains []lz4test.Compressor) {
	allDicts, allChains := compressorsStreamHC()
	for _, c := range allDicts {
		switch c.Args[2] {
		case "1", "3", "9", "11":
			dicts = append(dicts, c)
		}
	}
	for _, c := range allChains {
		switch level := c.Args[2]; {
		case c.Block == 5, c.Block == 65536 && level != "9", level == "8", level == "12" && c.Block != 5000, level == "10":
		default:
			chains = append(chains, c)
		}
	}
	return dicts, chains
}

func TestGoldenStreamHC(t *testing.T) {
	dicts, chains := storedStreamHC()
	lz4test.Golden(t, dicts, lz4test.GoldenDicts(), "testdata/hc-dict.txt", *update)
	lz4test.Golden(t, chains, lz4test.GoldenChains(), "testdata/hc-chain.txt", *update)
	lz4test.Golden(t, compressorsLimitHC(), lz4test.GoldenChains(), "testdata/hc-limit.txt", *update)
	dicts, chains = compressorsAttach()
	slow := func(c lz4test.Compressor) bool { return c.Args[2] == "10" || c.Args[2] == "12" || c.Block == 1000 }
	dicts, chains = slices.DeleteFunc(dicts, slow), slices.DeleteFunc(chains, slow)
	lz4test.Golden(t, dicts, lz4test.GoldenDicts(), "testdata/hc-attach.txt", *update)
	lz4test.Golden(t, chains, lz4test.GoldenDicts(), "testdata/hc-attach-chain.txt", *update)
}

func TestStreamHC(t *testing.T) {
	dicts, chains := storedStreamHC()
	readBack(t, dicts, chains)
}
