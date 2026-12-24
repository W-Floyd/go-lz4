// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/W-Floyd/go-lz4/internal/parallel"
)

// ErrNotFound means that no known encoder writes the data.
var ErrNotFound = errors.New("lz4: no known encoder writes this")

// Encoder is a compressor with its settings.
type Encoder struct {
	Version Version
	// Level is that of LZ4 HC, from 1 on, or 0 for the fast compressor.
	Level int
	// Acceleration is that of the fast compressor. 0 is as 1.
	Acceleration int
}

// Compress appends the compressed form of src to dst, as Version's CompressFast or
// CompressHC.
func (e Encoder) Compress(dst, src []byte) []byte {
	if e.Level == 0 {
		return e.Version.CompressFast(dst, src, e.Acceleration)
	}
	return e.Version.CompressHC(dst, src, e.Level)
}

// CompressesTo reports whether Compress gives packed. If not, it mostly finds out early.
// It also gives up, and returns false, when ctx is done.
func (e Encoder) CompressesTo(ctx context.Context, packed, src []byte) bool {
	t := &target{ctx: ctx, want: packed}
	if len(src) > maxInput {
		return false
	}
	if e.Level == 0 {
		f := e.Version.oneShot(src)
		defer fasts.Put(f)
		f.target = t
		defer func() { f.target = nil }()
		out, ok := f.compress(nil, block{buf: src}, f.release.acceleration(e.Acceleration), noLimit)
		return ok && t.is(out)
	}
	o := output{src: src, limit: noLimit, release: e.Version.Release.orLatest(), target: t}
	e.Version.compressHC(&o, o.release.level(e.Level))
	return !o.wrong && t.is(o.dst)
}

// target is what a compressor's output is compared with as it is made.
type target struct {
	ctx   context.Context
	want  []byte
	same  int // so many bytes are known to be right
	calls int
}

// begins says if want begins with out, which begins with what it was the last time.
func (t *target) begins(out []byte) bool {
	if t.calls++; t.calls%64 == 0 && t.ctx.Err() != nil {
		return false
	}
	if len(out) > len(t.want) || !bytes.Equal(out[t.same:], t.want[t.same:len(out)]) {
		return false
	}
	t.same = len(out)
	return true
}

func (t *target) is(out []byte) bool { return len(out) == len(t.want) && t.begins(out) }

// releases are all that are known, oldest first.
var releases = []Release{
	R116, R117, R118, R119, R120, R121, R122, R123, R124, R125, R126, R127, R128, R129, R130, R131,
	V1_7_3, V1_7_4, V1_7_5, V1_8_0, V1_8_1, V1_8_2, V1_8_3, V1_9_0, V1_9_1, V1_9_2, V1_9_3, V1_9_4,
	V1_10_0, V1_11_0, V1_11_1,
}

// highest is the last level that is not as the one before.
func (r Release) highest() int {
	switch {
	case r < R124:
		return 17
	case r < V1_7_5:
		return 16
	case r < V1_8_0:
		return 13
	}
	return 12
}

// class is all that the output of an encoder depends on, but for the input: what the
// compressors take from a Version, as they see it. Encoders of one class are the same.
type class struct {
	settings     // of a level
	fast         bool
	acceleration int
	small, large entry
	halved, big  bool
	word         int
	since        Release // the last change of behaviour
}

// last is the last of some releases that is not after r.
func (r Release) last(changes ...Release) (last Release) {
	for _, c := range changes {
		if r >= c {
			last = c
		}
	}
	return last
}

// class is that for blocks by themselves, or for the blocks of a stream. In streams, some
// classes may have the same output.
func (e Encoder) class(stream bool) class {
	v, r := e.Version, e.Version.Release.orLatest()
	if e.Level == 0 {
		c := class{
			fast:         true,
			acceleration: r.acceleration(e.Acceleration),
			small:        v.entry(true),
			large:        v.entry(false),
			halved:       v.halved(),
			since:        r.last(R118, V1_8_2, V1_11_0),
		}
		if stream {
			c.word = v.word()
			c.since = r.last(R118, R125, R129, V1_8_2, V1_9_0, V1_9_2, V1_11_0)
		}
		return c
	}
	c := class{settings: r.level(e.Level), big: v.Machine == BigEndian64}
	switch {
	case stream && c.parser == tree:
		c.since = r.last(V1_7_5, V1_8_0) // the first depends on memory
	case stream:
		c.since = r.last(R124, R128, V1_7_3, V1_8_1, V1_8_2, V1_8_3, V1_9_0, V1_9_2, V1_9_3, V1_10_0, V1_11_0)
	case c.parser == mid:
		c.since = r.last(V1_11_0)
	case c.parser == optimal:
		c.since = r.last(V1_8_2, V1_8_3, V1_9_2, V1_11_0)
	case c.parser == lazy && c.runs:
		c.since = r.last(V1_8_2, V1_8_3)
	case c.parser == lazy:
		c.since = r.last(R124, R128, V1_7_3, V1_8_2)
	}
	return c
}

