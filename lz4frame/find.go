// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync/atomic"

	"github.com/W-Floyd/go-lz4/internal/parallel"
	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

var (
	// ErrNotFound means that no known encoder writes the frame. It is that of package lz4.
	ErrNotFound = lz4.ErrNotFound
	// ErrDictionary means that a frame needs a dictionary.
	ErrDictionary = errors.New("lz4frame: the frame needs a dictionary")
)

// Search finds how a frame was made. The zero value is ready to use.
type Search struct {
	// Workers is the most goroutines at work. 0 is one for each processor. Each may hold a
	// few blocks in memory.
	Workers int
	// MaxAcceleration is as in lz4.Search.
	MaxAcceleration int
	// Limit is the most bytes that the frame may expand to, or ErrLimit. 0 is no limit.
	Limit int64
}

// Find returns what rebuilds exactly the size bytes of r, which must be one frame: an LZ4
// frame with independent or linked blocks, or a legacy one.
//
// All checksums are verified first, and then that the Recipe gives every block, and which
// ones are stored. Often others would, too. The first is chosen, in the order of
// lz4.Encoders or lz4.StreamEncoders, and then that of Chain. So the release need not be
// the one that made the frame, and the program of that release need not make the same
// header. If nothing tells encoders apart, as in a frame without blocks, it is simply the
// first of them.
//
// The error is ErrNotFound if nothing gives the frame. That is so, too, if blocks have
// uneven sizes, or for what is not tried: FavorDecompressionSpeed, libraries that were
// built with other settings, and most ways to divide input among several calls. A frame
// with a dictionary gives ErrDictionary if it says so, but the program's do not, and then
// it is ErrCorrupt or ErrNotFound. Other errors are those of Reader, with ErrTrailing for
// anything after the frame.
func (s Search) Find(ctx context.Context, r io.ReaderAt, size int64) (Recipe, error) {
	if s.Limit <= 0 {
		s.Limit = math.MaxInt64
	}
	l, err := readLayout(r, size)
	if err != nil {
		return Recipe{}, err
	}
	if err := l.verify(ctx, s.Limit); err != nil {
		return Recipe{}, err
	}
	if l.Header.Linked {
		return s.linked(ctx, l)
	}
	return s.alone(ctx, l)
}

// place is where the bytes of a block are in the frame.
type place struct {
	at     int64
	size   int32
	stored bool
}

type layout struct {
	r io.ReaderAt
	Recipe
	blocks []place
	sum    uint32 // of the content
	total  uint32 // the appended size
}

func readFull(r io.ReaderAt, b []byte, at int64) error {
	if n, err := r.ReadAt(b, at); n < len(b) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return truncated(err)
	}
	return nil
}

func readLayout(r io.ReaderAt, size int64) (*layout, error) {
	l := &layout{r: r}
	at := int64(0)
	number := func() (uint32, error) {
		var b [4]byte
		if size-at < 4 {
			return 0, ErrTruncated
		}
		err := readFull(r, b[:], at)
		at += 4
		return binary.LittleEndian.Uint32(b[:]), err
	}
	magic, err := number()
	if err != nil {
		return nil, err
	}
	switch magic {
	case magicFrame:
	case magicLegacy:
		l.Header.Legacy = true
	default:
		return nil, ErrFormat
	}

	var b [4 + 15]byte
	n := 4
	if !l.Header.Legacy {
		if size < 5 {
			return nil, ErrTruncated
		}
		if err := readFull(r, b[:5], 0); err != nil {
			return nil, err
		}
		n += headerSize(b[4])
	}
	if size < int64(n) {
		return nil, ErrTruncated
	}
	if err := readFull(r, b[:n], 0); err != nil {
		return nil, err
	}
	l.HeaderBytes = bytes.Clone(b[:n])
	at = int64(n)
	if l.Header.Legacy {
		return l, l.legacy(number, &at, size)
	}
	if l.Header, err = parseHeader(b[4:n]); err != nil {
		return nil, err
	}
	if l.Header.HasDictID {
		return nil, ErrDictionary
	}
	for {
		v, err := number()
		if err != nil {
			return nil, err
		}
		if v == 0 {
			break
		}
		p := place{at, int32(v &^ stored), v&stored != 0}
		if int(p.size) > l.Header.BlockSize.bytes() {
			return nil, ErrCorrupt
		}
		l.blocks = append(l.blocks, p)
		at += int64(p.size)
		if l.Header.BlockChecksum {
			at += 4
		}
	}
	if l.Header.ContentChecksum {
		if l.sum, err = number(); err != nil {
			return nil, err
		}
	}
	if at != size {
		return nil, ErrTrailing
	}
	return l, nil
}

