# LZ4 library: build settings that change the output

The other documents describe the library as it is built by default. Whoever compiles it can set macros, and some of these change the compressed bytes. This document says which, and
what to replace in the other documents. Described from reading and experiment, not code. r116 to v1.11.1. Terms are those of the document referred to.

## Overview

| setting | default | settable from outside | changes |
|---|---|---|---|
| [`LZ4_MEMORY_USAGE`](#lz4_memory_usage) | 14 | v1.8.0 on | the fast compressor |
| [`LZ4_DISTANCE_MAX`](#lz4_distance_max) | 65535 | v1.9.0 on | fast and HC, all levels |
| [`LZ4_STATIC_LINKING_ONLY_ENDIANNESS_INDEPENDENT_OUTPUT`](#big-endian-machines) | not defined | v1.10.0 on | the fast compressor on big-endian machines |
| [`BIG_ENDIAN_NATIVE_BUT_INCOMPATIBLE`](#big-endian-machines) | not defined | r116 to r124 | the fast compressor on big-endian machines; another format |
| [`LZ4F_MT_JOBSIZE`](#lz4f_mt_jobsize) | 1 MB | v1.11.0 on | linked frames made with workers |
| `LZ4_CLEVEL_DEFAULT`, `LZ4_BLOCKSIZEID_DEFAULT` | 1, 7 | v1.10.0 on | the program lz4 only: its level and block size code when none is given |

[Everything else](#settings-without-effect) has no effect on the output.

The first two are independent of each other. They are the ones to expect in practice. The output is always an ordinary LZ4 block that every decoder reads (but for
`BIG_ENDIAN_NATIVE_BUT_INCOMPATIBLE`), and nothing in it tells how the library was built.

## LZ4_MEMORY_USAGE

U is its value. The table of the fast compressor takes 2^U bytes.

| releases | allowed |
|---|---|
| r116, r117 | it is called `MEMORY_USAGE`, and is set only by editing the source |
| r118 to v1.7.5 | only by editing the source: a definition from outside is overridden, and U is 14 |
| v1.8.0 to v1.9.2 | not checked. 3 to 31 compile, 1 and 2 do not |
| v1.9.3 | up to 14; above, it does not compile |
| v1.9.4 on | 10 to 20; otherwise it does not compile |

An edited r116 to v1.7.5 follows the same rules as below.

**Table and entry number.** In SPEC-FAST.md, with w, v and "four" and "five" as there:

| | default | with U |
|---|---|---|
| entries, large input | 4096 | 2^(U-2) |
| entries, small input | 8192 | 2^(U-1) |
| four, large | >> 20 | >> (34 - U) |
| four, small | >> 19 | >> (33 - U) |
| five, large | >> 28 | >> (42 - U) |
| five, small (r129 only) | >> 27 | >> (41 - U) |
| five on 64-bit big-endian machines, v1.7.3 on | >> 52 | >> (66 - U) |

The multipliers and moduli stay. r129's "five" on big-endian machines has the shifts of the little-endian one. 32-bit machines have "four", with the shifts for "four".

**What does not change**: the limit between small and large (65546 and 65547), which of "four" and "five" is used, the gaps, Z, and all else in the document.

**Streams and dictionaries** (SPEC-DICT.md) use the large table, as always. Only one number there depends on U: in v1.11.0, a block without a history makes the stream a new one if n >= **2^U/16**, which is the
1024 of the default. (64 with U = 10, 65536 with U = 20.)

**Output of a given size** (SPEC-DESTSIZE.md): only by the entry numbers.

**HC** does not use U. Nor do its tables have settings of their own, see [below](#not-settable).

## LZ4_DISTANCE_MAX

W is its value. It is meant to be the largest distance used. Before v1.9.0 it can be had only by editing the source, which is not described here.

**Allowed**: 0 to 65535; from 65536 on it does not compile. Any number will do, a power of two or not. A negative one is not refused, but gives nonsense.

In short: **from v1.9.2 on, no match has a distance above W**, and 65535 becomes W wherever it limits a distance. In [v1.9.0 and v1.9.1](#v190-and-v191) it is not so simple.

### Fast compressor, v1.9.2 on

| document | default | with W |
|---|---|---|
| SPEC-FAST, a candidate matches | at most 65535 before p | at most W before p |
| SPEC-FAST, "a small input needs no test of the distance" | | it does |
| SPEC-FAST, new rule after a match | e - (r+1) <= 65535 | e - (r+1) <= W |
| SPEC-DICT, which candidate matches | at most 65535 before p | at most W before p |
| SPEC-DICT, new rule after a match | as a candidate | as a candidate |

The entry is replaced by p, or by e, whether the candidate is too far or not, as before.

These stay as they are:

- 65546 and 65547, between small and large, and with them "four" and "five"
- 65537, the largest acceleration
- the last 65536 bytes of a dictionary are loaded, and every third position entered, though most may be out of reach. This has effect: later positions replace earlier ones.
- C grows by 65536, or starts there
- saving keeps up to 65536 bytes; a ring buffer's remaining history is up to 65536
- all of SPEC-DESTSIZE.md

Do not cut the history to W: its length h decides other things too (short histories are dropped, and h = 0 has a rule of its own).

### HC, v1.9.2 on

| document | default | with W |
|---|---|---|
| SPEC-HC, candidates | q >= max(0, p - 65535) | q >= max(0, p - W) |
| SPEC-HC, repeated bytes: q - 1, and B | not below max(0, p - 65535) | not below max(0, p - W) |
| SPEC-HC-DICT, candidates in P and E | p - 65535 | p - W |
| SPEC-HC-DICT, attached dictionary, hash-chain levels | distances up to 65535 | up to W |
| SPEC-HC-DICT, attached dictionary, levels 1 and 2 | p less than 65527 after the start of h; distances up to 65535 | less than **W - 8**, if W >= 8 (for less there is no such condition); up to W |
| SPEC-MID, match of p with q | p - q <= 65535 | p - q <= W |
| SPEC-MID, one further | within 65535 of p + 1 | within W of p + 1 |
| SPEC-OPT, search | q not less than p - 65535 | not less than p - W |
| SPEC-OPT, runs: q - 1, and B | p - 65535 | p - W |
| SPEC-OPT, attached dictionary | distance not above 65535 | not above W |
| SPEC-OPT, links | 65535 if none or farther | W if none or farther. Has no effect; it can stay |

These stay as they are:

- the links of the last three positions of an older piece in SPEC-OPT.md (65535, 0, or that of the position 65536 before)
- the last 65536 bytes of a dictionary are loaded; at levels 1 and 2 the last 32768 of them in every position
- saving keeps up to 65536 bytes
- an attached dictionary is dropped when the state holds 65536 bytes or more, and copied from the same block sizes on
- the slots of all tables, and the number of candidates by level

Candidates within W count towards N as before. Those beyond W end the search, as those beyond 65535 do otherwise.

### v1.9.0 and v1.9.1

These two obey W only in part. Distances above W, up to 65535, do occur in their output.

**Fast, one block by itself**, also with a given output size: a small input (n <= 65546) **ignores W**, and is as in the default build. A large one follows the rules above. So do streams and dictionaries, whatever n is.

**HC levels 1 to 9.** g is where the history starts: the start of E, or of P without an E, or of the block without a history. SPEC-HC.md and SPEC-HC-DICT.md hold with these changes:

1. *Lower limit for candidates.* If p < g + 65536 it is g: there is no limit by W. Otherwise it is p - W.
2. *Cut links.* Define link(q) = min(q - pred(q), W), and W if q has no predecessor. The search starts at pred(p), uncut. After a candidate q comes q - link(q), and not pred(q).
   So if q's predecessor is farther than W, the next candidate is q - W, a position that may have nothing to do with p. It is compared and counted as any other, and the search goes on from there with its link.
3. *Repeated bytes.*
   - The rule applies if link(q) = 1, q - 1 is in P or the block, and the bytes are as required. There is no other limit for q - 1.
   - B counts no position below max(start of P, p - W), and is 0 if q - 1 is itself not above that.
   - With f = p, if the early match would be better than the best so far, but its distance p - z is above W, the **search ends**, with the best so far as its result.
   - Otherwise the candidate after z is z - link(z).
4. *Attached dictionary.* Searched only if p - g < W, and as long as the distance is at most W.

In E, the last 3 positions have no link of their own: it is 65535, or that of the position 65536 before, if there was one. By rule 2 a search can come upon them. The library then compares four bytes, some
from beyond the end of the buffer that held E. If those bytes of the four that are still in E equal p's, **the result is undefined**. The smaller W, the more often. It needs a history elsewhere, and was seen with W up to 100.

**HC levels 10 to 12.** SPEC-OPT.md, "v1.8.2 to v1.9.1" and its rules for streams, with the same changes: the lower limit is that of rule 1; links are the cut ones, in all steps, also where the largest is looked for in step 2; step 3 is changed
by rule 3 (its limits being c and p - W); the attached dictionary by rule 4. The last three positions of an older piece are undefined as above.

By rule 1, HC in these releases is close to ignoring W in the first 65536 bytes, but for the cut links. Where all links are at most W it does.

### Edge cases

- **W = 0**, v1.9.2 on: no matches. Every block is one run of literals.
- W = 0, v1.9.0 and v1.9.1: fast, no matches in large inputs and streams, small ones as by default. HC: link(q) is always 0, so the same candidate is looked at again until N is used up. In effect
  only the nearest counts, up to p < g + 65536; after that nothing matches.
- **W = 1 to 7**: only short periods remain. In v1.9.0 and v1.9.1, W = 1 makes all links 1, so rule 3 is tried after every candidate.
- **65534** differs from the default only for candidates exactly 65535 back.
- `LZ4_favorDecompressionSpeed` excludes distances below 8, so W < 8 leaves only what is found without a comparison (SPEC-OPT.md, step 3).

## Frames

The settings reach frames only through the blocks:

- W does not change how much history the frame functions keep, load or save (64 KB), nor the header. No field tells the decoder.
- Independent blocks up to 64 KB are "small" for the fast compressor, so v1.9.0 and v1.9.1 ignore W in them.
- When a block is stored depends on its compressed size, and so on U and W.

### LZ4F_MT_JOBSIZE

v1.11.0 on, meant for tests. It takes the place of the 1 MB in [SPEC.md](../lz4frame/SPEC.md#workers): with value J and block size B, a job is

- B, if B >= J
- otherwise the greatest multiple of B that is at most J

So with J = 300000, jobs are 262144 bytes for 64 KB blocks and for 256 KB ones, and one block for those of 1 MB and 4 MB. Only linked frames with `nbWorkers` of 1 or more depend on it.

## Big-endian machines

Neither setting does anything on little-endian machines.

**`LZ4_STATIC_LINKING_ONLY_ENDIANNESS_INDEPENDENT_OUTPUT`**, v1.10.0 on. With it "four" takes w with b[p] as the **lowest** byte, as on little-endian machines. "Five" stays as it is on big-endian machines. So

- 32-bit: the fast compressor gives what it gives on 32-bit little-endian machines.
- 64-bit: small inputs by themselves give the little-endian output. Large inputs and all streams do not change, and still differ from it.
- HC: no change at any level. Its output still depends on the machine where it did.

**`BIG_ENDIAN_NATIVE_BUT_INCOMPATIBLE`**, r116 to r124. The fast compressor, and that release's decoder, have the two bytes of a distance the other way round: high byte first. Otherwise the output is the same. It is not the LZ4 format.
HC is not affected.

## Settings without effect

On compressed output, that is. Those with * were also compared by building with them; the others are from reading.

| setting | releases |
|---|---|
| `HEAPMODE`* | v1.7.3 to v1.7.5 (before, only in the source) |
| `LZ4_HEAPMODE`* | v1.8.0 on |
| `LZ4HC_HEAPMODE`* | v1.7.3 on |
| `LZ4F_HEAPMODE`* | v1.8.2 on |
| `LZ4_FORCE_MEMORY_ACCESS`* | v1.7.3 on |
| `LZ4_FORCE_SW_BITCOUNT`* | r116 on |
| `LZ4_FORCE_UNALIGNED_ACCESS`* | r116 to r124 |
| `CPU_HAS_EFFICIENT_UNALIGNED_MEMORY_ACCESS`* | r125 to r128 |
| `LZ4_FAST_DEC_LOOP`* | v1.9.0 on |
| `LZ4_ALIGN_TEST`* | v1.9.3 on |
| `LZ4_WILDCOPY64`* | v1.11.0 on |
| `LZ4_DEBUG`* | v1.8.0 on |
| `LZ4HC_DEBUG` | r126 to v1.8.0 |
| `LZ4_USER_MEMORY_FUNCTIONS` | v1.9.3 on |
| `LZ4_FREESTANDING`, `LZ4_memcpy`, `LZ4_memmove`, `LZ4_memset`, `LZ4_STATIC_LINKING_ONLY_DISABLE_MEMORY_ALLOCATION` | v1.9.4 on |
| `LZ4F_MULTITHREAD`*, `LZ4F_NBWORKERS_MAX`*, `LZ4F_MT_SLOTS_PER_THREAD`*, `LZ4F_MT_EXTRA_INBUFFS`* | v1.11.0 on |
| `FUZZING_BUILD_MODE_UNSAFE_FOR_PRODUCTION` | those that have it; only what a frame decoder checks |
| those for visibility, deprecation, static-only declarations and including one source in another | |

Without `LZ4F_MULTITHREAD`, linked frames asked for with workers are cut into jobs all the same.

In the program lz4, `LZ4_NBWORKERS_DEFAULT`, `LZ4_NBWORKERS_MAX` and `LZ4IO_MULTITHREAD` only decide how many threads work, but in v1.11.0 having workers or none can change a linked frame (SPEC.md).
`ENABLE_LZ4C_LEGACY_OPTIONS` and `DISABLE_LZ4C_LEGACY_OPTIONS` change what options are called.

Compiler options do not matter, with the exceptions named in SPEC-FAST.md: r116 to r124 are not safe with type-based optimization on 32-bit machines.

### Not settable

No release lets these be set from outside; a build that differs in them has edited source: the HC table and window sizes, the HC default, lowest and highest level and the candidates by level, the acceleration's default and maximum, the
growth of the gaps (64 probes), the 4096 positions of the optimal parser's window, the limit between small and large.

## Examples

All in hex, one block by itself, level or acceleration 1 for the fast compressor.

**W.** Input: `abcdefgh` four times, 32 bytes. Default, or v1.9.0 with W = 7, fast or HC level 3:

    8f 6162636465666768 0800 00 50 6465666768

HC level 12, the same two:

    9e 616263646566676861 0800 50 6465666768

v1.9.2 or v1.11.1 with W = 7, or W = 0, all three:

    f011 and the 32 bytes

**U.** Input, 40 bytes: 24 bytes (i + 34\*i\*i) mod 256 for i = 0 to 23, then the third to sixth of them (`8a352457`) once more, then 12 zeros. v1.11.1, fast, U = 14 or 12:

    f009 00238a352457ce8988cb521d2c7f16f110731a0534a75e59 1600 c0 000000000000000000000000

U = 10, where the entry of position 2 has been replaced by then:

    f019 and the 40 bytes
