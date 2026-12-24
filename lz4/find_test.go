// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
	"github.com/W-Floyd/go-lz4/internal/parallel"
)

// sums has that of the output of f for each encoder of all, and of some accelerations.
func sums(f func(e Encoder, h func([]byte))) (list []Encoder, out [][32]byte) {
	all(func(e Encoder) {
		list = append(list, e)
		if e.Level == 0 && e.Version.Release >= R129 {
			e.Acceleration = 3
			list = append(list, e)
		}
	})
	out = make([][32]byte, len(list))
	parallel.Each(context.Background(), 0, len(list), func(i int) bool {
		h := sha256.New()
		f(list[i], func(b []byte) { fmt.Fprintf(h, "%d ", len(b)); h.Write(b) })
		h.Sum(out[i][:0])
		return true
	})
	return list, out
}

// large leaves out the inputs that take longest at the highest levels.
func large(size, seed, seeds int) []lz4test.Input {
	return slices.DeleteFunc(lz4test.Generate([]int{size}, seed, seeds), func(in lz4test.Input) bool {
		return strings.HasPrefix(in.Name, "symbols2-") || strings.HasPrefix(in.Name, "symbols3-")
	})
}

// twin says that e is as one for another machine, as LZ4 HC knows only big-endian machines
// and others. It need not be compared with large inputs.
func twin(e Encoder) bool {
	return e.Level > 0 && (e.Version.Machine == LittleEndian32 || e.Version.Machine == ARM64)
}

// Encoders of one class have the same output, and those of different ones do not. The
// latter is hard to show for big-endian machines, whose LZ4 HC only has other collisions of
// hashes, and for the higher levels: at 9, r116 differs from r128 in one of thousands of
// short patterns, and v1.8.2 from v1.8.3 only in blocks that cannot be read.
func TestClasses(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	small := append(lz4test.Generate([]int{12, 13}, 8, 20), lz4test.Generate([]int{5000}, 7, 4)...)
	large := large(70000, 7, 1)
	list, out := sums(func(e Encoder, h func([]byte)) {
		for _, in := range small {
			h(e.Compress(nil, in.Data))
		}
		if !twin(e) {
			for _, in := range large {
				h(e.Compress(nil, in.Data))
			}
		}
	})
	type key struct {
		class
		twin bool
	}
	sum, first := map[key][32]byte{}, map[[32]byte]Encoder{}
	for i, e := range list {
		k := key{e.class(false), twin(e)}
		if s, ok := sum[k]; ok && s != out[i] {
			t.Errorf("%+v is not as others of its class, %+v", e, k)
		}
		sum[k] = out[i]
		if k.twin || e.Version.Machine == BigEndian64 || e.Level > 8 {
			continue
		}
		if x, ok := first[out[i]]; !ok {
			first[out[i]] = e
		} else if x.class(false) != k.class {
			t.Errorf("%+v is as %+v, of another class", e, x)
		}
	}
}

// Streams of one class have the same output, too, whether history is adjacent or apart.
func TestStreamClasses(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	inputs := lz4test.Generate([]int{9000}, 3, 1)
	small := len(inputs)
	inputs = append(inputs, slices.DeleteFunc(large(70001, 4, 1), func(in lz4test.Input) bool {
		kind, _, _ := strings.Cut(in.Name, "-")
		return !slices.Contains([]string{"copies", "words", "edited", "mixed"}, kind)
	})...)
	list, out := sums(func(e Encoder, h func([]byte)) {
		tree := e.Version.Release == V1_7_5 && e.Level > 10
		for i, in := range inputs {
			if i >= small/4 && twin(e) {
				break
			}
			for _, apart := range []bool{false, true} {
				if tree && apart {
					continue // that depends on what is in memory
				}
				for _, block := range []int{1500, 33000} {
					for _, limited := range []bool{false, true} {
						if limited && block > 1500 {
							continue
						}
						s, hc := e.Version.NewStream(), (*StreamHC)(nil)
						if e.Level > 0 {
							hc = e.Version.NewStreamHC(e.Level)
						}
						for b := range slices.Chunk(in.Data, block) {
							limit := noLimit
							if limited {
								limit = len(b) - 1
							}
							var packed []byte
							var ok bool
							if hc != nil {
								packed, ok = hc.CompressLimit(nil, b, apart, limit)
							} else {
								packed, ok = s.CompressLimit(nil, b, e.Acceleration, apart, limit)
							}
							if h(packed); !ok {
								h(nil)
							}
						}
					}
				}
			}
		}
	})
	type key struct {
		class
		twin bool
	}
	sum := map[key][32]byte{}
	for i, e := range list {
		k := key{e.class(true), twin(e)}
		if s, ok := sum[k]; ok && s != out[i] {
			t.Errorf("%+v is not as others of its class, %+v", e, k)
		}
		sum[k] = out[i]
	}
}

