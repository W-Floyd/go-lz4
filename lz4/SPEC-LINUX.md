# LZ4 in the Linux kernel: behaviour

What an encoder must reproduce to give the same bytes as the Linux kernel's LZ4 compressors, fast ("lz4") and HC
("lz4hc"). Described from reading and experiment, not code. The kernel has copies of the LZ4 library's compressors, and with
one exception they give the library's bytes. So this document names the release they equal, describes the exception, and says
who in the kernel, and which tools beside it, use what. ZFS is in [SPEC-ZFS.md](SPEC-ZFS.md).

n is the input length, b[i] its bytes. Distances count back from the current position, 1 being the previous byte.

## Behaviours

| kernels | mode | the same as |
|---|---|---|
| 3.11 to 4.10 | fast | r116, [SPEC-FAST.md](SPEC-FAST.md#r116) |
| 3.11 to 4.10 | HC | r116 at level 9, [SPEC-HC.md](SPEC-HC.md#r116), **but for a [fault](#the-fault-of-311-to-410-hc)** |
| 4.11 on (checked to 6.18 and the master branch of 2026) | fast, any acceleration | v1.7.3, [SPEC-FAST.md](SPEC-FAST.md) |
| 4.11 on | HC, any level | v1.7.3, [SPEC-HC.md](SPEC-HC.md#v173) |
| 4.11 on | given output size | v1.7.3, [SPEC-DESTSIZE.md](SPEC-DESTSIZE.md) |
| 4.11 on | dictionary, chained blocks | v1.7.3, SPEC-DICT.md and [SPEC-HC-DICT.md](SPEC-HC-DICT.md) |

The names 2013 and 2017 are used below for the two generations, after the years of the code.

**2013** has no acceleration, no levels (HC always looks at 256 candidates), no output limit and no dictionary. The caller
must provide n + n/255 + 16 bytes. The code did not change from 3.11 to 4.10.

**2017** came with 4.11. The later changes to it (an exported reset function, other names, another way to copy memory, the largest distance as a
setting that is still 65535) do not change the output. Newer library releases have not been taken over.

- Acceleration below 1 counts as 1. There is no upper limit.
- HC levels: below 1 is 9, above 16 is 16; otherwise 2^(level - 1) candidates. All levels are hash chain: 10 to 12 are not
  the optimal parsing that the library has today.
- With an output limit the result is the same bytes if they fit exactly, otherwise 0. Never anything else.
- n over 2113929216 gives 0.

These library releases give the same bytes as the 2017 generation:

| mode | releases |
|---|---|
| fast, any acceleration | v1.7.3 to v1.8.1.2 |
| HC 3 to 7 (also 2) | v1.7.3 to v1.8.1.2 |
| HC 1, 8, 9 (also 0 and below) | v1.7.3 to v1.8.0 |
| HC 10 to 16 | v1.7.3 to v1.7.4.2 |

### Which one is it?

| tree | generation |
|---|---|
| mainline 3.11 to 4.10 | 2013 |
| stable 3.11 to 4.9, to their last releases (4.4.302, 4.9.337) | 2013, never replaced |
| mainline 4.11 on; stable 4.14 on | 2017 |
| Android common, 5.4 on | 2017, same as mainline |
| 14 vendor trees for phones, 3.4 to 4.9 | 2013, unchanged. In 3.4 it is a backport |
| Google's msm-4.9 | 2017, a backport. The old functions remain and mean acceleration 1 and level 9 |
| vendor trees with 4.14 and 4.19 | 2017 |

So below 4.11 the version number does not settle it for a vendor kernel: try both.

## The fault of 3.11 to 4.10 HC

The 2013 HC is r116 at level 9 in everything, except that it can count the length of a match wrongly near the end of the
input. On a 64-bit machine the length can be **too long, and then the block does not decompress to the input**. On a 32-bit machine it can only be too
short, which costs bytes but loses nothing.

It concerns the *forward length* k in the search S(p, f, L) of [SPEC-HC.md](SPEC-HC.md#search), and only in searches with a floor
f < p: the second and third ones of steps 1 and 2. The outer search counts right.

Let d be the candidate's distance and R = n - 5, where a match must end at the latest.

**A condition first.** A candidate is considered only if b[f + L] = b[f + L - d], L being the length of the best so far. With right
lengths this never excludes anything that would win. With wrong ones it can, so it must be tested. A candidate excluded this way counts towards N as usual.

**Counting.** The first four bytes at p are known to be equal. From p + 4 on compare whole groups of 8 bytes (32-bit machines: 4), as long as
a whole group fits before R. If a group differs, k is right: it ends at the first difference. If all are equal, or there is no whole
group, let r be the number of bytes left before R, 0..7 (32-bit: 0..3). Let x = R - r, and y = x - d.

64-bit:

1. If r >= 4 and the four bytes at x equal those at y, add 4 to both.
2. Add 2 to x, **whatever the bytes are, and not to y**.
3. If x <= R - 2 and the two bytes at x equal those at y, add 2 to y (not to x).
4. If x <= R - 1 and b[x] = b[y], add 1 to x.

32-bit:

1. If r >= 2 and the two bytes at x equal those at y, add 2 to y (not to x).
2. If r >= 1 and b[x] = b[y], add 1 to x.

Then k = x - p. All else is as in r116: the extension backwards, "longer than L" replaces, the selection, the margin M = n - 13.

### What comes of it

- 64-bit: a match can end up to 2 past R, at n - 3. In blocks that decode wrongly, 1 to 3 bytes are wrong, all from n - 12 to n - 4; the
  size is right. The last run can have only 3 or 4 bytes, which no other LZ4 encoder does. A decoder that insists on 5 must not be used.
- A match need not start near the end to have the fault. It is enough that the equal bytes reach the last groups.
- 32-bit: always decodes; the end differs from r116's.
- A block with wrong bytes can still be recognized: compress what it decodes to. In 317 of 431 such blocks that gave the same block again.

How often, for 1000 synthetic blocks of 4096 bytes of each kind, on 64-bit: 0 wrong for zeros, for random bytes and for
periodic data; 142 to 145 wrong for kinds with many matches up to the end (few symbols, text-like, mixtures with four symbols). The bytes differ between
64-bit and 32-bit in up to 240 of 1000.

The fault is in every kernel with the 2013 generation, stable ones included. 4.11 ended it by replacing the code.

## Machines

| machine | 2013 fast | 2013 HC | 2017 fast | 2017 HC |
|---|---|---|---|---|
| 64-bit x86, 64-bit ARM | r116 | r116, fault in the 64-bit form | v1.7.3 | v1.7.3 |
| 32-bit x86, 32-bit ARM | r116, the same bytes as 64-bit | r116, fault in the 32-bit form | v1.7.3 [for 32-bit](SPEC-FAST.md#32-bit-machines) | the same as 64-bit |
| big-endian | r116 [for big-endian](SPEC-FAST.md#big-endian-machines), and see below | r116 for big-endian, with the fault by word size | v1.7.3 for big-endian | v1.7.3 for big-endian |

- 2017 fast on 32-bit uses the four-byte entry number at every size. So the difference from 64-bit shows for n >= 65547 only, and
  pages and small clusters are the same everywhere with little-endian byte order.
- The kernel's 64-bit ARM is like x86. The peculiarity of the library's [r118 to r124 on that machine](SPEC-FAST.md#64-bit-arm-r118-to-r124) is not in any kernel.
- The kernel setting for efficient unaligned access changes nothing on little-endian machines.
- What the caller's work memory holds at the start changes nothing, nor do addresses.

**Big-endian, 2013: distances.** They were written high byte first, so the block is not LZ4:

- 3.11 to 4.6: on all big-endian machines, while the kernel's own decompressor read them low byte first. It could not read its own
  output. The correction was also put into stable 3.16, 3.18, 4.1 and 4.4.
- 4.7 to 4.10, and those stable releases: low byte first, as it should be, on machines without efficient unaligned access. On those with it
  (powerpc, s390) still high byte first, but now the decompressor does the same. So such a system can read its own data and nothing else can.
- 2017: always low byte first.

## Who uses what

"2013" and "2017" below follow the kernel's version. Levels and block sizes decide the bytes, so they are what an unpacker that wants to repack must know.

### Kernel

| user | since | compressor | input |
|---|---|---|---|
| crypto API `lz4` | 3.11 | fast, acceleration 1 | the caller's |
| crypto API `lz4hc` | 3.11 | HC 9 (2013: with the fault) | the caller's |
| zram `lz4` | 3.15 | fast; acceleration 1, to be chosen since 6.12 | one page, by itself |
| zram `lz4hc` | 4.8 | HC 9; level to be chosen since 6.12 | one page |
| zswap, hibernation (6.9 on) | | by the crypto API | one page; hibernation several |
| f2fs `lz4` | 5.6 | fast, acceleration 1 | a cluster |
| f2fs `lz4:3` to `lz4:16` | 5.12 | HC at that level | a cluster |
| pstore | 4.8 to 6.5 | fast 1; `lz4hc`: HC 9 | a piece of the log |
| dm-vdo | 6.9 | fast, acceleration 1 | 4096 bytes |
| bcachefs | 6.7 to 6.17 | below level 3 fast, for a given output size; from 3 on HC at that level | an extent |
| gud (USB display) | 5.13 | fast, acceleration 1 | a frame or part of one |

Not at all: btrfs and ubifs, which have no LZ4. squashfs and erofs in the kernel only decompress.

- **zram.** The page is usually 4096 bytes. A page of one repeated word is not compressed, and one that does not shrink enough is stored as
  it is. Since 6.12 there can be a dictionary (its last 65536 bytes count), which is an external history, the same for each page.
  Kernels 3.15 to 4.7 called the fast compressor directly, later ones through the crypto API, 6.12 on directly again. The bytes do not change by that.
- **f2fs.** A cluster is 4 to 256 pages, 4 by default (16384 bytes). The output limit is the cluster less one page less 24 bytes of header; if
  the block does not fit, the cluster is stored as it is. The header holds the length of the block, and zeros fill up the last page.
- **dm-vdo and gud** limit the output too, gud to the input's length.
- **bcachefs**, if not all fits, takes less input, rounded down to its block size, and compresses that again. Bytes of this were not compared.

### squashfs (mksquashfs)

It uses the LZ4 library of the build machine, not the kernel. **So the bytes depend on the library's release**, not on squashfs-tools alone.

- Each block is compressed by itself: 131072 bytes by default, 4096 to 1048576; also the fragment blocks, and the metadata in pieces of 8192.
  The output limit is the block size. If it does not fit or does not shrink, the block is stored as it is.
- Default: fast, acceleration 1.
- `-Xhc`: with squashfs-tools 4.4 to 4.7.5 and a library from 1.7 on, **level 12**. With an older library or older squashfs-tools (to 4.3), the
  library's HC default, which is [level 0](SPEC-HC.md#levels).
- The git version of March 2026, after 4.7.5, has `-Xacceleration` (1 to 65537) and `-Xcompression-level` (1 to 12), and records them in the
  image. The HC default stays 12, or 9 with an old library. Images made before only say whether HC was used.
- squashfs-tools-ng: the same, fast 1 or level 12.

Level 12 is hash chain up to v1.7.4.2 and optimal parsing afterwards, with changes in several releases ([SPEC-OPT.md](SPEC-OPT.md)). So an `-Xhc` image needs the
release guessed, among many; a default one only the few behaviours of [SPEC-FAST.md](SPEC-FAST.md).

### erofs (mkfs.erofs)

Also uses the library of the build machine.

- `lz4`: the library's compressor for a **given output size** ([SPEC-DESTSIZE.md](SPEC-DESTSIZE.md)): the output is one physical cluster, one 4096-byte block by
  default, more with `-C`. The input is as much as fits into it.
- `lz4hc`: the same with HC, level 9 by default, up to 12 (`-zlz4hc,12`).
- The end of a file can be compressed twice, the second time for a size that is a whole number of blocks. What saves too little is stored as it is.

### Kernel images

- `Image.lz4`, `vmlinux.bin.lz4` and `CONFIG_KERNEL_LZ4` are made by the lz4 program of the build machine, as a legacy frame: blocks of 8 MiB, each
  compressed by itself with HC at **level 9**. The command line was `lz4c -l -c1` up to 6.12, where 1 means HC, and is `lz4 -l -9`
  from 6.13 on. The bytes depend on the program's release.
- After the frame come 4 bytes with the uncompressed size, low byte first, where the image unpacks itself. Images for a boot loader and
  initramfs archives also had them up to about 5.16, and have not since.

## Comparisons

Every comparison is of whole outputs, on synthetic data of 11 kinds: all sizes 0 to 300 and selected ones up to 3 MB. The large set is 16731
inputs, the small set 5071 (143 below 13 bytes, 4807 up to 65546, 121 above).

| compared | machine | inputs | different |
|---|---|---|---|
| 2013 fast, r116 | arm64 | 16731 | 0 |
| | x86-64, 386, ARMv7 | 5071 each | 0 |
| 2017 of 4.11, that of 6.18, v1.7.3 and v1.7.4.2: fast 1 and 17, given size, HC 3, 9, 12 | arm64 | 16731 each | 0 |
| the same three: fast 0, 7, 65537, -5; HC -1 to 14; limited; with dictionary, fast 1 and 5, HC 3, 9, 12 | arm64 | 5071 each | 0 |
| the same three: fast 1 and 7, limited, given size, HC 3 and 9, dictionary fast and HC 9 | x86-64, 386, ARMv7, s390x | 5071 each | 0 |
| 2017 limited, fast and HC: whole or nothing, at each capacity | arm64 | 46524 each | 0 |
| 2013 HC with the fault mended, r90 and r110 | arm64 | 16731 | 0 |
| 2013 HC as it is, r116 level 9 | 64-bit | 5071 | 199 |
| | 32-bit | 5071 | 45 |

The other kernel releases were compared by reading, or built (5.0, 5.10, 6.12). Big-endian for 32-bit machines, and the kernel's use of
the high byte first on powerpc, are from reading alone. The sizes and levels under "Who uses what" are from the callers' source, not from images.

## Examples

Hex; `|` separates sequences.

| input | mode | output |
|---|---|---|
| empty | all | `00` |
| `hello` | all | `50 68 65 6c 6c 6f` |
| `a*32` | all | `1f 61 01 00 07 \| 50 61 61 61 61 61` |
| `a*32` | 2017, output size 12 | `b0 61 61 61 61 61 61 61 61 61 61 61`, 11 bytes consumed |

The fault, 2013 HC:

| input | machine | output | decodes to |
|---|---|---|---|
| `abcdcdeabcdeabcdeefghxyz` | 64-bit | `96 61 62 63 64 63 64 65 61 62 05 00 \| 50 67 68 78 79 7a` | `abcdcdeabcdeabcdeabghxyz`: wrong |
| | 32-bit | `94 61 62 63 64 63 64 65 61 62 05 00 \| 70 65 66 67 68 78 79 7a` | the input |
| `abcd2cdeabcdeabcdefbcdbcd` | 64-bit | `a6 61 62 63 64 32 63 64 65 61 62 05 00 \| 50 63 64 62 63 64` | `abcd2cdeabcdeabcdeabcdbcd`: wrong |
| | 32-bit | `a4 61 62 63 64 32 63 64 65 61 62 05 00 \| 70 66 62 63 64 62 63 64` | the input |
| `abcdcdefabcdefabcdefcdeyz` | 64-bit | `a6 61 62 63 64 63 64 65 66 61 62 06 00 \| 50 63 64 65 79 7a` | the input |
| | 32-bit | `a4 61 62 63 64 63 64 65 66 61 62 06 00 \| 70 65 66 63 64 65 79 7a` | the input |
| `cdeabcdabcdeabcdbcdvwxyz` | 64-bit | `92 63 64 65 61 62 63 64 61 62 09 00 \| 90 64 62 63 64 76 77 78 79 7a` | the input |
| | 32-bit | `93 63 64 65 61 62 63 64 61 62 09 00 \| 80 62 63 64 76 77 78 79 7a` | the input |
