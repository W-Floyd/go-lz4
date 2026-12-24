# go-lz4

LZ4 in pure Go, MIT licensed. It compresses exactly as the LZ4 library and its program
`lz4` do, in every release from r116 to v1.11.1: the same input gives the same bytes. So
data that they compressed can be stored expanded and rebuilt. It reads LZ4 from any
compressor.

Package `lz4` is for bare blocks.

```go
out := lz4.Compress(nil, block)         // LZ4_compress_default of v1.11.1
out := lz4.CompressFast(nil, block, 4)  // with an acceleration
out := lz4.CompressHC(nil, block, 9)    // LZ4 HC, levels 1 to 12
block, err := lz4.Decompress(nil, out, 1<<20) // at most 1 MB
```

The output changed often, and the fast compressor's also depends on the machine. `Version`
has the others:

```go
v := lz4.Version{Release: lz4.V1_9_4, Machine: lz4.LittleEndian32}
out := v.CompressHC(nil, block, 9)
```

Two settings that the library can be built with change its bytes, too. If they are not the
default, `Version` has them, and `lz4frame` takes them from there:

```go
v := lz4.Version{Release: lz4.V1_9_4, MemoryUsage: 12, MaxDistance: 4096} // LZ4_MEMORY_USAGE, LZ4_DISTANCE_MAX
```

They are for the compressors only. Blocks do not tell them, and are read like any other.

Releases on a line give the same bytes for one block at a time:

| | |
|---|---|
| fast | r116, r117 / r118 to r128 / r129 to r131 / v1.7.3 to v1.8.1 / v1.8.2 to v1.10.0 / v1.11.0 on |
| HC | r116 to r123 / r124 / r125 to r127 / r128 to r131 / v1.7.3, v1.7.4 / v1.7.5 / v1.8.0 / v1.8.1 / v1.8.2 / v1.8.3 to v1.9.1 / v1.9.2 to v1.9.4 / v1.10.0 / v1.11.0 on |

Package `lz4frame` is for `.lz4` files. `Program` is the command with its options, and
`Options` the library's frame functions (`LZ4F_compressFrame`, or `NewWriter` for
`LZ4F_compressUpdate` and the like).

```go
p := lz4frame.Program{Version: lz4.Version{Release: lz4.V1_9_4}, Level: 9, Linked: true}
out := p.Compress(nil, file) // lz4 -9 -BD

out := lz4frame.Options{Level: 9}.Compress(nil, data) // LZ4F_compressFrame

r := lz4frame.NewReader(f) // any frames, legacy and skippable ones too
```

`Program{Legacy: true}` is `lz4 -l`, whose files Linux kernels and RAM disks are.

## Variants

| | block | |
|---|---|---|
| Linux 4.11 and later: zram, f2fs, crypto API | `CompressLinux`, `CompressLinuxHC` | v1.7.3 |
| Linux 3.11 to 4.10 | `CompressLinuxOld`, `CompressLinuxOldHC` | r116; its HC [can damage data](lz4/SPEC-LINUX.md), which is reproduced |
| ZFS | `CompressLinuxOld` | after [the length, high byte first](lz4/SPEC-ZFS.md) |
| EROFS | `CompressDestSize`, `CompressHCDestSize` | as much input as fits in a given output |
| SquashFS, Firefox's mozLz4, databases | `Version` of the library they use | |
| lz4-java up to 1.8.0, its Java code | `Version{Release: R118}`, for HC `R116` | its native code is a release of the library |
| python-lz4's `lz4.block` | `Version.NewStream` | a stream of one block |

[OTHERS.md](lz4frame/OTHERS.md) has these and more, with their headers.

Blocks that refer to a dictionary or to earlier blocks are made by `Stream` and
`StreamHC`, and read by `DecompressDict`. The library's output depends on where in memory
the history was, so they ask for that.

```go
s := lz4.Version{}.NewStreamHC(9)
s.LoadDict(dict)
out := s.Compress(nil, block, true) // the dictionary is not directly before the block
block, err := lz4.DecompressDict(nil, out, dict, 1<<20)
```

A block does not say what made it, nor what dictionary it needs. A wrong one may go
unnoticed, so keep a checksum.

## What made it

`Search` finds what writes exactly the same bytes, by trying all that differ:

