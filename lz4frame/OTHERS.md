# Other LZ4 framings and varieties

A survey: where LZ4 data is found outside the frames of [FORMAT.md](FORMAT.md), how it is laid out, which compressor made the block, and which so-called LZ4 is another
format. Written in December 2026 from public sources and some experiments; no text or code of others is in it.

"Fast" and "HC" with a release are the behaviours of [SPEC-FAST.md](../lz4/SPEC-FAST.md) and [SPEC-HC.md](../lz4/SPEC-HC.md). "Its library's" means: whatever liblz4 the program was
built or linked with, so the release must be guessed. LE and BE are little- and big-endian, u32 a number of 4 bytes.

How sure a fact is:

- **T**: tried here, against the original program
- **R**: read in the project's current source or specification
- **P**: published by others, not checked
- **M**: from general knowledge, not checked

## Summary, by how likely it is to be met

In firmware, file systems and application files, most likely first. The order is a judgement, not a measurement.

| | where | block format | compressor |
|---|---|---|---|
| 1 | [LZ4 frame](FORMAT.md) files, Samsung firmware, package and database files | LZ4 | liblz4 |
| 2 | [legacy frame](FORMAT.md#legacy-frame): Linux kernels and RAM disks, Android boot images | LZ4 | liblz4, HC 9 or 12 mostly |
| 3 | [EROFS](#erofs): Android system images | LZ4 | liblz4 HC, given output size |
| 4 | [SquashFS](#squashfs) | LZ4 | liblz4 |
| 5 | [Unity](#unity) asset bundles | LZ4; some games' own | liblz4, probably |
| 6 | [mozLz4](#mozlz4): Firefox profiles | LZ4 | liblz4 fast |
| 7 | [ZFS](#zfs) | LZ4 | own copy = fast r116 |
| 8 | [LZ4Block](#lz4-java) and lz4-java elsewhere: Minecraft, Kafka, Cassandra, Spark | LZ4 | liblz4, or Java = r118 / r116 |
| 9 | [bv41](#apple): macOS and iOS | LZ4 | Apple's own |
| 10 | [Nintendo Switch](#nintendo-switch) executables | LZ4 | not known |
| 11 | [f2fs, zram](#in-the-linux-kernel) and others in the kernel | LZ4 | the kernel's = v1.7.3 |
| 12 | [size and block](#size-and-block): databases, Python, Rust, systemd | LZ4 | liblz4, or ports |
| 13 | [Hadoop, Parquet](#hadoop-and-parquet) | LZ4 | liblz4 or lz4-java |
| 14 | [ClickHouse](#clickhouse), [HDF5](#hdf5) | LZ4 | liblz4; ClickHouse now its own |
| 15 | [LZ4K, LZ4KD](#lz4k-and-relatives): zram of Huawei, Oppo and others | **not LZ4** | own; never in files |
| 16 | [LZ5, Lizard](#lz5-and-lizard) | **not LZ4** | own |

For byte-exact repacking, the compressors to have are liblz4's, by release. Two of the most used copies need nothing more: ZFS is r116, and **lz4-java's
pure Java code gives the bytes of old liblz4 releases** ([below](#lz4-java)).

## Files

### mozLz4

Firefox: `*.jsonlz4`, `*.baklz4`, `search.json.mozlz4`, `addonStartup.json.lz4`. R, T

| | bytes |
|---|---|
| `6D 6F 7A 4C 7A 34 30 00` ("mozLz40", 0) | 8 |
| expanded size, LE | 4 |
| one LZ4 block to the end | |

If the size is 0 nothing follows. Compressor: fast, default acceleration, of the liblz4 in Firefox's source at the time (v1.11.0 in December 2026). So one block compressed by itself.

The `lz4` program reads these files from v1.11.0 on. Example: `6D 6F 7A 4C 7A 34 30 00 0D 00 00 00 13 61 01 00 50 62 63 64 65 66` is `aaaaaaaabcdef`.

### Samsung

Images in Odin packages, such as `boot.img.lz4`, are LZ4 frames. Files that Odin takes are made with `lz4 -B6 --content-size`; the header begins `04 22 4D 18 6C 60`, that is 1 MB
blocks, independent, content size and content checksum. Without the size Odin refuses them. P. The release and level Samsung uses are not known.

### Unity

UnityFS bundles hold a table of blocks; for each: expanded size u32, compressed size u32, flags u16, all BE. The low 6 bits of the flags: 0 stored, 1 LZMA, 2 LZ4, 3 LZ4HC, 4 LZHAM (another
algorithm). P. The table itself is compressed by one of these, as the low 6 bits of the header's flags say. Each block is a bare LZ4 block, independent, of 128 KB expanded except the last (the size is documented by Unity). P

Which liblz4, and which HC level, is not published. Trying releases against a block will tell.

Some games change it: Arknights swaps the two halves of the token and writes the offset high byte first (P); others go by the names of LZ4Inv (Endfield), Lz4Mr0k, Lz4Lit4 (P, details not checked).
After undoing the swap, a block is LZ4.

### Nintendo Switch

NSO executables ("NSO0"): up to three segments (code, read-only data, data), each a bare LZ4 block. The u32 at offset C of the header has flags: bits 0, 1, 2 say which segment is compressed; bit 7 (since
firmware 22) that it is not LZ4 but ZBIC, which is based on zstd. Expanded sizes are the u32 at 18, 28, 38, compressed ones at 60, 64, 68, file offsets at 10, 20, 30 (all hex, LE). SHA-256 of the expanded segments at A0, C0, E0. P
The compressor is not known.

### Apple

`COMPRESSION_LZ4` of libcompression, also in files of the unified log and Spotlight. T, on macOS 27

A series of blocks:

| magic | then |
|---|---|
| `62 76 34 31` "bv41" | expanded size u32 LE, compressed size u32 LE, an LZ4 block |
| `62 76 34 2D` "bv4-" | size u32 LE, that many stored bytes. (**One** size: Apple's page shows two) |
| `62 76 34 24` "bv4$" | nothing: end |

- The encoder makes blocks of 64 KB. **They are linked**: a block refers to up to 64 KB of the output before.
- `abc` gives `62 76 34 2D 03 00 00 00 61 62 63 62 76 34 24`. Nothing gives `62 76 34 24`.
- `COMPRESSION_LZ4_RAW` is one bare LZ4 block.

The blocks are LZ4, but not from any liblz4: compared with all releases, fast and HC levels 1 to 12, on 8 inputs of 13 to 100000 bytes, only the one of 13 bytes was the same. The most visible sign: **a block ends in 120 or more
literals**, and inputs of 50 bytes are not compressed. The algorithm is Apple's own and is not described here.

### Hadoop and Parquet

Hadoop's block codec, `.lz4` files of Hadoop, HBase, and the old "LZ4" codec of Parquet. R. All numbers BE:

| | bytes |
|---|---|
| expanded size of a unit | 4 |
| one or more: compressed size | 4 |
| ... an LZ4 block | |

and again to the end. A unit is finished when its blocks have given its expanded size. There is no magic: Hadoop's `.lz4` files are **not** LZ4 frames. The size of a unit comes from the buffer, 256 KB by default (M), minus the possible
growth. Compressor: earlier the native liblz4 (M); now lz4-java, fast or HC.

Parquet's "LZ4" was meant to be so, but some writers left the framing out, and some readers try both. Its successor "LZ4_RAW" is one bare block for a page. R

### ClickHouse

Blocks in column files and on the network. R

| | bytes |
|---|---|
| CityHash128 (version 1.0.2, M) of the rest | 16 |
| 82 for LZ4 | 1 |
| compressed size + 9, LE | 4 |
| expanded size, LE | 4 |
| an LZ4 block | |

Compressor: fast of liblz4, or HC. A change of December 2026 brings its own, with other bytes; a setting returns to the library's.

### HDF5

Filter 32004. R. BE: expanded size 8, block size 4; then for each block its compressed size 4 and the data. If that size equals the expanded one, the block is stored. Default block size 1 GB (M). Compressor: its
library's, fast.

### LZ4 frames elsewhere

Ordinary frames, by liblz4 unless said otherwise:

| | |
|---|---|
| ROS bags (`compression=lz4`) | frames, by a writer of its own with liblz4's fast compressor. R |
| coreboot (CBFS) | `LZ4F_compressFrame` at level 20, which is 12; 4 MB, independent, no checksums. The bytes of a small image are one block. R |
| U-Boot | reads frames, only independent ones. R |
| systemd | journal: [size and block](#size-and-block); core dumps: frames with code 5, linked, by `LZ4F_compressUpdate`. R |
| Arrow | frames. R |

## lz4-java

Two makers of blocks: the native library, through JNI, and Java code in two forms ("safe", "unsafe"), which give the same bytes. `fastestInstance`, which almost everything uses, takes
the native one where there is a binary for the platform.

T, version 1.8.0, all three:

| | fast | HC, levels 1 to 17 |
|---|---|---|
| Java, both forms | **r118** behaviour: as r125 to r128 (r118 on, off 64-bit ARM); 570 of 570 inputs | **r116** behaviour, r116 to r123; 450 of 450 inputs at each of 8 levels |
| native | v1.9.3 | v1.9.3 |

The native part by version (from its change log): 1.2.0 r100, 1.3.0 r123, 1.5.0 v1.8.3 (32-bit x86 and Windows still r123; Windows v1.8.3 from 1.5.1), 1.6.0 v1.9.1, 1.7.0 v1.9.2, 1.8.0 v1.9.3. The project goes on as `at.yawk.lz4`: 1.9.0
v1.10.0, 1.13.0 v1.11.0. **Its 1.14.0 changed some of the Java code to match the native one**, so the table does not hold from there on.

The default HC level is 9. A level of 0 is not the fast compressor; that is another object.

### LZ4Block

`LZ4BlockOutputStream`. T, R. It has nothing to do with LZ4 frames. A series of:

| | bytes |
|---|---|
| `4C 5A 34 42 6C 6F 63 6B` "LZ4Block" | 8 |
| high half: 1 stored, 2 LZ4; low half: L | 1 |
| compressed size, LE | 4 |
| expanded size, LE | 4 |
| check, LE | 4 |
| data | |

- The block size, 64 bytes to 32 MB, is at most 2^(10 + L); L is the smallest that will do, from 0. The default is 64 KB, L = 6.
- Blocks are independent. All have the full size but the last, and those before a flush, if asked to flush so.
- A block is stored if it does not get smaller (compressed size >= expanded).
- The check is XXH32 of the **expanded** data with seed 9747B28C (hex), and of that only the **low 28 bits**. The caller can choose another.
- The end is a header with method 1, the same L, and sizes and check 0. Files may be concatenated.

`abc` with the defaults: `4C 5A 34 42 6C 6F 63 6B 16 03 00 00 00 03 00 00 00 22 B2 4C 0D 61 62 63` `4C 5A 34 42 6C 6F 63 6B 16 00 00 00 00 00 00 00 00 00 00 00 00`.

Found in: Minecraft region files, chunks of compression type 4 (from 1.20.5, if configured) (P); Spark and Flink shuffle files (M).

### Others by lz4-java

| | layout |
|---|---|
| `LZ4CompressorWithLength` | expanded size u32 LE, block. T |
| `LZ4FrameOutputStream` | LZ4 frame. By default code 7, independent, no checksum: `04 22 4D 18 60 70 73`. T. Blocks by the fast compressor |
| Cassandra tables | expanded size u32 LE, block, for each chunk (then a CRC of the table format). R |
| Cassandra protocol v5 | an 8-byte header with sizes in bits, the block, CRC32. R. Older versions: expanded size u32 BE, block (M) |
| Kafka | LZ4 frames, see next |

### Kafka

A batch is an LZ4 frame: 64 KB blocks, independent, no content size nor checksums. The Java client has its own writer of frames, with lz4-java's blocks: fast by default, else HC. R

**Wrong header check.** In message format 0 (before 0.10) the check is computed over the magic too, that is over the bytes from the start of the file instead of from the flags. For the usual flags and size `60 40` it is `1A` instead
of `82`. A lenient reader can accept that second value. Writers for format 0 must make it. R; the value is computed here, not seen in a file.

## Size and block

The commonest private form: a size and one LZ4 block, whose end is known from outside. The size is the **expanded** one.

| | size | compressor |
|---|---|---|
| python-lz4, `lz4.block` | u32 LE, can be left out | liblz4 in the package (v1.9.4 now): fast or HC. **Through the stream functions**: the block has no history but is made by a stream, see [SPEC-DICT.md](../lz4/SPEC-DICT.md), whose table is the large one also for small inputs. R |
| lz4_flex (Rust), `compress_prepend_size` | u32 LE | its own algorithm, not a release (M) |
| systemd journal | u64 LE | its library's; fast, or HC if a level is set. R |
| RocksDB, table format 2 and up | varint (7 bits a byte, low first) | its library's; fast through a stream function if there is a dictionary, or HC. R |
| WiredTiger (MongoDB) | 16 bytes, u32 LE each: compressed size, expanded size, that again, 0 | its library's, fast. R |
| PostgreSQL TOAST | u32 in the machine's order: low 30 bits the size, high 2 bits 1 for LZ4 | its library's, fast. R (bits: M) |
| MySQL InnoDB pages | page header, BE: at 1A version, 1B algorithm (2 = LZ4), 1C original type u16, 1E expanded size u16, 20 compressed size u16; block from 26 (hex). R (offsets: M) | the liblz4 in MySQL's source, fast (v1.10.0 now) |
| OpenVPN | none. v1: first byte 69 (hex) for LZ4, FB for stored, the byte it replaced goes to the end of the packet. v2: `50 01`, then the block. P | its library's, fast |
| Lucene, Elasticsearch | in the file's own terms; blocks without an outer size | own algorithm, in Java. The block format is LZ4. R |

LevelDB has no LZ4 (R: Snappy and zstd). Later RocksDB files mark LZ4 as 4 and LZ4HC as 5 in the block's trailer (M).

## File systems

### ZFS

See [SPEC-ZFS.md](../lz4/SPEC-ZFS.md): compressed size u32 **BE**, the block, zeros. Its private compressor is fast r116.

### SquashFS

R. Compression id 5 (M). The option block, always there with LZ4, has 8 bytes: version u32 = 1, flags u32: bit 0 set for HC. Recent mksquashfs, when given another level or acceleration, also sets bit 1 and adds a third u32 with that number, so 12 bytes. Each data block, fragment block and metadata
block is one bare LZ4 block; sizes and "stored" flags are SquashFS's. Expanded: 128 KB by default, up to 1 MB; metadata 8 KB.

Compressor: liblz4 that mksquashfs was linked with. Fast by default; with `-Xhc` level 12, or 9 if built with an old library. R. Vendors use modified tools often, so try.

### EROFS

R. The unit is not the input but the output: the compressor is called with a **given output size** (`LZ4_compress_destSize` or `LZ4_compress_HC_destSize`), usually 4096 bytes, and takes as much input as fits. See
[SPEC-HC-DICT.md](../lz4/SPEC-HC-DICT.md) and SPEC-DESTSIZE.md. With the "zero padding" feature (Linux 5.3 on, the normal case) the block stands at the **end** of its place, with zeros before it; the first byte that is not 0 is the
block's first. Older images have it at the start, and need decoding by a known expanded size. The largest distance can be limited in the superblock.

Compressor: liblz4 of mkfs.erofs. HC level 9 by default for `lz4hc`; the Android build uses `lz4hc,9` or `lz4`. R

### In the Linux kernel

All of these use the kernel's own copies, which give the bytes of r116 before 4.11 and of v1.7.3 since: [SPEC-LINUX.md](../lz4/SPEC-LINUX.md).

| | |
|---|---|
| f2fs | from 5.6 (M). A cluster of 4 or more pages: compressed size u32 LE, checksum u32 LE (0 if off), 16 bytes 0, then the block. Fast, or HC with a level. The cluster is stored as it is unless that saves a page. R |
| zram | a block per page (4096 bytes), in memory only; size kept outside. Fast, with an acceleration, or HC; from 6.12 on (M) also with a dictionary. R |
| crypto API "lz4", "lz4hc" | bare block. Used by zswap, ubifs patches, dm targets |
| pstore | bare block, up to 6.x. R (present in 5.15, gone in 7.4) |
| hibernation image | recent kernels, an option beside LZO. R (present in 7.4, not in 5.15) |
| btrfs, UBIFS, JFFS2 | **no LZ4 in mainline** (checked 4.4, 5.15, 7.4 for btrfs and UBIFS). Patches exist, in vendors' kernels too (M) |

## Not LZ4

### LZ4K and relatives

For memory pages in zram and swap, in kernels of Huawei, Oppo and others who took them over. They are not written to files, except for swap. Despite the names, an LZ4 decoder cannot read them.
**R only**: this is from reading published copies of the decoders. It was not tried.

A sequence begins with a tag of 3 bytes, LE:

| bits | |
|---|---|
| low, O bits | offset |
| next, 24 - O - N bits | match length - 4 |
| high, N bits | literals |

Then: if the literal field is all ones, further length bytes as in LZ4; the literals; if the match field is all ones, its length bytes. The offset is thus **before** the literals, and has fewer
bits where the block is small. A tag with offset 0 (match field 0, at least one literal) is the last. The data can also end after a match.

| | O, N | before the first tag |
|---|---|---|
| LZ4K (Huawei) | by the first byte: 0: 12, 6. 1: 13, 5. 2: 14, 5. 3: 15, 4. 4: 16, 4 | 1 byte: how the block's size, 4 KB to 64 KB, is coded |
| LZ4KD (Huawei) | 12, 6; pages of 4 KB only | 1 byte, 0. But compressed data of exactly 8 bytes is a pattern that fills the page |
| LZ4K, Oppo's | 16, 4 | none |

LZ4KD has also a form in which a page is coded against another. For LZ4WK and others of the kind no description was found.

### LZ5 and Lizard

By P. Skibinski, from LZ4. LZ5 v2 became Lizard. The published format of Lizard: a level byte, then blocks of 128 KB, each with five separate streams (lengths, 16-bit offsets, 24-bit offsets, tokens,
literals), optionally Huffman-coded. For its levels 10 to 19 and 30 to 39 the tokens are LZ4's (M), but the container is still its own. P. Frames: like LZ4's, with magic 0x184D2205 for LZ5 and 0x184D2206 for Lizard (M). Found in some
7-Zip versions; rare otherwise.

### Not to be confused

LZHAM, LZFSE (Apple, magics `bvx2`, `bvxn`), zstd (0xFD2FB528; its skippable frames have the **same** magics as LZ4's), LZO, Snappy.

## Other compressors of LZ4 blocks

Their output is LZ4 that any decoder reads, but their choices are their own, unless said:

| | |
|---|---|
| pierrec/lz4 (Go) | own algorithms, for fast and HC. Recent versions (for HC from v4.1.35) have in addition ports of liblz4 v1.10.0, named "CCompat", said to give the same bytes for fast and HC 2 to 12. R (not tried) |
| lz4_flex (Rust) | own, fast only. M |
| smallz4, lz4ultra, LZ4X, blz4 | own, optimal or nearly so; smaller than level 12. They write frames or legacy frames. P |
| K4os.Compression.LZ4 (.NET) | port of liblz4 (M); probably a release's bytes |
| lz4net, node-lz4, lz4js | ports of old releases, or bindings (M) |
| t-mat/lz4mt | liblz4's compressors in frames of its own writer (M) |

A block that ends in 5 to 12 literals after a long match, never fewer than 5, and whose matches start at least 12 bytes before the end, may still be from any of these. The way to know is to compress again and compare.

## Sources

Read in December 2026 at the newest revision of the default branch, unless a version is given:

- Linux: lib/decompress_unlz4.c, fs/squashfs/lz4_wrapper.c, fs/erofs, fs/f2fs/compress.c, fs/ubifs, fs/btrfs, drivers/block/zram, scripts/Makefile.lib (3.11 to 7.4); erofs-utils; squashfs-tools; OpenZFS
- Android: platform/build core/Makefile; documentation of boot images and EROFS at source.android.com
- lz4-java (its change log, source of LZ4BlockOutputStream; jar 1.8.0 from Maven Central, run here), at.yawk.lz4 (release notes); Hadoop, Kafka, Cassandra, Lucene, Arrow, parquet-format
- Firefox (IOUtils, mozglue); ClickHouse, RocksDB, LevelDB, WiredTiger, PostgreSQL, MySQL, systemd, OpenVPN, coreboot, U-Boot, ros_comm, HDF5-External-Filter-Plugins, python-lz4, pierrec/lz4, lz4_flex, lz4ultra, Lizard's block format
- LZ4K, LZ4KD: the copies in github.com/misaka5202/zram-lkm
- Apple: developer.apple.com, Compression; dtformats by libyal; experiments with the system's library
- Switch: switchbrew.org, NSO. Unity: its manual on asset bundle compression, reverseengineering.wiki on UnityFS. Samsung: threads at xdaforums.com. Minecraft: minecraft.wiki, region file format. Arknights: github.com/hcoona/three, issue 792