// Every encoder is found by a block it made, by itself or as one with the same output.
func TestFind(t *testing.T) {
	ctx := context.Background()
	src := lz4test.Mixed(lz4test.NewRNG(5), 66000)
	second := lz4test.Words(lz4test.NewRNG(6), 30000)
	encoders := Encoders(4)
	if testing.Short() {
		encoders = encoders[:40]
	}
	parallel.Each(ctx, 0, len(encoders), func(i int) bool {
		e := encoders[i]
		blocks := []Pair{{e.Compress(nil, src), src}, {e.Compress(nil, second), second}}
		found, err := Search{Workers: 1, MaxAcceleration: 4}.Find(ctx, blocks...)
		if err != nil || !slices.Contains(found, e) {
			t.Errorf("%+v: found %+v, %v", e, found, err)
		}
		for _, x := range found {
			for _, b := range blocks {
				if !bytes.Equal(x.Compress(nil, b.Plain), b.Packed) {
					t.Errorf("%+v: %+v is wrong", e, x)
				}
			}
		}
		return true
	})

	const level = 9
	packed := Version{Release: R116}.CompressHC(nil, src, level)
	odd := bytes.Clone(packed)
	odd[len(odd)-1] ^= 1
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, x := range []struct {
		name   string
		ctx    context.Context
		blocks []Pair
		want   error
	}{
		{"right", ctx, []Pair{{packed, src}}, nil},
		{"last byte", ctx, []Pair{{odd, src}}, ErrNotFound},
		{"short", ctx, []Pair{{packed[:len(packed)-1], src}}, ErrNotFound},
		{"long", ctx, []Pair{{append(bytes.Clone(packed), 0), src}}, ErrNotFound},
		{"other input", ctx, []Pair{{packed, second}}, ErrNotFound},
		{"empty", ctx, []Pair{{nil, src}}, ErrNotFound},
		{"one of two", ctx, []Pair{{packed, src}, {packed, second}}, ErrNotFound},
		{"canceled", canceled, []Pair{{packed, src}}, context.Canceled},
	} {
		if _, err := (Search{Workers: 2}).Find(x.ctx, x.blocks...); !errors.Is(err, x.want) {
			t.Errorf("%s: %v, want %v", x.name, err, x.want)
		}
	}
}

// The order is a promise, as is that no release is Latest.
func TestEncoders(t *testing.T) {
	for _, list := range [][]Encoder{Encoders(1), StreamEncoders(1)} {
		if want := (Encoder{Version: Version{Release: R116}, Level: 9}); list[0] != want {
			t.Errorf("%+v is first", list[0])
		}
		for _, e := range list {
			if e.Version.Release == 0 {
				t.Errorf("%+v has no release", e)
			}
		}
	}
	same := Encoder{Version: Version{Release: V1_9_4}, Level: 9}.Same()
	var got []Release
	for _, e := range same {
		if e.Version.Machine == LittleEndian64 {
			got = append(got, e.Version.Release)
		}
		if e.Level != 9 {
			t.Errorf("%+v", e)
		}
	}
	if want := []Release{V1_8_3, V1_9_0, V1_9_1, V1_9_2, V1_9_3, V1_9_4, V1_10_0, V1_11_0, V1_11_1}; !slices.Equal(got, want) {
		t.Errorf("as v1.9.4 at level 9: %v, want %v", got, want)
	}
	if n := len(Encoder{Version: Version{Release: R129}, Acceleration: 7}.Same()); n != 6 {
		t.Errorf("%d are as r129 with an acceleration of 7", n) // 3 releases, 2 machines
	}
}
