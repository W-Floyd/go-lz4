// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"

	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

// Reader decompresses any number of frames, one after the other, of any kind.
//
// At the end of the last frame it gives io.EOF if the input ends there, or else
// ErrTrailing. Either way all data has been read by then. With any other error, what
// was read before is the start of the data, of which the content checksum was not
// verified.
type Reader struct {
	in     *bufio.Reader
	dict   []byte
	err    error
	frames int
	header Header
	inside bool

	size   uint64 // of the frame's output, or of all adjacent legacy frames'
	hash   xxh32.Digest
	packed bytes.Buffer
	window []byte // history and the last block
	unread int    // index in window
}

// NewReader returns a Reader that may read more from r than it needs.
func NewReader(r io.Reader) *Reader { return NewReaderDict(r, nil) }

// NewReaderDict is NewReader with a dictionary for all frames.
func NewReaderDict(r io.Reader, dict []byte) *Reader {
	return &Reader{in: bufio.NewReader(r), dict: dict[max(0, len(dict)-history):]}
}

// Header is that of the frame which the last Read was from.
func (r *Reader) Header() Header { return r.header }

func (r *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := r.fill(); err != nil {
		return 0, err
	}
	n := copy(p, r.window[r.unread:])
	r.unread += n
	return n, nil
}

// WriteTo implements io.WriterTo.
func (r *Reader) WriteTo(w io.Writer) (total int64, err error) {
	for {
		if err := r.fill(); err == io.EOF {
			return total, nil
		} else if err != nil {
			return total, err
		}
		n, err := w.Write(r.window[r.unread:])
		r.unread += n
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
}

// fill goes on until there is something unread, or an error.
func (r *Reader) fill() error {
	for r.unread == len(r.window) {
		if r.err != nil {
			return r.err
		}
		if !r.inside {
			r.err = r.begin()
		} else if r.header.Legacy {
			r.err = r.legacy()
		} else {
			r.err = r.block()
		}
	}
	return nil
}

// begin reads up to the first block of a frame.
func (r *Reader) begin() error {
	b, err := r.in.Peek(4)
	if err != nil && err != io.EOF {
		return err
	}
	if len(b) == 0 && r.frames > 0 {
		return io.EOF
	}
	if len(b) < 4 {
		if r.frames > 0 {
			return ErrTrailing
		}
		return ErrTruncated
	}
	magic := binary.LittleEndian.Uint32(b)
	switch {
	case magic == magicLegacy:
		if !r.header.Legacy {
			r.size = 0
		}
		r.header = Header{Legacy: true}
	case magic == magicFrame:
	case magic&^15 == magicSkippable:
		r.in.Discard(4)
		n, err := r.number()
		if err != nil {
			return err
		}
		if _, err := io.CopyN(io.Discard, r.in, int64(n)); err != nil {
			return truncated(err)
		}
		r.header.Legacy = false
		r.frames++
		return nil
	case r.frames > 0:
		return ErrTrailing
	default:
		return ErrFormat
	}
	r.in.Discard(4)
	r.frames++
	r.inside = true
	r.window, r.unread = r.window[:0], 0
	if magic == magicLegacy {
		return nil
	}

	r.size = 0
	r.hash.Reset()
	if b, err = r.in.Peek(1); err != nil {
		return truncated(err)
	}
	n := headerSize(b[0])
	if b, err = r.in.Peek(n); err != nil {
		return truncated(err)
	}
	if r.header, err = parseHeader(b); err != nil {
		return err
	}
	r.in.Discard(n)
	if r.header.Linked {
		r.window = append(r.window, r.dict...)
		r.unread = len(r.window)
	}
	return nil
}

func (r *Reader) block() error {
	h := r.header
	size, err := r.number()
	if err != nil {
		return err
	}
	if size == 0 {
		r.inside = false
		if h.ContentSize != 0 && h.ContentSize != r.size {
			return ErrChecksum
		}
		if h.ContentChecksum {
			return r.check(r.hash.Sum32())
		}
		return nil
	}
	most := h.BlockSize.bytes()
	n := int64(size &^ stored)
	if n > int64(most) {
		return ErrCorrupt
	}
	data, err := r.data(n)
	if err != nil {
		return err
	}
	if h.BlockChecksum {
		if err := r.check(xxh32.Sum(data)); err != nil {
			return err
		}
	}
	keep, dict := 0, r.dict
	if h.Linked {
		keep = min(len(r.window), history)
	}
	r.window = r.window[:copy(r.window, r.window[len(r.window)-keep:])]
	r.unread = keep
	if h.Linked {
		dict = r.window
	}
	if size&stored != 0 {
		r.window = append(r.window, data...)
	} else if r.window, err = lz4.DecompressDict(r.window, data, dict, most); err != nil {
		return ErrCorrupt
	}
	r.size += uint64(len(r.window) - keep)
	if h.ContentChecksum {
		r.hash.Write(r.window[keep:])
	}
	return nil
}

func (r *Reader) legacy() error {
	b, err := r.in.Peek(5)
	if err != nil && err != io.EOF {
		return err
	}
	if len(b) == 0 {
		return io.EOF
	}
	if len(b) < 4 {
		return ErrTrailing
	}
	size := binary.LittleEndian.Uint32(b)
	if len(b) == 4 && size == uint32(r.size) && size != 0 {
		return io.EOF // the size that Linux appends
	}
	if size == 0 {
		return ErrTrailing
	}
	if size > legacyBound {
		r.inside = false // begin knows if this is another frame
		return nil
	}
	r.in.Discard(4)
	data, err := r.data(int64(size))
	if err != nil {
		return err
	}
	r.unread = 0
	if r.window, err = lz4.Decompress(r.window[:0], data, legacyBlock); err != nil {
		return ErrCorrupt
	}
	r.size += uint64(len(r.window))
	return nil
}

func truncated(err error) error {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return ErrTruncated
	}
	return err
}

func (r *Reader) number() (uint32, error) {
	var b [4]byte
	if _, err := io.ReadFull(r.in, b[:]); err != nil {
		return 0, truncated(err)
	}
	return binary.LittleEndian.Uint32(b[:]), nil
}

func (r *Reader) check(want uint32) error {
	sum, err := r.number()
	if err == nil && sum != want {
		err = ErrChecksum
	}
	return err
}

// data reads n bytes, which are valid up to the next call. It needs no more memory
// than there is input.
func (r *Reader) data(n int64) ([]byte, error) {
	r.packed.Reset()
	if _, err := io.CopyN(&r.packed, r.in, n); err != nil {
		return nil, truncated(err)
	}
	return r.packed.Bytes(), nil
}

// Decompress appends the expansion of all frames in src, at most limit bytes, to dst
// and returns the extended slice. With ErrTrailing, that has the complete output, and
// with any other error the output before it.
func Decompress(dst, src []byte, limit int) ([]byte, error) {
	r := NewReader(bytes.NewReader(src))
	for {
		if err := r.fill(); err == io.EOF {
			return dst, nil
		} else if err != nil {
			return dst, err
		}
		b := r.window[r.unread:]
		r.unread = len(r.window)
		if len(b) > limit {
			return append(dst, b[:max(limit, 0)]...), ErrLimit
		}
		dst = append(dst, b...)
		limit -= len(b)
	}
}
