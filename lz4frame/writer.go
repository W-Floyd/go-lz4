// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4frame

import (
	"errors"
	"io"

	"github.com/W-Floyd/go-lz4/internal/xxh32"
	"github.com/W-Floyd/go-lz4/lz4"
)

// Options are the preferences of the LZ4 library's frame functions, which r123 added.
// The zero value has its defaults: the latest release, 64 KB blocks that refer to those
// before them, no checksums, and the fast compressor.
//
// What the release did not have yet is ignored: ContentSize before r128, and
// BlockChecksum, DictID and Dict before v1.8.0.
type Options struct {
	Version lz4.Version

	// Level is that of LZ4 HC from 3 on, and from v1.10.0 on also 2. Others are the
	// fast compressor, negative ones with more acceleration from v1.8.0 on.
	Level int

	BlockSize       BlockSize // 0 is Block64K
	Independent     bool      // blocks do not refer to those before them
	BlockChecksum   bool
	ContentChecksum bool

	// ContentSize is written if it is not 0. Compress takes any other value as the
	// length of its input.
	ContentSize uint64

	// DictID is written if it is not 0.
	DictID uint32

	// Dict is a prepared dictionary (LZ4F_createCDict). The Reader must have it too.
	Dict []byte
	// RawDict says that Dict is one for LZ4F_compressBegin_usingDict, which v1.10.0
	// added. In that release it had no use for independent blocks.
	RawDict bool

	// FavorDecompressionSpeed matters to levels 10 and up, from v1.8.2 on.
	FavorDecompressionSpeed bool

	// Workers is for any nbWorkers but 0, from v1.11.0 on.
	Workers bool

	// These matter to a Writer only. AutoFlush writes all input at once, as a short
	// block if need be. StableSource says that all input lies in one piece in memory.
	AutoFlush    bool
	StableSource bool
}

// Compress appends to dst the frame that LZ4F_compressFrame makes of src: the block size
// is the smallest that holds all of src, if one no larger than asked does, and a single
// block is independent.
//
// The spare capacity of dst must not overlap src.
func (o Options) Compress(dst, src []byte) []byte {
	o.RawDict = false
	return newEncoder(o).frame(dst, src)
}

// Writer makes a frame like LZ4F_compressBegin, LZ4F_compressUpdate for each Write, and
// LZ4F_compressEnd. The output depends on how the input is divided among the calls of
// Write, unless blocks are independent and AutoFlush is off.
type Writer struct {
	w      io.Writer
	e      *encoder
	err    error
	out    []byte
	buf    []byte // input that is not in a block yet
	size   uint64
	hash   xxh32.Digest
	closed bool

	direct bool // the last block was not from buf
	stored bool // the last Write was WriteStored

	// With workers, buf is a job.
	workers bool
	jobs    int
	before  []byte // the last input before buf
}

// NewWriter returns a Writer. The caller must Close it, which does not close w.
func (o Options) NewWriter(w io.Writer) *Writer {
	e := newEncoder(o)
	if e.release == lz4.R123 && o.AutoFlush && o.BlockSize > Block64K {
		e.StableSource = false
	}
	z := &Writer{w: w, e: e, out: e.header.append(nil)}
	z.workers = o.Workers && e.release >= lz4.V1_11_0 && e.header.Linked
	z.hash.Reset()
	return z
}

var (
	errClosed = errors.New("lz4frame: write to a closed Writer")
	errSize   = errors.New("lz4frame: the content size is not that of the input")
)

func (z *Writer) begin(p []byte, stored bool) bool {
	if z.closed && z.err == nil {
		z.err = errClosed
	}
	if z.err != nil {
		return false
	}
	if z.stored != stored {
		z.flush()
		z.stored = stored
		if stored && z.e.header.Linked {
			z.e.reset(false)
			z.jobs++
		}
	}
	z.size += uint64(len(p))
	if z.e.header.ContentChecksum {
		z.hash.Write(p)
	}
	return true
}

