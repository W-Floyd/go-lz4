# LZ4 in ZFS: behaviour

What an encoder must reproduce to give the same bytes as ZFS with `compression=lz4` (and `compression=on` where that means lz4). Described from reading and
experiment, not code.

## Behaviours

| behaviour | releases |
|---|---|
| r116, as in [SPEC-FAST.md](SPEC-FAST.md#r116) | all: OpenZFS 0.6.1 to the master branch of 2026; also illumos, FreeBSD 9.2 and 12.2 |

There is one behaviour. ZFS took over the library's fast compressor of late 2012 or so, whose output did not change from r44 to r117, and has kept it. Only the
decompressor was replaced, in 2.2.0, and that has no effect on what is written. The compressor was moved to another file at that time, unchanged.

There is no acceleration, no level, no HC and no dictionary.

## What is stored

A record is compressed whole, by itself. Let s be its size: 512 bytes to 16 MiB, 131072 by default for files. Metadata blocks are
compressed the same way. From 65547 bytes on it is a "large" input in the terms of SPEC-FAST.md, so the default file record is.

1. The length m of the LZ4 block, 4 bytes, **high byte first**.
2. The m bytes of the block.
3. Zeros up to the size allocated.

m gives the exact end of the block. There is no need to guess it from the zeros.

**Limit.** Compression succeeds if 4 + m <= C; otherwise the record is stored uncompressed. The LZ4 block is the
[same bytes or nothing](SPEC-FAST.md#limited-output): a limit never changes it. C is

- s - s/8 (`/` rounds down) in most releases
- in 0.6.1, that rounded down to a multiple of 512; a record for which this is 0 is not compressed
- from 2.3 on, that rounded down to a multiple of the pool's allocation unit; or 112, if it would be below the least allocation

**Rounding.** 4 + m is rounded up to the allocation unit: 512 bytes at first, since about 0.6.5 the vdevs' smallest block (4096 with `ashift=12`). If
that is not less than s, the record is stored uncompressed after all.

**Not compressed.** A record of zeros only is a hole; nothing is stored. A result of at most 112 bytes, the 4 included, can be stored inside the block pointer
if the pool has that feature. The bytes are the same.

So to repack a record: compress it, put the length before it, and pad. If the sum does not pass the limit, it is stored as it is.

ARC, L2ARC and compressed send streams hold these same bytes.

## Machines

The output is the same on all little-endian machines, 32-bit and 64-bit. What the work memory holds at the start changes nothing.

On big-endian machines the entry number is taken from the word with its first byte highest, as in [SPEC-FAST.md](SPEC-FAST.md#big-endian-machines). The
distances are low byte first. So the bytes differ from those of a little-endian machine, but any machine can read them.

Before 0.6.3 two builds took a little-endian machine for a big-endian one, and wrote data that is not valid: the programs outside the kernel on Linux (ztest and
others with ZFS built in, not the file system itself), and little-endian powerpc.

## Comparisons

| compared | machine | inputs | different |
|---|---|---|---|
| 0.6.1, master, r116 | arm64 | 16731 | 0 |
| the same | x86-64, 386, ARMv7, s390x | 5071 each | 0 |
| limited: whole or nothing, at each capacity | arm64 | 46524 | 0 |

The inputs are those of [SPEC-LINUX.md](SPEC-LINUX.md#comparisons). illumos and FreeBSD were compared by reading. What is stored around the block is
from reading, not from a pool.

## Examples

Hex; `|` separates length, sequences and padding.

| record | stored |
|---|---|
| `a*32` (not a real size) | `00 00 00 0b \| 1f 61 01 00 07 \| 50 61 61 61 61 61 \|` zeros |
| `hello` (the same) | the block alone is `50 68 65 6c 6c 6f`. It does not fit: stored uncompressed |
