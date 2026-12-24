# LZ4 fast compressor: behaviour

What an encoder must reproduce to give the same bytes as the fast compressor of the LZ4 library
(`LZ4_compress`, `LZ4_compress_default`, `LZ4_compress_limitedOutput`, `LZ4_compress_fast`) for one input
compressed by itself. Described from reading and experiment, not code.

Output buffers that are too small, where that still gives bytes, are in SPEC-DESTSIZE.md. Dictionaries and chains
of dependent blocks are in SPEC-DICT.md, which builds on this document.

n is the input length, b[i] its bytes. Distances count back from the current position, 1 being the previous
byte. `/` rounds down, `>>` is a shift right.

## Behaviours

| behaviour | releases | difference from the one below it |
|---|---|---|
| r116 | r116, r117 | the first gaps of a search are fewer ([r116](#r116)) |
| r118 | r118 to r128 | large inputs use the four-byte entry number |
| r129 | r129 to r131 | small inputs use the five-byte entry number (64-bit only) |
| v1.7.3 | v1.7.3, v1.7.4, v1.7.4.2, v1.7.5, v1.8.0, v1.8.1, v1.8.1.2 | a search ends one position earlier |
| v1.8.2 | v1.8.2, v1.8.3, v1.9.0 to v1.9.4, v1.10.0 | another rule [after a match](#after-a-match) |
| v1.11.0 | v1.11.0, v1.11.1 | described here in full |

Acceleration exists from r129 on. Its upper limit exists from v1.9.3 on.

Each also depends on the machine, in the entry number only (but see [32-bit](#32-bit-machines) for one more thing in v1.11.0):

- **64-bit little-endian** (x86-64, and 64-bit ARM from r125 on) is the main case, and the one meant where nothing is said.
- **32-bit little-endian** (x86, ARM): r129 and v1.7.3 are the same as r118 there, so there are four behaviours:
  r116, r118 (r118 to v1.8.1.2), v1.8.2, v1.11.0.
- [Big-endian](#big-endian-machines), and [64-bit ARM up to r124](#64-bit-arm-r118-to-r124), are further down.

All parameters, by behaviour. "Small" is n <= 65546, "large" n >= 65547.

| | r116 | r118 | r129 | v1.7.3 | v1.8.2 | v1.11.0 |
|---|---|---|---|---|---|---|
| entry number, small | four | four | five; 32-bit: four | four | four | four |
| entry number, large | four | four | five; 32-bit: four | five; 32-bit: four | five; 32-bit: four | five; 32-bit: four |
| last position allowed as *next* probe (Z) | n - 12 | n - 12 | n - 12 | n - 12 | n - 11 | n - 11 |
| gaps of a search | own | A = 1 | by A | by A | by A | by A |
| after a match | old | old | old | old | old | new |

## Outline

1. n = 0: write one byte 0. Done.
2. n <= 12: write everything as the [last literals](#encoding). Done.
3. Set up the table, enter position 0, and [search](#search) from position 1.
4. The search finds a match, or ends. If it ends, write everything from the anchor as last literals. Done.
5. Extend the match, write it with the literals before it, and move the anchor to its end e.
6. If e >= n - 11, write the rest as last literals. Done. (There are at least 5.)
7. [Test position e](#after-a-match). If that gives a match, go to 5; it has no literals. Otherwise search from e + 1 and go to 4.

The anchor A0 is 0 at first, then the end of the last match written. n over 2113929216 is refused.

## Table

| | entries |
|---|---|
| small input | 8192 |
| large input | 4096 |

An entry holds one position. **All entries start as position 0, and an entry never written is a candidate like any other.**
There are no chains: writing replaces. Position 0 is entered before the first search.

16 bits are enough for a small input, as no position above 65534 is entered.

**Entry number.** "Four" uses four bytes, w = b[p] + 256*b[p+1] + 65536*b[p+2] + 2^24*b[p+3]:

    ((w * 2654435761) mod 2^32) >> 19        small, 0..8191
    ((w * 2654435761) mod 2^32) >> 20        large, 0..4095

"Five" uses five, v = w + 2^32*b[p+4]:

    ((v * 889523592379) mod 2^40) >> 27      small, 0..8191 (r129 only)
    ((v * 889523592379) mod 2^40) >> 28      large, 0..4095

With "four", equal words have equal entry numbers, so an unwritten entry can never lead to a match with position 0, and it does
not matter what it holds; only the new rule after a match makes use of it. With "five" it matters: if the first four
bytes agree with those at position 0 and the fifth does not, the entry may be an unwritten one, and position 0 matches.

A position is a **candidate** for p if the entry for p holds it. It **matches** if

- it is at most 65535 before p, and
- its four bytes equal the four at p.

A small input needs no test of the distance.

## Search

A is the acceleration: 1 for all functions but `LZ4_compress_fast`. A value below 1 counts as 1. From v1.9.3 on, one above
65537 counts as 65537. Before that there is no limit (values from 2^25 on overflow; not covered).

A search from s probes p(0) = s, p(1), p(2), ... with

    p(1)   = p(0) + 1
    p(k+1) = p(k) + A + (k-1)/64        for k >= 1

So for A = 1 the first 65 gaps are 1, the next 64 are 2, the next 64 are 3, and so on without limit. For A = 3 the gaps are 1,
then 64 times 3, 64 times 4, and so on. Every search starts anew, with k = 0.

For each k:

1. If p(k+1) > Z, the search ends **without probing p(k)**. Z is n - 11, or n - 12 before v1.8.2.
2. Take the candidate q from the entry for p(k), and set the entry to p(k).
3. If q matches, the match is found. Otherwise go on with k + 1.

Note that it is the next probe that is held against Z, so with large gaps the end of the input is passed over
sooner. Only probed positions are entered, not the ones stepped over. A probe enters its position whether or not it matches.

**Backwards.** A match found by a search, at p with candidate q, is extended backwards: while p is above the anchor, q is above 0,
and b[p-1] = b[q-1], both go down by one. The distance does not change.

### r116

There is no acceleration, and the first gaps are

    p(k+1) = p(k) + (67+k)/64           for k >= 0

that is 61 gaps of 1 in place of 65, then 64 of 2, 64 of 3, and so on. All else is as in r118.

## Match

The length is the number of equal bytes from q and p on, but the match may not go beyond position n - 6: with L the length,
p + L <= n - 5. Overlap (length above distance) is allowed. There is no other limit. At least 4 bytes are always there.

## After a match

e is the end of the match, at most n - 12 here (outline, step 6).

**Old rule** (r116 to v1.10.0)

1. Enter position e - 2.
2. Take the candidate q from the entry for e, and set the entry to e.
3. If q matches, there is a match at e.

**New rule** (v1.11.0)

1. Take r from the entry for e - 1, and set the entry to e - 1.
2. If e - (r+1) <= 65535, and the **eight** bytes from r + 1 on equal the eight from e on, then q = r + 1.
   Otherwise q is the entry for e.
3. Set the entry for e to e.
4. If q matches (four bytes, distance), there is a match at e.

In the new rule:

- The entry for e is read after e - 1 was entered, so if both have the same number, q is e - 1.
- An unwritten entry in step 1 is r = 0, and so gives position 1 to compare with.
  ([32-bit](#32-bit-machines) with a large input is different.)
- Position r + 1 need not have been entered itself. The candidate of the entry for e is not looked at if r + 1 passes, even if it is nearer or would give a
  longer match.
- The eight bytes may include b[n-5], which a match cannot. That changes nothing in the rule.
- e - 2 is not entered.

In both rules:

- The match at e is not extended backwards, and has no literals. The length is found as for any other.
- No other position inside a match is entered.
- If there is no match, the next search starts at e + 1, with gaps from k = 0.

## Encoding

A block is a series of sequences; the last one has literals only.

**A match** of length L at distance D with R literals before it:

1. a token: 16*min(R, 15) + min(L - 4, 15)
2. if R >= 15, R - 15 as an extended number
3. the R literals
4. D, low byte first, 2 bytes
5. if L - 4 >= 15, L - 19 as an extended number

**The last literals**, R of them: a token 16*min(R, 15), the extended number if R >= 15, the literals.

**Extended number** x >= 0: x/255 bytes of 255, then the byte x mod 255. So 255 is written as 255, 0.

Nothing else is written: no header, size or checksum. All releases write the same encoding.

## Limited output

`LZ4_compress_default`, `LZ4_compress_fast` and `LZ4_compress_limitedOutput` with an output size C give the bytes described here if
they fit in C, and otherwise 0 (failure). The tests on the way never fail an output that fits exactly, and a size near the limit never changes
a byte. This holds for all releases. Partial output comes only from the functions in SPEC-DESTSIZE.md.

n + n/255 + 16 bytes are always enough (the library's bound).

## 32-bit machines

Little-endian, 4-byte pointers and registers. The entry number is always "four", with the two table sizes as above.

In v1.11.0, for a **large** input, an unwritten entry in step 1 of the new rule gives nothing to compare with: q is then the entry for e. For
a small input r is 0, as on 64-bit.

There is no other difference. So for small inputs, all behaviours but r129 are the same on 32 and 64 bits, and r116 and r118 are at all sizes.

Builds of r116 to r124 for 32 bits by recent compilers can be broken: with optimisation at the usual level, GCC 15 makes
libraries that crash or write other bytes, because the source breaks the language's aliasing rules. Turned off
(`-fno-strict-aliasing`), or without optimisation, they write what is described here.

The x32 ABI of x86-64 (32-bit pointers, 64-bit registers) is r118 up to v1.7.3. From v1.7.4 on it should use "five" for large inputs, with unwritten entries that never
match. That is from reading only.

## Big-endian machines

"Four" takes the word with the first byte highest: w = 2^24*b[p] + 65536*b[p+1] + 256*b[p+2] + b[p+3]. The rest of the formula is the same.

"Five" (64-bit only):

| behaviour | value | entry number |
|---|---|---|
| r129 | V = the five bytes b[p+3]..b[p+7], the first one highest | ((V * 889523592379) mod 2^40) >> 27 small, >> 28 large |
| v1.7.3 and later | V = the five bytes b[p]..b[p+4], the first one highest | ((V * 11400714785074694791) mod 2^64) >> 52 |

Yes, r129 leaves out the first three bytes. So equal entry numbers say nothing about the four bytes compared, and an unwritten entry can offer position 0
more often; the rules are the same.

Everything else is as on little-endian machines. A compile-time option of v1.10.0 and later makes "four" the little-endian one.

r118 to r122 do not work on 64-bit s390, for the reason in the next section: they write lengths that are too long, so their output does not decompress to the
input. Checked on s390x: all other releases, against the above.

## 64-bit ARM, r118 to r124

r118 to r124 know 64-bit machines from a list of names. On one that is missing they compare eight bytes at a time, but look
only at half of the result. 64-bit ARM is missing from all seven. (x86-64, 64-bit PowerPC and Itanium are in all. r116 and r117 ask for the size of a pointer
type, and r125 and later too, so they are right everywhere.)

The effect is on the match length only. Let L be the length as above. With x = L - 4, if x mod 8 is 5, 6 or 7, and

    p + 4 + 8*(x/8) + 8 <= n - 5

then the length is less: x is 8*(x/8) + 4. (The last eight bytes compared must lie within the limit.) The match ends there, and all
goes on from its end as usual. The output is valid. Seen with builds by Clang and GCC; it depends on what the compiler makes of an undefined operation.

Little such data will exist: iOS and Android of 2014, and other early 64-bit ARM systems.

## Small cases and consequences

- n = 0 gives 0. n = 1..12 is one literal run: n + 1 bytes.
- The first byte is always a literal, so the first token is 16 or more.
- The last match starts at n - 12 at the latest. Before v1.8.2 only the test after a match gets there; a search gets to n - 13. The last 5 bytes are always literals.
- The shortest input that can have a match has 14 bytes before v1.8.2, and 13 from then on.
- One byte repeated n times, n >= 13 (14 before v1.8.2), is one literal, a match of n - 6 at distance 1, and 5 literals.
- An input without a match takes n + 1 bytes up to n = 14, and n + 2 + (n-15)/255 beyond.
- The behaviours agree always for n <= 12. For inputs with few matches they agree often.
- r118 and v1.7.3 always agree if n <= 65546 (with A = 1), and at any size on 32 bits.
- Only r129 looks at five bytes in a small input. A repeat of exactly four bytes is mostly missed by it.

## What it does not depend on

Checked by reading, and by building every release for x86-64, 64-bit ARM, 32-bit x86 and s390x: previous contents of the memory used (the table is
cleared for each input), addresses and alignment, unaligned access allowed or not, where the table is kept, the size of the output buffer. Speed-related differences
between releases, such as how lengths are compared or bytes copied, have no effect.

The table size can be set when building the library (2^14 bytes by default, and in all that is said here). The largest distance too, from v1.9.0 on. A library built with
other values writes other bytes.

**Reused state.** `LZ4_compress_fast_extState_fastReset` (from v1.8.2) keeps the table of the input before, and rejects what is left in it. Its output is that of a new
state. The .lz4 frame functions use it.

## Examples

Input as text, `a*13` being 13 times the letter a; output in hex, with a space between sequences. The same on 64-bit and 32-bit machines but
for r129, which on 32 bits is r118. A = 1.

| input | behaviour | output |
|---|---|---|
| empty | all | `00` |
| `a*12` | all | `c0616161616161616161616161` |
| `a*13` | to v1.7.3 | `d061616161616161616161616161` |
| | v1.8.2, v1.11.0 | `1361 0100 506161616161` (one sequence and the last literals) |
| `a*14` | all | `1461 0100 506161616161` |
| `a*40` (length 34: 15 and 15) | all | `1f61 0100 0f 506161616161` |
| 270 zero bytes, `0123456789` (length 269: 15, 250) | all | `1f00 0100 fa a030313233343536373839` |
| `abcdefghijklmnabcdefghijklmn` | all | `e56162636465666768696a6b6c6d6e 0e00 506a6b6c6d6e` |
| bytes 1 to 15, twice, `xyzuvw` (15 literals) | all | `fb00 0102030405060708090a0b0c0d0e0f 0f00 6078797a757677` |
| `baaaaabbbcaaaba` (4 bytes at 2 that are at 1; found with "four" only) | all but r129 | `206261 0100 90626262636161616261` |
| | r129 | `f000 626161616161626262636161616261` |
| `aaaaabaabaabaabbac` | v1.8.2 | `1061 0100 1362 0300 506162626163` |
| | the others | `1061 0100 d062616162616162616162626163` |
| `abababbbbbababbbba` | to v1.8.2 | `206162 0200 c0626262626162616262626261` |
| | v1.11.0 | `206162 0200 00 0100 806162616262626261` (second match at once) |
| `aaaaabababaabaabaa` | to v1.8.2 | `1061 0100 d062616261626161626161626161` |
| | v1.11.0 | `1061 0100 1162 0200 7061626161626161` |

In these outputs a further space sets off the distance and the length number; it is for reading only.

The gaps of r116: the digits, the capital letters, the small letters (62 bytes), then `-5678+!#%&()*,./`. The four bytes `5678` at 63 are found by a search
with 65 gaps of 1, but r116 goes from 62 to 64.

- r118, v1.7.3, v1.8.2, v1.11.0: `f030`, the first 63 bytes, `3a00`, `b02b2123252628292a2c2e2f`
- r116: `f03f`, all 78 bytes. (r129 the same, as only four bytes repeat.)
