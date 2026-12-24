// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
)

var (
	// ErrCorrupt means that the input is not an LZ4 block: an offset is 0 or
	// reaches back past the start of the output and dictionary.
	ErrCorrupt = errors.New("lz4: corrupt input")
	// ErrTruncated means that the input ends within a sequence. A block has no end
	// marker, so one that is cut between two sequences goes unnoticed.
	ErrTruncated = errors.New("lz4: truncated input")
	// ErrLimit means that the output is larger than the limit.
	ErrLimit = errors.New("lz4: output exceeds the limit")
)

// Decompress appends the expansion of src, one whole LZ4 block, to dst and returns
// the extended slice. If the output is more than limit bytes it gives ErrLimit. It
// accepts blocks of any compressor; FORMAT.md describes the format.
//
// With an error the returned slice is dst as given. A negative limit gives
// ErrLimit. If input has several faults, which one is reported may change.
//
// Memory use follows the size of the data, so limit may be generous. The spare
// capacity of dst must not overlap src, and up to limit bytes of it may be
// overwritten, also beyond the output. Decompress is safe for concurrent use.
func Decompress(dst, src []byte, limit int) ([]byte, error) {
	return DecompressDict(dst, src, nil, limit)
}

// DecompressDict is Decompress for what was compressed with a preset dictionary, or
// after other blocks, whose output is then the dictionary. Only its last 65535 bytes
// count; an empty one is as none.
//
// A wrong or missing dictionary may go unnoticed. dict is only read. It may be the
// end of dst, but must not overlap its spare capacity.
func DecompressDict(dst, src, dict []byte, limit int) ([]byte, error) {
	out, _, err := decompress(dst, src, dict, limit, whole)
	if err != nil {
		return dst, err
	}
	return out, nil
}

// DecompressPartial is DecompressDict for the first n bytes of the output, or all
// of it if there are fewer. What follows them in src need not be valid or present.
//
// With ErrTruncated, the returned slice holds the output that src was enough for.
func DecompressPartial(dst, src, dict []byte, n int) ([]byte, error) {
	out, _, err := decompress(dst, src, dict, n, partial)
	if err != nil && err != ErrTruncated {
		return dst, err
	}
	return out, err
}

// DecompressSize is DecompressDict for a block whose expanded size is known, but not
// where it ends in src. It also returns how many bytes of src the block has.
func DecompressSize(dst, src, dict []byte, size int) ([]byte, int, error) {
	out, used, err := decompress(dst, src, dict, size, sized)
	if err != nil {
		return dst, 0, err
	}
	return out, used, nil
}

type extent int

const (
	whole   extent = iota // src is the block
	partial               // stop at the limit
	sized                 // the block ends with the literals that reach the limit
)

const (
	minMatch = 4

	// A short sequence is copied as 16 and 18 bytes, whatever its lengths are.
	fastIn  = 1 + 16 + 2
	fastOut = 16 + 18
)

func decompress(dst, src, dict []byte, limit int, extent extent) (out []byte, used int, err error) {
	if limit < 0 {
		return dst, 0, ErrLimit
	}
	if limit == 0 && extent == partial {
		return dst, 0, nil
	}
	// The cap keeps the product within 32 bits; reserve makes room for more.
	out = slices.Grow(dst, min(limit, 4*min(len(src), 1<<24)))
	start := len(dst)
	left := limit
	i := 0
	for {
		if buf := out[:len(out)+min(left, cap(out)-len(out))]; len(buf)-len(out) >= fastOut {
			n := len(out)
			n, i = decompressFast(buf, src, start, n, i)
			left -= n - len(out)
			out = buf[:n]
		}

		if i >= len(src) {
			return out, i, ErrTruncated
		}
		token := int(src[i])
		i++

		run := token >> 4
		if run == 15 {
			var ok bool
			if run, i, ok = extended(src, i, run); !ok {
				return out, i, ErrTruncated
			}
		}
		if run > left {
			if extent != partial {
				return out, i, ErrLimit
			}
			run = left
		}
		if run > len(src)-i {
			return append(out, src[i:]...), len(src), ErrTruncated
		}
		out = append(reserve(out, run), src[i:i+run]...)
		left -= run
		i += run
		if left == 0 && extent != whole || i == len(src) && extent != sized {
			return out, i, nil
		}

		if len(src)-i < 2 {
			return out, i, ErrTruncated
		}
		offset := int(binary.LittleEndian.Uint16(src[i:]))
		i += 2
		length := token & 15
		if length == 15 {
			var ok bool
			if length, i, ok = extended(src, i, length); !ok {
				return out, i, ErrTruncated
			}
		}
		length += minMatch
		before := offset - (len(out) - start) // how far into the dictionary
		if offset == 0 || before > len(dict) {
			return out, i, ErrCorrupt
		}
		if length > left {
			if extent != partial {
				return out, i, ErrLimit
			}
			length = left
		}
		left -= length
		out = reserve(out, length)
		if before > 0 {
			from := dict[len(dict)-before:]
			from = from[:min(length, before)]
			out = append(out, from...)
			length -= len(from)
		}
		for from := len(out) - offset; length > 0; {
			// If the match overlaps itself, each round doubles what can be copied.
			k := min(length, len(out)-from)
			out = append(out, out[from:from+k]...)
			length -= k
		}
		if left == 0 && extent == partial {
			return out, i, nil
		}
	}
}

// decompressFast does sequences for as long as they are short, valid and far from
// the ends of both buffers. It leaves all others, whole, to its caller.
func decompressFast(buf, src []byte, start, n, i int) (int, int) {
	for len(buf)-n >= fastOut && len(src)-i >= fastIn {
		token := int(src[i])
		run, length := token>>4, token&15
		if run == 15 || length == 15 {
			break
		}
		*(*[16]byte)(buf[n:]) = *(*[16]byte)(src[i+1:])
		at := n + run
		offset := int(binary.LittleEndian.Uint16(src[i+1+run:]))
		from := at - offset
		if offset < 8 || from < start {
			if offset == 0 || from < start {
				break
			}
			// Bytes, as the source overlaps.
			for k := range length + minMatch {
				buf[at+k] = buf[from+k]
			}
		} else {
			*(*[8]byte)(buf[at:]) = *(*[8]byte)(buf[from:])
			*(*[8]byte)(buf[at+8:]) = *(*[8]byte)(buf[from+8:])
			*(*[2]byte)(buf[at+16:]) = *(*[2]byte)(buf[from+16:])
		}
		n = at + length + minMatch
		i += 1 + run + 2
	}
	return n, i
}

// extended adds to a length the bytes at src[i:] that belong to it, and returns the
// index after them. It stops adding before it could overflow, which no length that
// fits the buffers comes near.
func extended(src []byte, i, length int) (sum, next int, ok bool) {
	for ; i < len(src); i++ {
		v := int(src[i])
		if length < math.MaxInt-1000 {
			length += v
		}
		if v != 255 {
			return length, i + 1, true
		}
	}
	return 0, i, false
}

// reserve makes room for n more bytes. It at least doubles the length, as append
// alone grows large slices by a quarter, which copies a highly compressed output
// several times.
func reserve(out []byte, n int) []byte {
	if cap(out)-len(out) >= n {
		return out
	}
	return slices.Grow(out, max(n, len(out)))
}
