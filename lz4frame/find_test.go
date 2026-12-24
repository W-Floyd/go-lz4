// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/W-Floyd/go-lz4/internal/lz4test"
	"github.com/W-Floyd/go-lz4/internal/parallel"
	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

func find(s Search, frame []byte) (Recipe, error) {
	return s.Find(context.Background(), bytes.NewReader(frame), int64(len(frame)))
}

// content is easy at the start and the end, so that not every block tells much.
func content(n int) []byte {
	rng := lz4test.NewRNG(n)
	b := make([]byte, n/40, n)
	b = append(b, lz4test.Words(rng, n/4)...)
	b = append(b, lz4test.Mixed(rng, n/4)...)
	b = append(b, rng.Noise(nil, n/8, 256)...)
	b = append(b, lz4test.Words(rng, n/8)...)
	return append(b, make([]byte, n-len(b))...)
}

type made struct {
	name  string
	frame []byte
	src   []byte
}

// madeByAll has those of the program and of the library, of all releases.
func madeByAll() (all []func() made) {
	add := func(name string, r lz4.Release, src []byte, f func(dst, src []byte) []byte) {
		all = append(all, func() made { return made{tag(r) + " " + name, f(nil, src), src} })
	}
	// The releases that changed how frames are divided, or the last before that.
	changed := []lz4.Release{lz4.R117, lz4.R124, lz4.R128, lz4.R129, lz4.V1_8_0, lz4.V1_9_4, lz4.V1_10_0, lz4.V1_11_1}
	small, middle, large := content(300001), content(1300001), content(5<<20+77)
	for i, r := range []lz4.Release{
		lz4.R116, lz4.R117, lz4.R118, lz4.R121, lz4.R123, lz4.R124, lz4.R125, lz4.R127, lz4.R128, lz4.R129, lz4.R131, lz4.V1_7_3,
		lz4.V1_7_4, lz4.V1_7_5, lz4.V1_8_0, lz4.V1_8_1, lz4.V1_8_2, lz4.V1_8_3, lz4.V1_9_0, lz4.V1_9_1, lz4.V1_9_2, lz4.V1_9_3, lz4.V1_9_4,
		lz4.V1_10_0, lz4.V1_11_0, lz4.V1_11_1,
	} {
		v := lz4.Version{Release: r, Machine: lz4.Machine(i % 4)}
		for _, level := range []int{0, -3, 3, 9, 12} {
			if (level == 3 || level == -3 || level == 12) && !slices.Contains(changed, r) {
				continue
			}
			if r == lz4.V1_7_5 && level > 10 || r < lz4.V1_8_3 && level < 0 {
				continue
			}
			for _, x := range []struct {
				name string
				p    Program
				src  []byte
			}{
				{"-B5 -BX", Program{BlockSize: Block256K, BlockChecksum: true}, small},
				{"-B4 -BD", Program{BlockSize: Block64K, Linked: true}, small},
				{"-B4 -BD, middle", Program{BlockSize: Block64K, Linked: true}, middle},
				{"-B6 -BD", Program{BlockSize: Block1M, Linked: true, ContentSize: true}, large},
				{"-B6 -BD --single-thread", Program{BlockSize: Block1M, Linked: true, SingleThread: true}, large},
				{"-BD", Program{Linked: true, NoContentChecksum: true}, large},
				{"-B70000", Program{BlockBytes: 70000}, small},
				{"-B70000 -BD", Program{BlockBytes: 70000, Linked: true}, small},
				{"-B1000 -BD", Program{BlockBytes: 1000, Linked: true}, small},
				{"-l", Program{Legacy: true}, small},
			} {
				x.p.Version, x.p.Level = v, level
				if len(x.src) > 1<<20 && (level != 0 && level != 9 || testing.Short() || !slices.Contains(changed, r)) {
					continue
				}
				add(fmt.Sprintf("%d %s", level, x.name), r, x.src, x.p.Compress)
			}
			if r < lz4.R123 {
				continue
			}
			o := Options{Version: v, Level: level}
			add(fmt.Sprintf("%d compressFrame", level), r, small, o.Compress)
			o.BlockChecksum = true
			add(fmt.Sprintf("%d one update", level), r, small, func(dst, src []byte) []byte { return o.run(dst, src, []string{"1000"}) })
			o.AutoFlush = true
			add(fmt.Sprintf("%d updates", level), r, small, func(dst, src []byte) []byte { return o.run(dst, src, []string{"65536"}) })
		}
	}
	return all
}