// all calls f for every release, machine and level, in the order to try them.
func all(f func(Encoder)) {
	levels := []int{9, 0, 1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15, 16, 17}
	for _, machines := range [][]Machine{{LittleEndian64, LittleEndian32, ARM64}, {BigEndian64}} {
		for _, level := range levels {
			for _, r := range releases {
				if level > r.highest() {
					continue
				}
				for _, m := range machines {
					e := Encoder{Version: Version{Release: r, Machine: m}, Level: level}
					if level == 0 {
						e.Acceleration = 1
					}
					f(e)
				}
			}
		}
	}
}

func distinct(stream bool) func() []Encoder {
	return sync.OnceValue(func() (list []Encoder) {
		seen := map[class]bool{}
		all(func(e Encoder) {
			if c := e.class(stream); !seen[c] {
				seen[c] = true
				list = append(list, e)
			}
		})
		return list
	})
}

var alone, streamed = distinct(false), distinct(true)

func accelerated(list []Encoder, most int) []Encoder {
	list = slices.Clone(list)
	most = min(most, maxAcceleration)
	for _, e := range list {
		if e.Level != 0 || e.Version.Release < R129 {
			continue
		}
		for a := 2; a <= most; a++ {
			e.Acceleration = a
			list = append(list, e)
		}
	}
	return list
}

// Encoders are those with different output for blocks by themselves, one for each set of
// releases, machines and levels that have the same. Same has the others of a set. For the
// fast compressor, these are those with an acceleration up to most.
//
// They are in the order to try them: LZ4 HC at level 9, the fast compressor, the other
// levels, all of these for big-endian machines, and more acceleration. In each, older
// releases are first, and each set has its oldest release. So a new release changes
// neither what is found nor the choice among several.
func Encoders(most int) []Encoder { return accelerated(alone(), most) }

// StreamEncoders is Encoders for blocks with a history, whose output changed in more
// releases. Not all need to differ.
func StreamEncoders(most int) []Encoder { return accelerated(streamed(), most) }

// Same returns all encoders of known releases that give the same output as e for every
// block by itself, e among them. It does not know other MemoryUsage and MaxDistance.
func (e Encoder) Same() (list []Encoder) {
	c := e.class(false)
	all(func(x Encoder) {
		if x.Level == 0 {
			x.Acceleration = max(1, c.acceleration)
		}
		if x.class(false) == c {
			list = append(list, x)
		}
	})
	return list
}

// Pair is a block, compressed and expanded.
type Pair struct{ Packed, Plain []byte }

// Search finds what compressed some data. The zero value is ready to use.
type Search struct {
	// Workers is the most goroutines at work. 0 is one for each processor.
	Workers int
	// MaxAcceleration is the highest acceleration of the fast compressor to try. 0 is
	// DefaultMaxAcceleration.
	MaxAcceleration int
}

// DefaultMaxAcceleration is enough for lz4 --fast=1 to --fast=64.
const DefaultMaxAcceleration = 65

// Find returns those of Encoders that write every one of the blocks, in that order, or
// ErrNotFound. Each block is one by itself, without a dictionary.
//
// To have several is normal, above all with short or simple blocks. All of them are right
// for these blocks, and none need be what made them. It tries libraries built with the
// default settings only.
func (s Search) Find(ctx context.Context, blocks ...Pair) ([]Encoder, error) {
	most := s.MaxAcceleration
	if most == 0 {
		most = DefaultMaxAcceleration
	}
	left := Encoders(most)
	for _, b := range blocks {
		keep := make([]bool, len(left))
		parallel.Each(ctx, s.Workers, len(left), func(i int) bool {
			keep[i] = left[i].CompressesTo(ctx, b.Packed, b.Plain)
			return true
		})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := 0
		for i, e := range left {
			if keep[i] {
				left[n] = e
				n++
			}
		}
		if left = left[:n]; n == 0 {
			return nil, ErrNotFound
		}
	}
	return left, ctx.Err()
}
