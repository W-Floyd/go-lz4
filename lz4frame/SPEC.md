# What writes LZ4 frames, and how: behaviour

What an encoder must reproduce to give the same bytes as the frame functions of the LZ4 library (`LZ4F_compressFrame`,
`LZ4F_compressBegin`, `LZ4F_compressUpdate`, `LZ4F_flush`, `LZ4F_compressEnd` and relatives) from r123 to v1.11.1, and as the
program `lz4` from r116 to v1.11.1. Described from reading and experiment, not code. The layout of the file is in
[FORMAT.md](FORMAT.md); the bytes of a block, given its input and history, are in the documents of [../lz4](../lz4):

| | |
|---|---|
| [SPEC-FAST.md](../lz4/SPEC-FAST.md) | fast levels, block by itself |
| [SPEC-DICT.md](../lz4/SPEC-DICT.md) | fast levels with a history |
| [SPEC-HC.md](../lz4/SPEC-HC.md), [SPEC-MID.md](../lz4/SPEC-MID.md), [SPEC-OPT.md](../lz4/SPEC-OPT.md) | HC levels |
| [SPEC-HC-DICT.md](../lz4/SPEC-HC-DICT.md) | HC levels with a history |

What is left for this document: the header, how the input is cut into blocks, which compressor each block gets, its history, and when it is stored.

**History.** The blocks of a linked frame go through one stream, in the sense of SPEC-DICT.md and SPEC-HC-DICT.md. Where a block lies in memory with respect to the
history changes its bytes, and **decides how much history is left** for the next. So it is said each time which of these holds:

- **adjacent**: the block lies directly behind the history (the prefix P of SPEC-HC-DICT.md). Afterwards the history is both.
- **apart**: it lies elsewhere (a jump: the history becomes E). Afterwards the fast compressors know only the block; the HC ones know the block as P, and E still.

**Saving** is what these documents call so (`LZ4_saveDict`, `LZ4_saveDictHC`), always with room for 64 KB: only the last 64 KB of the history, for HC only of P, are kept. Loading and attaching a dictionary are there also.
Bytes more than 64 KB back never matter.

## Behaviours

The library:

| behaviour | releases | new in it |
|---|---|---|
| r123 | r123 | the level is ignored: always fast |
| r124 | r124 to r127 | HC levels |
| r128 | r128 | content size; written unasked with null preferences |
| r129 | r129 to v1.7.5 | negative levels are fast |
| v1.8.0 | v1.8.0, v1.8.1, v1.8.1.2 | block checksums, dictionary id, prepared dictionaries (copied), acceleration |
| v1.8.2 | v1.8.2 | prepared dictionaries are attached; `favorDecSpeed` |
| v1.8.3 | v1.8.3 | acceleration one higher |
| v1.9.0 | v1.9.0 to v1.9.3 | [`favorDecSpeed` can be lost](#favordecspeed) |
| v1.9.4 | v1.9.4 | a block that does not get smaller is always stored; uncompressed updates |
| v1.10.0 | v1.10.0 | level 2 is HC; dictionaries that are not prepared |
| **v1.11.0** | v1.11.0, v1.11.1 | workers in the library; small updates are copied; [others](#blocks-and-history) |

The program:

| behaviour | releases | new in it |
|---|---|---|
| r116 | r116 | own writer; `-BD` does nothing |
| r117 | r117 | linked blocks |
| r118 | r118 to r124 | HC level counts in linked blocks; levels over 9 |
| r125 | r125 to r128 | uses the library's functions; `--content-size`, `--no-frame-crc` from r128 |
| r129 | r129 to v1.9.4 | small files as one block, with a smaller block size code |
| v1.10.0 | v1.10.0 | 4 MB pieces |
| **v1.11.0** | v1.11.0, v1.11.1 | the library's workers |

Each block also has the behaviour of its compressor in that release, which changes more often.

## Header

| | |
|---|---|
| version | 01 |
| independent flag | as asked, or set by [LZ4F_compressFrame](#lz4f_compressframe) |
| block checksum flag | as asked; from v1.8.0, before that never |
| content size | r128 on; only if asked and not 0 |
| content checksum flag | as asked |
| dictionary id | v1.8.0 on; only if not 0 |
| block size code | 4 to 7; 0 (default) is 4 |

No reserved bit is ever set. With default preferences the header is `04 22 4D 18 40 40 C0`: linked, 64 KB, no checksums.

At the end: the end mark, then the content checksum if asked. An empty frame is header, end mark and checksum: there is no block.

## Compressor by level

| releases | fast | HC |
|---|---|---|
| r123 | all | |
| r124 to r128 | 0 to 2 | 3 up, **and all negative ones**, which are the highest level, in r128 level 9 |
| r129 to v1.9.4 | 2 and below | 3 up |
| v1.10.0 on | 1 and below | 2 up (2 is the one of SPEC-MID.md) |

The HC level is passed on as it is. The acceleration of the fast one:

| releases | level L | acceleration |
|---|---|---|
| to v1.7.5 | all | 1 |
| v1.8.0 to v1.8.2 | L < -1 | -L |
| | others | 1 |
| v1.8.3 on | L < 0 | 1 - L |
| | others | 1 |

v1.11.0 caps it at 65537.

## One block

A block of n bytes is compressed into a room of n - 1 bytes. In v1.11.0 the room is at least 1.

- If it does not fit, it is **stored**: size n with bit 31 set, then the n bytes.
- Otherwise it is written as compressed, whatever the gain, so with n - 1 bytes at most.

Room matters only as "fits or not": the bytes are the same as with room enough. But the state of a chain after a block that failed is not that after
one that did not: see the documents of the compressors. A stored block is history like any other.

The block checksum is over the bytes as written.

No block is ever empty: with nothing to write, nothing is written.

## LZ4F_compressFrame

The whole input, n bytes, is known.

1. **Block size code**: the smallest of 4 to 7 whose block holds n bytes, but not more than asked. Asking for nothing is asking for 4.
2. If n is not more than one such block, the **independent flag** is set, whatever was asked.
3. If a content size is asked (any value but 0), the real one is written; if n is 0, none.
4. Blocks of the full size, the last with the rest.
5. If linked, all blocks are **adjacent**.

Null preferences are the defaults (level 0, linked). In r128 only, they also write the content size.

`LZ4F_compressFrame_usingCDict` (v1.8.0 on) is the same with a [prepared dictionary](#prepared-dictionaries).

## Blocks and history

With begin, update and end the header is written as asked: the code is not reduced, the independent flag not set, and the
content size is the one given (the end fails if it is wrong).

The library collects input in a buffer until it has a full block. What makes a block:

| | |
|---|---|
| input that fills the buffer, when it was not empty | a block, from the **buffer** |
| after that, each full block still in the update | a block, **direct** from the caller's memory |
| the rest of the update | goes to the buffer |
| ... with `autoFlush` | a short block at once, **direct**. So the buffer is always empty between updates |
| `LZ4F_flush`, or the end | what the buffer holds, a short block, from the **buffer** |

Independent blocks have no history, so only the cuts matter. In linked frames:

| block | |
|---|---|
| from the buffer | adjacent |
| direct, the first of its update | **apart** |
| direct, after another direct one of the same update | adjacent |

**After an update with a direct block the history is saved**, and what comes into the buffer next lies directly behind it. Hence the history is then only what was
direct in that update. If that is less than 64 KB, all that came before is forgotten. In a frame of `autoFlush` updates of 1000 bytes each block knows just the 1000 bytes before.

Blocks from the buffer have no such limit: they are adjacent to all blocks from the buffer before them, back to the last direct one and what was saved with it.

**v1.11.0**: with `autoFlush`, an update of less than 64 KB is copied behind the buffer's history first. Its block is adjacent, and nothing is forgotten.

### Stable source

If the caller sets `stableSrc` in every call, that is, promises that all its input stays where it is, nothing is saved, and the history stays in the caller's memory:

- a direct block that follows in memory on the last direct one, also across updates, is adjacent, unless there was a block from the buffer in between
- the first block from the buffer after a direct one is **apart**
- the rule of v1.11.0 for small updates does not apply

In r123 with `autoFlush` and codes 5 to 7, `stableSrc` has no effect.

### Accidents of memory

"Apart" is decided by addresses. If the caller's input happens to lie directly behind the history in the library's own buffer, the block is adjacent, and the
output differs. That was seen on macOS with inputs of 64 KB from `malloc`, with all releases before v1.11.0. No writer can foresee it.

## favorDecSpeed

v1.8.2 on, with levels 10 and up; no effect below. It is in force for the whole frame, with these exceptions, which are bugs:

| releases | from which block on it is off, to the end of the frame |
|---|---|
| v1.9.0 to v1.10.0, independent | after the first block that is stored |
| v1.8.2 to v1.10.0, with a prepared dictionary | a block larger than 4096 bytes that uses the attached dictionary directly: this block is already without |

The second comes from the attached dictionary being copied for such a block. In a linked frame only the first block can be one. In v1.11.0 it is always in force.

## Prepared dictionaries

`LZ4F_createCDict` takes the last 64 KB of what it is given. It is loaded into two states: fast by `LZ4_loadDict`, from v1.10.0 by `LZ4_loadDictSlow`; HC at level 9.

| releases | |
|---|---|
| v1.8.0 | the state is copied. The first block is apart from the dictionary. HC has **level 10, whatever was asked** |
| v1.8.1, v1.8.1.2 | the same, but at the frame's level |
| v1.8.2 on | the state is attached |

In independent frames this is done for every block, in linked ones for the first. The dictionary id is not set by it; it is written only if asked.

`LZ4F_compressBegin_usingDict` (v1.10.0 on) takes a dictionary that is not prepared:

| | v1.10.0 | v1.11.0 |
|---|---|---|
| linked | loaded with `LZ4_loadDict` or `LZ4_loadDictHC` at the frame's level; the first block is apart | loaded in the same way, into the buffer: a first block from the buffer is adjacent to it, a direct one apart |
| independent, HC | no effect on the output | attached to each block, loaded at the frame's level |
| independent, fast | not used as a dictionary. But it leaves a trace in 16 of 130 trials, which is **not described here** | attached to each block, loaded with `LZ4_loadDict` |

## Uncompressed updates

`LZ4F_uncompressedUpdate` cuts its input as an update does, and stores all blocks. Changing between the two kinds first flushes the buffer.

- v1.9.4: independent frames only.
- v1.10.0: allowed in linked frames, but **most such frames cannot be decoded**: later blocks refer to wrong data. Do not reproduce.
- v1.11.0: in linked frames, the change to uncompressed drops the history, any dictionary included. What is stored is not history of what comes after.

## Workers

v1.11.0 with `nbWorkers` of 1 or more. The number makes no difference. Independent frames come out as without workers.

Linked frames are cut into jobs. A job is one block size or 1 MB, whichever is more, so 1 MB for codes 4 to 6 and 4 MB for 7. A job
ends early at a flush, at a change to or from uncompressed updates, and, with `autoFlush`, at the end of each update. Jobs, not updates, are cut into blocks.

Each job has a new state. Into it goes the last 64 KB of input before the job (stored data too), by `LZ4_loadDict` or `LZ4_loadDictHC` at the frame's
level. The job lies directly behind it, so all its blocks are adjacent. The first job has the dictionary attached, if any, prepared or not (HC: loaded at level 9 if prepared, else at the frame's level).

`LZ4F_compressFrame` uses workers only if there is more than one job.

## A context used again

A frame's bytes do not depend on earlier frames made with the same context, except for **linked frames in v1.8.2 to v1.10.0**. There it matters whether the first four bytes of the
frame occur again in it:

- in a new fast state an unused table entry counts as position 0 of the frame, so a match with the first four bytes can be found though they were not entered at that place in the table
- in one that was used before, the unused entry is known to be so, and that match is not found

With other data the frames are the same: 0 of 168 differed, and 20 of 20 made so as to show it, by 14 to 20 bytes. At levels 10 and up with the history apart there are rare
differences of the same kind, not described here. The program keeps one context for all files of one command from v1.8.2 on, so this applies from the second file on.

## The program lz4

Which compressor, in what pieces, for a file of n bytes. All details not mentioned are as in the library of the same release. B is the block size. The
input being a pipe makes no difference, except that `--content-size` is not possible then.

### Options

| option | |
|---|---|
| none | code 7 (4 MB), independent, content checksum, no block checksum, no content size, fast |
| `-1` .. `-12` | level; r116 and r117 know digits only, so `-12` is `-2` there |
| `--fast=N` | v1.8.3 on: level -N, 1 if N is not given. So acceleration N + 1 |
| `--best` | v1.9.3 on: level 12 |
| `-B4` .. `-B7` | block size code. r129 on reduces it, see below |
| `-B32` and more | v1.9.0 on: block size in bytes; see [below](#other-block-sizes) |
| `-BD` | linked |
| `-BI` | v1.9.0 on: independent |
| `-BX` | block checksum. **Ignored from r125 to v1.7.5** |
| `--content-size` | r128 on; not written for an empty file |
| `--no-frame-crc` | r128 on: no content checksum |
| `--favor-decSpeed` | v1.8.2 on: from level 10 |
| `-D FILE` | v1.8.1 on: dictionary, the last 64 KB of the file; no id is written |
| `-l` | [legacy frame](#legacy-frames) |
| `-T#`, `--threads=#` | v1.10.0 on: no effect on the output |
| `--single-thread` | v1.11.0 on: [has an effect](#v1110) |

`lz4c` takes also `-c0`, `-c1` and `-hc` for levels 0, 9 and 9; from v1.8.2 `-c2` and `-hc` are 12. In r129 to r131 that needs a separate build. In `lz4`, `-c1` means `-c -1`.

The environment variable `LZ4_CLEVEL` gives a level from v1.10.0 on.

### r116 to r124

The program's own writer. The header is as asked, code 7 if nothing is, for any n. Blocks of B bytes. A block is stored if it does not fit in n - 1.

| | independent | linked |
|---|---|---|
| fast | up to level 3 | up to 2 |
| HC | from 4 | from 3 |

- Linked blocks are adjacent. r116 ignores `-BD`.
- r116 and r117: linked HC has the default level whatever is asked.
- r117 uses the older chaining functions of the library, for both kinds.
- r118 to r120 crash with `-BD` at HC levels if the file is shorter than a block.

### r125 to r128

One update for each B bytes read, with `autoFlush`. Header as asked. HC from 3. So each linked block is apart from the one before, and knows the last 64 KB of it.

### r129 to v1.9.4

| | |
|---|---|
| n < B | as LZ4F_compressFrame: the code is reduced, independent flag set |
| n >= B | as r125 to r128 |

`-D`: the dictionary is a prepared one.

Some sizes end in an error with `-B4`, unless there is `--no-frame-crc`:

| n | releases |
|---|---|
| 0 | v1.7.5, v1.8.0, v1.8.1 |
| 65533 to 65535 | v1.7.3 to v1.9.4 |
| 65529 to 65532, with `-BX` | v1.8.0 to v1.9.4 |

### v1.10.0

Even without threads.

| | |
|---|---|
| n < 4 MB | as LZ4F_compressFrame, with the code asked for as the limit. So such a file is **linked** with `-BD` if it is longer than B, all blocks adjacent |
| n >= 4 MB | header as asked; the input in pieces of 4 MB, each with a new state |

In a linked frame the last 64 KB before each piece are loaded into its state with `LZ4_loadDict` or `LZ4_loadDictHC`, directly before the piece, whose blocks are all adjacent. The first piece has the prepared dictionary of `-D` instead. Independent blocks have it each.

`--favor-decSpeed` that was [lost](#favordecspeed) in a piece is in force again in the next.

### v1.11.0

| | |
|---|---|
| n < B | as LZ4F_compressFrame |
| n >= B | begin, update, end with [workers](#workers): jobs of 1 MB, or of 4 MB with `-B7` |
| n >= B, `--single-thread` | the library without workers, updates of 4 MB, no `autoFlush` |

### Other block sizes

`-B` with a number of bytes, 32 to 4 MB (more is cut to 4 MB). The code is the smallest whose block holds it.

| releases | |
|---|---|
| v1.9.0 to v1.9.4, v1.11.0 | n less than the size: as LZ4F_compressFrame. Otherwise one update for each so many bytes, with `autoFlush`, no workers. So the blocks have that size, and in a linked file of v1.9 each knows only the one before |
| v1.10.0 | only the code counts; blocks have the code's size |

### Legacy frames

All releases, `-l`:

- pieces of 8 MB, each a block by itself, never stored even if it grows
- no end mark; an empty file is the magic alone
- all options for blocks, checksums, dictionary and `--favor-decSpeed` are ignored

| levels | |
|---|---|
| up to 2 | fast. **In v1.10.0 too**, but from v1.11.0 on level 2 is HC |
| 3 up | HC at that level; r116 to r128: at the default level, whatever is asked |

Acceleration for level -N: 1 up to v1.9.4; N in v1.10.0; N + 1 in v1.11.0.

### Replaying a file

What the header says about a file from the program:

| header | |
|---|---|
| `64 70 B9` after the magic, content under 4 MB | r116 to r128 |
| code reduced to fit the content | r129 on, or LZ4F_compressFrame |
| `64 40 A7` | the program from r129 with less than 64 KB, or with `-B4` |
| `40 40 C0` | the library's defaults |
| `6C` for the flags | `--content-size` |

Then try compressors: the first block of a file of the program is always one without history, at most 4 MB, and tells the compressor and its level. Later
blocks of a linked file, longer than 4 MB, tell r125 to v1.9.4 (each apart), v1.10.0 (new state each 4 MB) and v1.11.0 (each job) from one another.

## What it does not depend on

The number of threads, the size of the output buffer (if large enough), the processor beyond what the block documents say. The frame parts were compared on 64-bit ARM only; nothing in them suggests a dependence, other than
the accidents of memory above. For r118 to r124, 64-bit ARM has its own fast compressor output.

## Examples

`a` * 100 is that byte 100 times. All hold for each release that has the feature.

| | |
|---|---|
| LZ4F_compressFrame, defaults, of `abc` | `04 22 4D 18 60 40 82 03 00 00 80 61 62 63 00 00 00 00` |
| the same with null preferences, r128 only | `04 22 4D 18 68 40 03 00 00 00 00 00 00 00 87 03 00 00 80 61 62 63 00 00 00 00` |
| of nothing | `04 22 4D 18 60 40 82 00 00 00 00` |
| of `a` * 100 | `04 22 4D 18 60 40 82 0B 00 00 00 1F 61 01 00 4B 50 61 61 61 61 61 00 00 00 00` |
| of `a` * 100, code 7, both checksums, content size, v1.8.0 on | `04 22 4D 18 7C 40 64 00 00 00 00 00 00 00 5E 0B 00 00 00 1F 61 01 00 4B 50 61 61 61 61 61 BA C0 6E 87 00 00 00 00 8B 10 E3 17` |
| `lz4` of `abc`, r116 to r128 | `04 22 4D 18 64 70 B9 03 00 00 80 61 62 63 00 00 00 00 FF 53 D1 32` |
| `lz4` of `abc`, r129 on | `04 22 4D 18 64 40 A7 03 00 00 80 61 62 63 00 00 00 00 FF 53 D1 32` |
| `lz4` of nothing, r129 on | `04 22 4D 18 64 40 A7 00 00 00 00 05 5D CC 02` |
| `lz4 -l` of `a` * 100 | `02 21 4C 18 0B 00 00 00 1F 61 01 00 4B 50 61 61 61 61 61` |

Larger ones. The input is text: start with s = 1; repeat: s = (s * 1103515245 + 12345) mod 2^31, then append (s >> 16) mod 1000 in decimal and a space. It begins
`838 758 113 515 51 627`. Cut to n bytes. Given are the length of the output and its XXH32 (seed 0). On 64-bit ARM; fast results of r123 and r124 are left out, as they differ there.

The library, n = 300000, 64 KB blocks, no checksums:

| | releases | length | XXH32 |
|---|---|---|---|
| compressFrame, level 1 | r125 to r128 | 216840 | 305283E7 |
| | r129 to v1.10.0 | 223201 | BA7DA80E |
| | v1.11.0 on | 220647 | 7C29DEC3 |
| compressFrame, level 1, independent | r125 to r128, v1.7.3 to v1.10.0 | 218222 | 6240075D |
| | r129 to r131 | 212049 | 62B82CA6 |
| | v1.11.0 on | 218200 | 3F63B404 |
| compressFrame, level 9 | r124 to r127 | 173116 | 6B4363D8 |
| | r128 to v1.8.0 | 166608 | 5E596183 |
| | v1.8.1 on | 166607 | B3BE4861 |
| compressFrame, level -5 | r124 to r127 | 173116 | 6B4363D8 |
| | r128 | 166608 | 5E596183 |
| | r129 to v1.7.5 | 223201 | BA7DA80E |
| | v1.8.0 to v1.8.2 | 266881 | 57EEBDED |
| | v1.8.3 to v1.10.0 | 275431 | 11303984 |
| | v1.11.0 on | 274967 | F09F4CB2 |
| three updates of 100000, `autoFlush`, linked, level 9 | r124 to r127 | 171654 | D69BCE7C |
| | r128 to v1.8.0 | 166618 | 44053811 |
| | v1.8.1, v1.8.1.2 | 166614 | 0C4950D3 |
| | v1.8.2 on | 166611 | 32B58832 |

The program, n = 9000000:

| | releases | length | XXH32 |
|---|---|---|---|
| `lz4` | r116, r117 | 6491012 | AE83057C |
| | r125 to r128 | 6490767 | D40F8AFC |
| | r129 to v1.10.0 | 6660880 | B7409E18 |
| | v1.11.0 on | 6587280 | 1237F375 |
| `lz4 -9` | r116 to r123, r128 on | 4895859 | 0A470535 |
| | r124 to r127 | 5090654 | 4BD3564D |
| `lz4 -BD` | r116 | 6491012 | AE83057C |
| | r117 | 6489585 | 473CB343 |
| | r125 to r128 | 6489684 | 6A6EA25C |
| | r129 to v1.9.4 | 6659368 | D46BF9E6 |
| | v1.10.0 | 6658711 | 824E962A |
| | v1.11.0 on | 6586035 | E5CA1E4D |
| `lz4 -B4 -BD -9` | r116 | 5378111 | F13BE733 |
| | r117 to r123 | 4890173 | AB6C1B19 |
| | r124 | 5085002 | 8E42A842 |
| | r125 to r127 | 4982073 | 4A587BD7 |
| | r128 to v1.8.0 | 4890197 | 98AFB647 |
| | v1.8.1, v1.8.1.2 | 4890137 | 87CB6708 |
| | v1.8.2 to v1.9.4 | 4890064 | E5262865 |
| | v1.10.0 on | 4890044 | A745A59A |
| `lz4 -l -9` | r116 to r123, r128 on | 4892279 | C6C76AD0 |
| | r124 to r127 | 5087158 | 7571A101 |
| `lz4 --content-size` | r128 | 6490775 | C3782216 |
| | r129 to v1.10.0 | 6660888 | E10B2913 |
| | v1.11.0 on | 6587288 | 8529C52C |