func (l *layout) legacy(number func() (uint32, error), at *int64, size int64) error {
	for *at < size {
		if size-*at < 4 {
			return ErrTrailing
		}
		v, err := number()
		if err != nil {
			return err
		}
		switch {
		case *at == size:
			l.AppendedSize = true
			l.total = v
			return nil
		case v == 0 || v > legacyBound:
			return ErrTrailing
		case int64(v) > size-*at:
			return ErrTruncated
		}
		l.blocks = append(l.blocks, place{*at, int32(v), false})
		*at += int64(v)
	}
	return nil
}

// block reads a block and expands it. It verifies the block checksum if asked.
func (l *layout) block(i int, before []byte, verify bool) (b block, err error) {
	p := l.blocks[i]
	n := int(p.size)
	data := make([]byte, n, n+4)
	if verify && l.Header.BlockChecksum {
		data = data[:n+4]
	}
	if err := readFull(l.r, data, p.at); err != nil {
		return b, err
	}
	b.packed, b.stored = data[:n:n], p.stored
	if len(data) > n {
		if xxh32.Sum(b.packed) != binary.LittleEndian.Uint32(data[n:]) {
			return b, ErrChecksum
		}
	}
	if b.stored {
		b.plain = b.packed
		return b, nil
	}
	most := legacyBlock
	if !l.Header.Legacy {
		most = l.Header.BlockSize.bytes()
	}
	if b.plain, err = lz4.DecompressDict(nil, b.packed, before, most); err != nil {
		if errors.Is(err, lz4.ErrCorrupt) && !l.Header.Legacy {
			return b, fmt.Errorf("%w, or a dictionary is missing", ErrCorrupt)
		}
		return b, ErrCorrupt
	}
	return b, nil
}

// each calls f for all blocks in order, until it returns false.
func (l *layout) each(ctx context.Context, verify bool, f func(i int, b block) bool) error {
	var before []byte
	for i := range l.blocks {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := l.block(i, before, verify)
		if err != nil {
			return err
		}
		if !f(i, b) {
			return nil
		}
		if l.Header.Linked {
			before = append(before, b.plain[max(0, len(b.plain)-history):]...)
			before = append(before[:0], before[max(0, len(before)-history):]...)
		}
	}
	return ctx.Err()
}

// verify reads all of the frame, and finds how much each block holds.
func (l *layout) verify(ctx context.Context, limit int64) error {
	var total int64
	var hash xxh32.Digest
	hash.Reset()
	size, even := 0, true
	var over bool
	err := l.each(ctx, true, func(i int, b block) bool {
		n := len(b.plain)
		if total += int64(n); total > limit {
			over = true
			return false
		}
		if i == 0 {
			size = n
		}
		even = even && n > 0 && n <= size && (n == size || i == len(l.blocks)-1)
		if l.Header.ContentChecksum {
			hash.Write(b.plain)
		}
		return true
	})
	most := l.blockBytes()
	switch {
	case err != nil:
		return err
	case over:
		return ErrLimit
	case l.Header.ContentSize != 0 && l.Header.ContentSize != uint64(total),
		l.Header.ContentChecksum && l.sum != hash.Sum32():
		return ErrChecksum
	case l.AppendedSize && l.total != uint32(total):
		return ErrTrailing
	case !even || l.Header.Legacy && len(l.blocks) > 1 && size != most:
		return fmt.Errorf("%w: it has blocks of uneven sizes", ErrNotFound)
	}
	if len(l.blocks) > 1 && size != most {
		l.BlockBytes = size
	}
	return nil
}

// samples is how many blocks are tried with all encoders.
const samples = 6

// sample chooses blocks from all over the frame. Those that shrank to about half tell most
// about their encoder: others are nearly all literals, or a few long matches.
func (l *layout) sample() (list []int) {
	n := len(l.blocks)
	parts := min(n, samples)
	half := l.blockBytes() / 2
	for part := range parts {
		best, off := -1, 0
		for i := part * n / parts; i < (part+1)*n/parts; i++ {
			d := int(l.blocks[i].size) - half
			if d = max(d, -d); !l.blocks[i].stored && (best < 0 || d < off) {
				best, off = i, d
			}
		}
		if best >= 0 {
			list = append(list, best)
		}
	}
	return list
}