func TestFind(t *testing.T) {
	all := madeByAll()
	if testing.Short() {
		for i := range len(all) / 16 {
			all[i] = all[i*16+i%16]
		}
		all = all[:len(all)/16]
	}
	parallel.Each(context.Background(), 0, len(all), func(i int) bool {
		x := all[i]()
		r, err := find(Search{Workers: 1}, x.frame)
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
		} else if !bytes.Equal(r.Compress(nil, x.src), x.frame) {
			t.Errorf("%s: wrong recipe %+v", x.name, r)
		}
		return true
	})
}

// Larger than a legacy block, and than the pieces of v1.10.0.
func TestFindLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	src := content(9 << 20)
	for _, x := range []struct {
		name string
		p    Program
	}{
		{"legacy", Program{Version: lz4.Version{Release: lz4.R128}, Level: 9, Legacy: true}},
		{"legacy, latest", Program{Level: 5, Legacy: true}},
		{"v1.10.0", Program{Version: lz4.Version{Release: lz4.V1_10_0}, BlockSize: Block256K, Linked: true}},
		{"v1.10.0, 9", Program{Version: lz4.Version{Release: lz4.V1_10_0}, Level: 9, Linked: true}},
		{"v1.11.0", Program{Level: 4, Linked: true}},
		{"single", Program{Level: 4, Linked: true, SingleThread: true, BlockSize: Block256K}},
	} {
		frame := x.p.Compress(nil, src)
		r, err := find(Search{}, frame)
		if err != nil || !bytes.Equal(r.Compress(nil, src), frame) {
			t.Errorf("%s: %v, %+v", x.name, err, r)
		}
	}
}

// The choice does not depend on how many goroutines there are.
func TestFindStable(t *testing.T) {
	src := make([]byte, 200000)
	for _, linked := range []bool{false, true} {
		frame := Program{Level: 5, BlockSize: Block64K, Linked: linked}.Compress(nil, src)
		for n := range 8 {
			r, err := find(Search{Workers: n + 1}, frame)
			if err != nil {
				t.Fatal(err)
			}
			want := lz4.Encoder{Version: lz4.Version{Release: lz4.R116}, Level: 9}
			if linked {
				want.Version.Release = lz4.V1_8_1 // older ones do not make so long a match
			}
			if r.Encoder != want || r.Chain != Continuous {
				t.Errorf("linked %v, %d goroutines: %+v, %v", linked, n+1, r.Encoder, r.Chain)
			}
		}
	}
}

// The images that were seen, and why another release's program did not make them though
// its blocks were right: r125 to v1.7.5 ignore -BX.
func TestFindImage(t *testing.T) {
	src := lz4test.Words(lz4test.NewRNG(1), 1<<20)
	p := Program{Version: lz4.Version{Release: lz4.R116}, Level: 9, BlockSize: Block256K, BlockChecksum: true}
	frame := p.Compress(nil, src)
	r, err := find(Search{}, frame)
	if err != nil {
		t.Fatal(err)
	}
	if want := (lz4.Encoder{Version: lz4.Version{Release: lz4.R116}, Level: 9}); r.Encoder != want {
		t.Errorf("%+v, want %+v", r.Encoder, want)
	}
	if want := (Header{BlockSize: Block256K, BlockChecksum: true, ContentChecksum: true}); r.Header != want {
		t.Errorf("%+v, want %+v", r.Header, want)
	}
	if want := "\x04\x22\x4d\x18\x74\x50"; string(r.HeaderBytes[:6]) != want || len(r.HeaderBytes) != 7 {
		t.Errorf("header % x", r.HeaderBytes)
	}
	r.Encoder.Version.Release = lz4.R128
	if !bytes.Equal(r.Compress(nil, src), frame) {
		t.Error("the blocks of r128 differ")
	}
	p.Version.Release = lz4.R128
	if other := p.Compress(nil, src); other[4] != 0x64 {
		t.Errorf("r128 writes flags %x", other[4])
	}
}