func (z *Writer) write() error {
	if z.err == nil && len(z.out) > 0 {
		_, z.err = z.w.Write(z.out)
		z.out = z.out[:0]
	}
	return z.err
}

func (z *Writer) Write(p []byte) (int, error) {
	if z.begin(p, false) {
		if z.workers {
			z.updateJob(p)
		} else {
			z.update(p)
		}
	}
	if err := z.write(); err != nil {
		return 0, err
	}
	return len(p), nil
}

// WriteStored is LZ4F_uncompressedUpdate, which v1.9.4 added: it writes blocks that are
// not compressed. In linked frames the output is like that of v1.11.0 in all releases,
// as v1.10.0 makes frames that cannot be read.
func (z *Writer) WriteStored(p []byte) (int, error) {
	if z.begin(p, true) {
		size := z.e.header.BlockSize.bytes()
		if z.workers {
			size = z.e.header.job()
		}
		for rest := p; len(rest) > 0; {
			n := min(size-len(z.buf), len(rest))
			z.buf = append(z.buf, rest[:n]...)
			rest = rest[n:]
			if len(z.buf) == size || z.e.AutoFlush && len(rest) == 0 {
				z.flush()
			}
		}
	}
	if err := z.write(); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (z *Writer) update(p []byte) {
	e := z.e
	size := e.header.BlockSize.bytes()
	if len(z.buf) > 0 {
		n := min(size-len(z.buf), len(p))
		z.buf = append(z.buf, p[:n]...)
		p = p[n:]
		if len(z.buf) == size {
			z.flush()
		}
	} else if e.AutoFlush && !e.StableSource && e.release >= lz4.V1_11_0 && len(p) < history {
		z.buf = append(z.buf, p...)
		z.flush()
		return
	}
	apart := true
	for len(p) >= size || e.AutoFlush && len(p) > 0 {
		n := min(size, len(p))
		z.out = e.block(z.out, p[:n], apart && !(e.StableSource && z.direct))
		p = p[n:]
		apart = false
		z.direct = true
	}
	if !apart && e.header.Linked && !e.StableSource {
		e.save()
	}
	z.buf = append(z.buf, p...)
}

// updateJob is update with workers.
func (z *Writer) updateJob(p []byte) {
	for len(p) > 0 {
		n := min(z.e.header.job()-len(z.buf), len(p))
		z.buf = append(z.buf, p[:n]...)
		p = p[n:]
		if len(z.buf) == z.e.header.job() || z.e.AutoFlush && len(p) == 0 {
			z.flush()
		}
	}
}

// flush makes a block or a job of buf.
func (z *Writer) flush() {
	if len(z.buf) == 0 {
		return
	}
	e := z.e
	switch size := e.header.BlockSize.bytes(); {
	case z.stored:
		for rest := z.buf; len(rest) > 0; {
			n := min(size, len(rest))
			z.out = e.store(z.out, rest[:n])
			rest = rest[n:]
		}
	case z.workers:
		if z.jobs > 0 {
			e.job(z.before)
		}
		z.out = e.blocks(z.out, z.buf)
	default:
		z.out = e.block(z.out, z.buf, e.StableSource && z.direct)
	}
	if z.workers {
		z.jobs++
		z.before = append(z.before, z.buf[max(0, len(z.buf)-history):]...)
		z.before = z.before[max(0, len(z.before)-history):]
	}
	z.direct = false
	z.buf = z.buf[:0]
}

// Flush writes all input so far, the last of it as a short block, like LZ4F_flush.
func (z *Writer) Flush() error {
	if z.begin(nil, z.stored) {
		z.flush()
	}
	return z.write()
}

// Close writes the rest of the frame.
func (z *Writer) Close() error {
	if z.closed || z.err != nil {
		return z.err
	}
	z.flush()
	z.closed = true
	z.out = z.e.header.end(z.out, z.hash.Sum32())
	if z.write() == nil && z.e.header.ContentSize != 0 && z.e.header.ContentSize != z.size {
		z.err = errSize
	}
	return z.err
}