```go
recipe, err := lz4frame.Search{Limit: 1 << 30}.Find(ctx, file, size) // lz4.ErrNotFound if nothing does
again := recipe.Compress(nil, content)                              // the same file

encoders, err := lz4.Search{}.Find(ctx, lz4.Pair{Packed: packed, Plain: block}) // all that do
```

It takes frames with independent or linked blocks, and legacy ones with or without the size
that Linux appends. A `Recipe` has the header as it is, and apart from that the release,
machine, level and acceleration.

Often several releases fit. Any of them rebuilds the data, so the one given need not be the
one that made it. For frames it is always the first in the order of `lz4.Encoders`, where
older releases come first, so that later ones do not change the choice. `Encoder.Same` has
those that never differ.

Dictionaries, other build settings, `--favor-decSpeed`, and acceleration above 65 (unless
`MaxAcceleration` is higher) are not tried.

## Missing

- Releases before r116. The fast compressor of r44 to r115 has the output of r116.
- [Rarer build settings](lz4/SPEC-BUILD.md): a job size for v1.11.0's workers, and two for big-endian
  machines. Also `LZ4_DISTANCE_MAX` edited into the source of releases before v1.9.0.
- LZ4K, LZ4KD, LZ5 and Lizard, which are other formats, and Apple's compressor (`bv41`).
- Output that depends on what was in memory: v1.7.5 at levels 11 and 12, with history that is
  not directly before the block; a frame context that is used again, in v1.8.2 to v1.10.0;
  and [a few more](lz4frame/SPEC.md#accidents-of-memory).
- `LZ4_compress_HC_continue_destSize`, and buffers that overwrite their own history.

## How it was made

The LZ4 library is under the BSD 2-Clause License, and so are the copies in ZFS and, but for
some headers under GPL version 2, in Linux. The program `lz4` is under GPL version 2 or
later. The code here was written without access to their source, from descriptions of the compressors' behaviour
([fast](lz4/SPEC-FAST.md), with [dictionaries](lz4/SPEC-DICT.md) and
[a given output size](lz4/SPEC-DESTSIZE.md); HC [levels 3 to 9](lz4/SPEC-HC.md),
[1 and 2](lz4/SPEC-MID.md) and [10 to 12](lz4/SPEC-OPT.md), with
[dictionaries](lz4/SPEC-HC-DICT.md); [build settings](lz4/SPEC-BUILD.md); [Linux](lz4/SPEC-LINUX.md), [ZFS](lz4/SPEC-ZFS.md);
[frames and the program](lz4frame/SPEC.md)) and the formats ([block](lz4/FORMAT.md),
[frame](lz4frame/FORMAT.md)), and compared with the originals as black boxes. The
descriptions were a separate step before it: they come from reading the originals and from
experiment, and hold none of their text or code.

## Tests

`go test ./...` compares with sums of the originals' output, in `testdata`. To compare with
the originals, set `LZ4_ORACLES` to a directory of these programs. They read records of
`[u32le n][n bytes]` on stdin, and answer each with `[u32le m][m bytes]`, its compressed
form.

```sh
LZ4_ORACLES=/path/to/oracles go test ./lz4 -run 'CompareHC/v1.9.2-9/' -v
```

| | |
|---|---|
| `fast`, `fast-amd64`, `fast-386`, `fast-s390x` | the fast compressor on 64-bit ARM and others; arguments: release (`v1.9.4`), mode, acceleration |
| `hc`, `hc-s390x` | LZ4 HC; release, mode, level |
| `linux` | `2013`, `2017`, `zfs-old` or `zfs-new`, with `-32` for 32-bit machines; `fast` or `hc`; level |
| `frame` | `LZ4F_compressFrame`, or with `chunks=` a series of updates; release, level, options |
| `build`, `build-386`, `build-s390x` | libraries with other settings: `LZ4_MEMORY_USAGE`, `LZ4_DISTANCE_MAX` (0 is the default), `fast`, `hc` or `frame`, then the arguments of that program |
| `cli/r116` to `cli/v1.11.1` | the program `lz4` itself |

The tests show the modes and options. Programs for dictionaries get a record with it before
each input, those for chains answer with a record for each block, and those for a given
output size put the number of input bytes used, as 4 bytes, before the answer. All
comparisons take hours, so choose with `-run`. `LZ4_SEED` and `LZ4_SEEDS` are the seed and
the amount of work, by default 1000 and 1. `-update` makes `testdata` anew.