// reframe corrects the checksums of a frame after a change, if its blocks can be read.
func reframe(frame []byte) ([]byte, bool) {
	h, err := parseHeader(frame[4 : 4+headerSize(frame[4])])
	if err != nil {
		return nil, false
	}
	out := h.append(nil)
	var all, before []byte
	for rest := frame[len(out):]; ; {
		v := binary.LittleEndian.Uint32(rest)
		if v == 0 {
			h.ContentSize = uint64(len(all))
			return h.end(append(h.append(nil), out[len(h.append(nil)):]...), xxh32.Sum(all)), true
		}
		n := v &^ stored
		packed := rest[4 : 4+n]
		if h.Linked {
			before = all
		}
		plain := packed
		if v&stored == 0 {
			if plain, err = lz4.DecompressDict(nil, packed, before, h.BlockSize.bytes()); err != nil {
				return nil, false
			}
		}
		all = append(all, plain...)
		out = append(append(out, rest[:4]...), packed...)
		rest = rest[4+n:]
		if h.BlockChecksum {
			out = binary.LittleEndian.AppendUint32(out, xxh32.Sum(packed))
			rest = rest[4:]
		}
	}
}

// A change of one byte, with the right checksums, mostly gives what no encoder writes. A
// changed literal can be right if all matches copy it.
func TestFindChanged(t *testing.T) {
	src := lz4test.Words(lz4test.NewRNG(2), 150000)
	if testing.Short() {
		t.Skip("slow")
	}
	for _, p := range []Program{
		{Level: 9, BlockSize: Block64K, BlockChecksum: true, ContentSize: true},
		{Level: 9, BlockSize: Block64K, BlockChecksum: true, ContentSize: true, Linked: true},
	} {
		frame := p.Compress(nil, src)
		changed, found := 0, 0
		for at := 19; at < len(frame)-12; at += 701 {
			b := bytes.Clone(frame)
			b[at] ^= 1
			b, ok := reframe(b)
			if !ok {
				continue
			}
			plain, err := Decompress(nil, b, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			changed++
			r, err := find(Search{MaxAcceleration: 1}, b)
			if err == nil {
				found++
				if !bytes.Equal(r.Compress(nil, plain), b) {
					t.Errorf("byte %d: wrong recipe %+v", at, r)
				}
			} else if !errors.Is(err, ErrNotFound) {
				t.Errorf("byte %d: %v", at, err)
			}
		}
		t.Logf("linked %v: %d changes, %d found", p.Linked, changed, found)
		if changed < 20 || found > changed/2 {
			t.Errorf("linked %v: %d of %d found", p.Linked, found, changed)
		}
	}
}

func TestFindErrors(t *testing.T) {
	src := lz4test.Words(lz4test.NewRNG(2), 400000)
	alone := Program{Version: lz4.Version{Release: lz4.V1_9_4}, Level: 9, BlockSize: Block64K, BlockChecksum: true, ContentSize: true}
	linked := alone
	linked.Linked = true
	legacy := Program{Level: 9, Legacy: true}.Compress(nil, src)
	kernel := binary.LittleEndian.AppendUint32(bytes.Clone(legacy), uint32(len(src)))
	dict := lz4test.Words(lz4test.NewRNG(2), 5000)
	noise := lz4test.NewRNG(1).Noise(nil, 1000, 256)

	flip := func(b []byte, at int) []byte {
		b = bytes.Clone(b)
		if at < 0 {
			at += len(b)
		}
		b[at] ^= 1
		return b
	}
	type row struct {
		name  string
		frame []byte
		want  error
	}
	rows := []row{
		{"empty", nil, ErrTruncated},
		{"magic of something else", []byte("something else"), ErrFormat},
		{"skippable", []byte("\x50\x2a\x4d\x18\x00\x00\x00\x00"), ErrFormat},
		{"dictionary id", Options{DictID: 5}.Compress(nil, src), ErrDictionary},
		{"dictionary", Program{Dict: dict, Level: 9}.Compress(nil, src), ErrCorrupt},
		{"kernel", kernel, nil},
		{"kernel, wrong size", flip(kernel, -4), ErrTrailing},
		{"kernel, twice", append(bytes.Clone(kernel), kernel[len(kernel)-4:]...), ErrTruncated},
		{"legacy, cut", legacy[:len(legacy)-1], ErrTruncated},
		{"legacy, half a number", append(bytes.Clone(legacy), 1, 0), ErrTrailing},
		{"legacy, two", append(bytes.Clone(legacy), legacy...), ErrTrailing},
		{"legacy, nothing", legacy[:4], nil},
		{"uneven", Options{Independent: true}.run(nil, src, []string{"5000", "f", "100", "f"}), ErrNotFound},
		{"uneven, linked", Options{}.run(nil, src, []string{"5000", "f", "100", "f"}), ErrNotFound},
		{"nothing", Program{}.Compress(nil, nil), nil},
		{"only stored", Program{}.Compress(nil, noise), nil},
		{"only stored, linked", Options{}.run(nil, append(noise, lz4test.NewRNG(4).Noise(nil, 200000, 256)...), []string{"1000"}), nil},
		// Level 13 of v1.7.5 finds no matches.
		{"stored without need", Options{Independent: true}.run(nil, src, []string{"400000u"}), nil},
		{"stored without need, linked", Options{}.run(nil, src, []string{"400000u"}), nil},
		{"stored in part", Options{Independent: true}.run(nil, src, []string{"65536u", "65536"}), ErrNotFound},
		{"stored in part, linked", Options{}.run(nil, src, []string{"65536u", "65536"}), ErrNotFound},
	}
	for _, p := range []Program{alone, linked} {
		frame := p.Compress(nil, src)
		name := func(s string) string {
			if p.Linked {
				return "linked, " + s
			}
			return s
		}
		rows = append(rows, []row{
			{name("right"), frame, nil},
			{name("one more byte"), append(bytes.Clone(frame), 0), ErrTrailing},
			{name("another frame"), append(bytes.Clone(frame), frame...), ErrTrailing},
			{name("header checksum"), flip(frame, 14), ErrChecksum},
			{name("header"), flip(frame, 6), ErrChecksum},
			{name("block"), flip(frame, 30), ErrChecksum},
			{name("content checksum"), flip(frame, -1), ErrChecksum},
			{name("no block checksum"), flip(frame, 15+4+int(binary.LittleEndian.Uint32(frame[15:]))), ErrChecksum},
		}...)
		size := p
		size.ContentSize, size.NoContentChecksum = false, true
		wrong := size.Compress(nil, src)
		h, _ := parseHeader(wrong[4:7])
		h.ContentSize = 399999
		rows = append(rows, row{name("content size"), append(h.append(nil), wrong[7:]...), ErrChecksum})
		for _, n := range []int{3, 4, 5, 14, 15, 17, 19, 100, len(frame) / 2, len(frame) - 5, len(frame) - 1} {
			rows = append(rows, row{name(fmt.Sprintf("cut to %d", n)), frame[:n], ErrTruncated})
		}
	}
	for _, x := range rows {
		r, err := find(Search{}, x.frame)
		if !errors.Is(err, x.want) {
			t.Errorf("%s: %v, want %v", x.name, err, x.want)
			continue
		}
		if err == nil {
			plain, err := Decompress(nil, x.frame, 1<<20)
			if err != nil && len(plain) > 0 || !bytes.Equal(r.Compress(nil, plain), x.frame) {
				t.Errorf("%s: wrong recipe %+v", x.name, r)
			}
		}
	}

	frame := alone.Compress(nil, src)
	if _, err := find(Search{Limit: int64(len(src))}, frame); err != nil {
		t.Error("at the limit:", err)
	}
	if _, err := find(Search{Limit: int64(len(src)) - 1}, frame); !errors.Is(err, ErrLimit) {
		t.Error("over the limit:", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Search{}).Find(ctx, bytes.NewReader(frame), int64(len(frame))); !errors.Is(err, context.Canceled) {
		t.Error("canceled:", err)
	}
	if _, err := (Search{}).Find(context.Background(), bytes.NewReader(frame[:len(frame)-1]), int64(len(frame))); !errors.Is(err, ErrTruncated) {
		t.Error("less than the size:", err)
	}
}

// greedy is another compressor: it takes the nearest match, and never looks ahead.
func greedy(src []byte) (dst []byte) {
	seen := map[[4]byte]int{}
	from := 0
	for p := 0; p+12 < len(src); {
		k := [4]byte(src[p:])
		q, ok := seen[k]
		seen[k] = p
		if !ok || p-q > 65535 {
			p++
			continue
		}
		n := 4
		for n < 18 && p+n < len(src)-5 && src[p+n] == src[q+n] {
			n++
		}
		dst = sequence(dst, src[from:p], n-4)
		dst = append(dst, byte(p-q), byte((p-q)>>8))
		p += n
		from = p
	}
	return sequence(dst, src[from:], 0)
}

func sequence(dst, literals []byte, low int) []byte {
	n := len(literals)
	dst = append(dst, byte(min(n, 15)<<4|low))
	if n >= 15 {
		for n -= 15; n >= 255; n -= 255 {
			dst = append(dst, 255)
		}
		dst = append(dst, byte(n))
	}
	return append(dst, literals...)
}

func foreign(src []byte, h Header, compress func([]byte) []byte) []byte {
	out := h.append(nil)
	for b := range slices.Chunk(src, h.BlockSize.bytes()) {
		packed := compress(b)
		out = append(binary.LittleEndian.AppendUint32(out, uint32(len(packed))), packed...)
	}
	return h.end(out, xxh32.Sum(src))
}

func TestFindForeign(t *testing.T) {
	src := lz4test.Words(lz4test.NewRNG(3), 300000)
	for _, linked := range []bool{false, true} {
		frame := foreign(src, Header{BlockSize: Block64K, Linked: linked, ContentChecksum: true}, greedy)
		if back, err := Decompress(nil, frame, len(src)); err != nil || !bytes.Equal(back, src) {
			t.Fatal(err)
		}
		if r, err := find(Search{}, frame); !errors.Is(err, ErrNotFound) {
			t.Errorf("linked %v: %+v, %v", linked, r, err)
		}
	}
}

func FuzzFind(f *testing.F) {
	src := lz4test.Mixed(lz4test.NewRNG(4), 3000)
	f.Add(Program{Level: 9, BlockChecksum: true}.Compress(nil, src))
	f.Add(Program{Level: 9, BlockBytes: 500, Linked: true, NoContentChecksum: true}.Compress(nil, src))
	f.Add(Program{Level: 9, Legacy: true}.Compress(nil, src))
	f.Fuzz(func(t *testing.T, frame []byte) {
		r, err := find(Search{Limit: 1 << 16, MaxAcceleration: 2}, frame)
		if err != nil {
			return
		}
		plain, err := Decompress(nil, frame, 1<<16)
		if err != nil && !errors.Is(err, ErrTrailing) {
			t.Fatal(err)
		}
		if !bytes.Equal(r.Compress(nil, plain), frame) {
			t.Fatalf("wrong recipe %+v", r)
		}
	})
}

// late is a block that LZ4 HC writes at level 9, but for the end.
func late(src []byte) []byte {
	packed := lz4.CompressHC(nil, src, 9)
	i, at := 0, 0
	for at < len(src)-2000 {
		length := func(n int) int {
			for more := n == 15; more; i++ {
				n += int(packed[i])
				more = packed[i] == 255
			}
			return n
		}
		token := int(packed[i])
		i++
		run := length(token >> 4)
		i += run + 2
		at += run + length(token&15) + 4
	}
	return append(packed[:i:i], greedy(src[at:])...)
}

// The worst case is a frame with large blocks that nothing writes: of another compressor,
// and one where that shows only near the end of each block.
func BenchmarkFindNothing(b *testing.B) {
	src := lz4test.Words(lz4test.NewRNG(5), 32<<20)
	for _, x := range []struct {
		name     string
		compress func([]byte) []byte
	}{{"foreign", greedy}, {"late", late}} {
		frame := foreign(src, Header{BlockSize: Block4M, ContentChecksum: true}, x.compress)
		if back, err := Decompress(nil, frame, len(src)); err != nil || !bytes.Equal(back, src) {
			b.Fatal(err)
		}
		b.Run(x.name, func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for b.Loop() {
				if _, err := find(Search{}, frame); !errors.Is(err, ErrNotFound) {
					b.Fatal(err)
				}
			}
		})
	}
}