func (s Search) alone(ctx context.Context, l *layout) (Recipe, error) {
	sample := l.sample()
	known := make([]bool, len(l.blocks))
	pairs := make([]lz4.Pair, len(sample))
	for i, at := range sample {
		b, err := l.block(at, nil, false)
		if err != nil {
			return Recipe{}, err
		}
		if !l.Header.Legacy && len(b.packed) >= len(b.plain) {
			return Recipe{}, ErrNotFound // it would be stored
		}
		known[at] = true
		pairs[i] = lz4.Pair{Packed: b.packed, Plain: b.plain}
	}
	left, err := lz4.Search{Workers: s.Workers, MaxAcceleration: s.MaxAcceleration}.Find(ctx, pairs...)
	if err != nil {
		return Recipe{}, err
	}
	pairs = nil
	for _, e := range left {
		recipe := l.Recipe
		recipe.Encoder = e
		errs := make([]error, len(l.blocks))
		ok := parallel.Each(ctx, s.Workers, len(l.blocks), func(i int) bool {
			if known[i] {
				return true
			}
			b, err := l.block(i, nil, false)
			errs[i] = err
			return err == nil && recipe.maker().makes(ctx, b)
		})
		if err := errors.Join(append(errs, ctx.Err())...); err != nil {
			return Recipe{}, err
		}
		if ok {
			return recipe, nil
		}
	}
	return Recipe{}, ErrNotFound
}

// chains are those that a release can have, or a later one of which it is the oldest with
// the same blocks: what v1.10.0 writes can be given as of v1.9.2.
func (l *layout) chains(r lz4.Release) []Chain {
	switch {
	case len(l.blocks) < 2:
		return []Chain{Continuous}
	case l.BlockBytes != 0:
	case r >= lz4.V1_11_0:
		return []Chain{Continuous, ByBlock, ByPiece, ByJob}
	case r >= lz4.V1_9_2:
		return []Chain{Continuous, ByBlock, ByThread}
	}
	return []Chain{Continuous, ByBlock}
}

func (s Search) linked(ctx context.Context, l *layout) (Recipe, error) {
	if len(l.blocks) == 0 {
		l.Encoder = lz4.StreamEncoders(1)[0]
		return l.Recipe, nil
	}
	var start []block
	total := 0
	err := l.each(ctx, false, func(i int, b block) bool {
		start = append(start, b)
		total += len(b.plain)
		return i == 0 || total <= 1<<20
	})
	if err != nil {
		return Recipe{}, err
	}
	most := s.MaxAcceleration
	if most == 0 {
		most = lz4.DefaultMaxAcceleration
	}
	all := lz4.StreamEncoders(most)
	// The rarer ones only if no other fits.
	common := slices.IndexFunc(all, func(e lz4.Encoder) bool { return e.Version.Machine == lz4.BigEndian64 })
	for _, encoders := range [][]lz4.Encoder{all[:common], all[common:]} {
		left, err := s.starting(ctx, l, start, encoders)
		if err != nil {
			return Recipe{}, err
		}
		if len(start) < len(l.blocks) {
			if left, err = s.whole(ctx, l, left); err != nil {
				return Recipe{}, err
			}
		}
		if len(left) > 0 {
			return left[0], nil
		}
	}
	return Recipe{}, ErrNotFound
}

// starting returns what makes the start of a linked frame, in order. If that is all of it,
// some after the first may be missing.
func (s Search) starting(ctx context.Context, l *layout, start []block, encoders []lz4.Encoder) (left []Recipe, err error) {
	found := make([][]Recipe, len(encoders))
	var enough atomic.Int64 // no encoder from here on is needed
	enough.Store(int64(len(encoders)))
	parallel.Each(ctx, s.Workers, len(encoders), func(i int) bool {
		if int64(i) >= enough.Load() {
			return true
		}
		r := l.Recipe
		r.Encoder = encoders[i]
		first := r.maker()
		if !first.makes(ctx, start[0]) {
			return true
		}
	chains:
		for _, r.Chain = range l.chains(r.Encoder.Version.Release) {
			m := first.as(r.Chain, start[0].plain)
			for _, b := range start[1:] {
				if !m.makes(ctx, b) {
					continue chains
				}
			}
			found[i] = append(found[i], r)
			if len(start) == len(l.blocks) {
				for n := enough.Load(); int64(i) < n && !enough.CompareAndSwap(n, int64(i)); n = enough.Load() {
				}
				break
			}
		}
		return true
	})
	return slices.Concat(found...), ctx.Err()
}

// whole returns the first of left that makes all of a linked frame, if any. It tries a few
// at a time.
func (s Search) whole(ctx context.Context, l *layout, left []Recipe) ([]Recipe, error) {
	for some := range slices.Chunk(left, parallel.Workers(s.Workers)) {
		makers := make([]*maker, len(some))
		for i, r := range some {
			makers[i] = r.maker()
		}
		err := l.each(ctx, false, func(_ int, b block) bool {
			parallel.Each(ctx, s.Workers, len(some), func(i int) bool {
				if makers[i] != nil && !makers[i].makes(ctx, b) {
					makers[i] = nil
				}
				return true
			})
			return slices.ContainsFunc(makers, func(m *maker) bool { return m != nil })
		})
		if err != nil {
			return nil, err
		}
		for i, m := range makers {
			if m != nil {
				return some[i : i+1], nil
			}
		}
	}
	return nil, nil
}
