# LZ4 HC, hash-chain levels: behaviour

What an encoder must reproduce to give the same bytes as LZ4 HC (`LZ4_compressHC`, `LZ4_compressHC2`,
`LZ4_compress_HC`) at the levels that use hash chains with three-match selection, r116 to v1.11.1. Described from
reading and experiment, not code. One input at a time, enough room for the output, no history: for the rest see
[SPEC-HC-DICT.md](SPEC-HC-DICT.md). The levels that are not hash chain are in [SPEC-MID.md](SPEC-MID.md) (1 and 2 since
v1.10.0) and [SPEC-OPT.md](SPEC-OPT.md) (10 to 12, by release).

n is the input length, b[i] its bytes. Distances count back from the current position, 1 being the previous byte.
`/` rounds down.

The output is a function of the input and the level.

## Behaviours

| behaviour | releases | differs from the next in |
|---|---|---|
| r116 | r116 to r123 | [short runs](#r116) |
| r124 | r124 | levels; [backward extension](#r124-and-r125) |
| r125 | r125 to r127 | default level; backward extension |
| r128 | r128 to r131 | [floor of the second search](#r128) |
| v1.7.3 | v1.7.3 to v1.8.0 | [repeated bytes](#v181), at levels 8 and 9 only; levels |
| v1.8.1 | v1.8.1, v1.8.1.2 | repeated bytes, at levels 8 and 9 only; [margin](#margin) |
| v1.8.2 | v1.8.2 | [a bug](#v182), level 9 only |
| **v1.8.3** | v1.8.3 to v1.11.1 | |

The text describes v1.8.3; [the older ones](#older-behaviours) follow as differences.

### Levels

N is the number of candidates a search may look at. "opt" and "mid" belong to the other documents. A level above the last
column is the same as the last column.

| level | r116 | r124 | r125 | r128 to v1.7.4.2 | v1.7.5 | v1.8.0 | v1.8.1 to v1.9.4 | v1.10.0 on |
|---|---|---|---|---|---|---|---|---|
| below 0 | [undefined](#undefined-levels) | [undefined](#undefined-levels) | as 8 | as 9 | as 9 | as 9 | as 9 | as 9 |
| 0 | 256 | as 8 | as 8 | as 9 | as 9 | as 9 | as 9 | as 9 |
| 1 | 1 | 2 | 1 | 1 | 1 | 1 | **2** | mid |
| 2 | 2 | 4 | 2 | 2 | 2 | 2 | 2 | mid |
| 3 | 4 | 8 | 4 | 4 | 4 | 4 | 4 | 4 |
| 4 | 8 | 16 | 8 | 8 | 8 | 8 | 8 | 8 |
| 5 | 16 | 32 | 16 | 16 | 16 | 16 | 16 | 16 |
| 6 | 32 | 64 | 32 | 32 | 32 | 32 | 32 | 32 |
| 7 | 64 | 128 | 64 | 64 | 64 | 64 | 64 | 64 |
| 8 | 128 | 256 | 128 | 128 | 128 | 128 | 128 | 128 |
| 9 | 256 | 512 | 256 | 256 | 256 | 256 | 256 | 256 |
| 10 | 512 | 1024 | 512 | 512 | **32768** | **4096** | opt | opt |
| 11 | 1024 | 2048 | 1024 | 1024 | opt | opt | opt | opt |
| 12 | 2048 | 4096 | 2048 | 2048 | opt | opt | opt | opt |
| 13 to 16 | 2^(level-1) | 2^level | 2^(level-1) | 2^(level-1) | as 12 | as 12 | as 12 | as 12 |
| last column | 17: 65536 | 16 | 16 | 16 | 12 | 12 | 12 | 12 |

(r125 stands for r125 to r127; r116 for r116 to r123.) The functions without a level use level 0. So the default is 256
candidates in every release but r125 to r127, where it is 128.

`LZ4_compress_HC` appeared in r129; before it there are `LZ4_compressHC`, `LZ4_compressHC2` and their variants, which remain
as other names for the same thing. The variants with a caller's state give the same bytes: they set it up first. (`fastReset`
too, see [SPEC-HC-DICT.md](SPEC-HC-DICT.md#kept-state).)

## Encoding

The stream is the ordinary LZ4 block. A **sequence** is a run of literals and a match (length >= 4, distance 1..65535); the
stream is sequences, then a last run of literals without a match. The shortest form is always used:

- token: 16 * min(R, 15) + min(L - 4, 15), R the number of literals, L the match length
- if R >= 15: (R - 15)/255 bytes 255, then the byte (R - 15) mod 255
- the literals
- the distance, 2 bytes, low byte first
- if L >= 19: (L - 19)/255 bytes 255, then the byte (L - 19) mod 255

The last run has L's half of the token 0 and stops after the literals. It is always there: n = 0 gives the single
byte 00. An input that ends in a match cannot occur, as a match ends at n - 5 at the latest.

If n < 13 the whole input is the last run. An input above 2113929216 bytes gives 0 (nothing) from v1.8.0 on.

## Search

**Hash.** w(p) = b[p] + 256*b[p+1] + 65536*b[p+2] + 2^24*b[p+3], and

    H(p) = ((w(p) * 2654435761) mod 2^32) >> 17        (0..32767)

**Predecessor.** pred(p) is the nearest position before p with the same H. Every position counts, whether it became a literal,
the start of a match or its inside. Nothing else about the past matters: no position is ever forgotten or skipped. (The
library enters positions late, but always all before p by the time it searches at p. Links longer than 65535
are cut, which has no effect, as nothing that far is reachable.)

**The search S(p, f, L)** looks for a match that covers p, starts no earlier than the **floor** f (f <= p), and is longer than L.

The candidates are q = pred(p), pred(q), and so on, while

- q >= max(0, p - 65535), and
- fewer than N candidates were looked at. All count, including those whose four bytes differ from p's (hash
  collisions) and those that do not improve anything.

A candidate whose four bytes equal p's gives a match with

- forward length k: the number of equal bytes from q and p on, but p + k <= n - 5
- backward length j: the number of equal bytes before q and p, but p - j >= f and q - j >= 0

that is, start p - j, length j + k, distance p - q. It replaces the best so far if its length is **greater**; the best so far starts at L. So of
equal lengths the nearest candidate wins, wherever it starts. The result is the best match, or nothing if none is longer than L.

At level 9 [repeated bytes](#repeated-bytes) changes the order of candidates.

### Repeated bytes

Only at level 9 (N = 256). It applies after a candidate q has been looked at, if

- pred(q) = q - 1, and q - 1 >= max(0, p - 65535), and
- the four bytes at p are the same byte c, and so are the four at q - 1.

Then let

- S = the number of bytes c from p on, up to n - 5
- F = the number of bytes c from q - 1 on, up to n - 5 (this can run on past p)
- B = the number of bytes c before q - 1, counting no position below max(0, p - 65535)

and the next candidate is not q - 1 but

- if B + F >= S and F <= S: **q - 1 + F - S**, the position from which the older run is exactly as long as the
  one at p. (It can be q - 1 itself.)
- otherwise z = q - 1 - B, the earliest reachable position of the older run:
  - in a search with f < p: **z** is the next candidate.
  - in a search with f = p: a match at distance p - z of length min(B + F, S) is considered at once, by the same rule "greater
    than the best so far". It costs nothing of N. The next candidate is **pred(z)**.

Skipped candidates do not count towards N.

A run is of one byte value only; "abababab" is nothing special.

## Selection

Three matches are kept at a time. A match X has a start s(X), a length l(X), a distance and an end e(X) = s(X) + l(X).
Writing X means one sequence: everything after the last written match up to s(X) as literals, then X.

### Margin

M = n - 12. No search is made for a position p > M, nor after a match X that has e(X) > M.

### Outer search

At position p, starting at 0:

- p > M: write the rest as the last run. Done.
- A = S(p, p, 3). If there is none, go on at p + 1. (No acceleration: every position is tried.)
- Otherwise set the **spare** G = A and go to step 1.

### Step 1: is there something longer at the end of A?

If e(A) <= M, B = S(e(A) - 2, s(A), l(A)). The floor is A's start, so B may start at the same place or anywhere up to 2
before A's end.

1. No B (none found or none looked for): write A, and return to the outer search at e(A).
2. If s(G) < s(A) and s(B) < s(A) + l(G): A becomes G again. (The test uses A's start with G's length.)
3. If s(B) - s(A) < 3, with A as it is after 2: A is dropped. B becomes A, G stays, and step 1 is repeated.
4. Otherwise go to step 2.

### Step 2: is there something longer at the end of B?

Now s(A) + 3 <= s(B), and B is longer than A was when it was found.

**Shift.** With g = s(B) - s(A), if g < 18, let t be the least of l(A), 18 and g + l(B) - 4. If t > g, take t - g bytes from B's
front: its start goes up and its length down by that, its distance and its end stay. (This lets A keep up to 18 bytes, the most that needs no
length byte, while B keeps at least 4.)

If e(B) <= M, C = S(e(B) - 3, s(B), l(B)), with the shifted B.

1. No C: cut A to end at s(B) if it reaches past it, write A, write B, and return to the outer search at e(B).
2. s(C) < e(A): B is dropped. C becomes B, and step 2 is repeated from its beginning, with the shift.
3. e(A) <= s(C) < e(A) + 3: there is no room for B. If s(B) < e(A), take e(A) - s(B) bytes from B's front; if fewer than 4
   are left (possibly none or less), B becomes a copy of C. Write A at its full length. Then G = B, A = C, and go to step 1.
4. Otherwise cut A to end at s(B) if it reaches past it, and write A. B becomes A, C becomes B, and step 2 is repeated from its beginning.

In 2 and 3, e(A) is the end of the uncut A.

After 3, G starts at or before A and is only used by step 1's second rule: it can come back if A turns out to be a stepping
stone. After a copy, G = A and it cannot.

A written match never has fewer than 4 bytes, and the matches written never overlap.

## Older behaviours

Each has all the differences of those above it in this list, except where it says otherwise. So the floor s(A) + 1 of [r128](#r128), the margin n - 13 and
the absence of "repeated bytes" also hold for r124, r125 and r116.

### v1.8.2

One bug, at level 9 and in a search with f = p only. In [repeated bytes](#repeated-bytes) the condition is q - 1 >= 0 instead of
q - 1 >= max(0, p - 65535); B still counts nothing below max(0, p - 65535). So with q = p - 65535 a match at distance **65536** can be taken, and it is written as
distance 0. That happens if a run of exactly five c starts at p - 65536, a longer one at p, and no match of 5 was found nearer. It survives the
selection if the run at p is of 6 bytes. The stream is invalid. As it does not decode, nobody can be keeping it: use v1.8.3.

### v1.8.1

- **Margin.** M = n - 13. In step 1 and step 2 the comparison is with the same M. So a match needs n >= 14.
- **Repeated bytes** applies at level 8 (N = 128) too. The "otherwise" case has no early match, whatever f is: the next
  candidate is z.

### v1.7.3

- No "repeated bytes" at any level. The predecessors are simply followed.

### r128

- In step 1 the floor is s(A) + 1 instead of s(A). B cannot start where A does. This changes the output only where N cut a search short.

### r124 and r125

The library mistakes the floor for the limit of the *source* of a backward extension. A candidate q in S(p, f, L) is extended backwards only if
q > f, and then only while q - j >= f as well as p - j >= f. So a match is extended only if it overlaps
itself or nearly: usually j = 0 and the match starts at p.

The floor f itself is as in r128: s(A) + 1 in step 1, s(B) in step 2.

r124 and r125 differ in the levels only.

### r116

From r128: with its floor s(A) + 1 in step 1, but backward extension is not limited as in r124. The outer search, S(p, p, 3), and only it, treats a close first
candidate q = pred(p) with p - q <= 4 specially:

- It does not count towards N. (So such a search can look at N + 1.) Its four bytes are compared as usual.
- If the four bytes are equal, let D = p - q and K be this candidate's length, k. For every x from p to p + K - 4, pred(x) is **x - D** from now on,
  even if a nearer position has the same H. The next x takes the nearest again.

The second point matters only if two of the different groups of four bytes in a pattern of period 3 or 4 have the same H (it never happens
with period 2), which is rare: roughly one pattern in 5000 of random bytes. Then it hides positions, not only from the search at p, but from every
later one that comes through the run: following x - D passes over the other group for good.

## Undefined levels

Negative levels in r116 to r124 shift by a negative number. On x86 and 64-bit ARM, as compiled here, level v gives
N = 2^((v - 1) mod 32) in r116 and 2^(v mod 32) in r124, which for small negative v is more than any search can use. Do not rely on it.

## Small cases and consequences

- n = 0: 00. n = 1..12: one run, n + 1 bytes. The smallest input with a match is 13 bytes, 14 before v1.8.2.
- The last run is never shorter than 5 bytes, unless n is. No match starts after n - 12 (n - 13 before v1.8.2) in the
  outer search; one found by the second and third search still starts there or earlier.
- 32 equal bytes: 1 literal, a match of 26 at distance 1, 5 literals.
- Position 0 is always a literal.
- At most n + n/255 + 16 bytes are written.
- Limited output: a capacity below that bound gives the same bytes if they fit, and 0 if not. It never gives anything else.

## What it does not depend on

Checked by reading, and by building for 64-bit and 32-bit ARM and x86 and for s390x: word size, alignment and address of the
input, unaligned access, compiler options (heap or stack), contents of memory.

**Byte order does matter.** On a big-endian machine w(p) has b[p] highest: 2^24*b[p] + 65536*b[p+1] + 256*b[p+2] + b[p+3]. That
changes which positions collide, and so which candidates are among the first N. The bytes are often the same all the same, the more so the
higher the level and the smaller the input. (Of 1500 compressible blocks of 4096 bytes, level 3 gave the same for 1233.) Everything else is equal.

## For the other documents

The optimal-parsing levels since v1.8.1 use the search S(p, f, L) with f = p, with "repeated bytes" always on (the v1.8.1 form in v1.8.1, the
v1.8.2 form with its bug in v1.8.2, the v1.8.3 form later), and add two things to it.

**Sparser chains** (v1.8.2 on). After a candidate q was looked at, if it became the best so far (it was strictly longer) and q + best <= p: a longer match must also match at
every later position of this one, so any of their chains will do. For the offsets i = 0, 1, 2, ... up to best - 4, let d(i) = (q + i) - pred(q + i), at most
65535. Take the greatest d(i), the lowest i among equals. If it is greater than 1, i is the search's new **chain offset**, the next
candidate is q - d(i), and "repeated bytes" is not considered. If all are 1, nothing changes.
From v1.9.2 on not all offsets are looked at: from each offset to the next the step is 1 + c/16, c being the number of offsets looked at before
this one since the start or since the last new greatest, not counting that one. (A new greatest resets c for the next offset, not for its own step.)

When a chain offset o other than 0 is in force, "repeated bytes" is off, and the plain next candidate is q - d(o), not pred(q).

**Favouring decompression speed** (v1.8.2 on, if asked for). A candidate at a distance below 8 counts towards N but is not looked at. The
hash-chain levels ignore the setting.

With an [external history](SPEC-HC-DICT.md) a candidate in that history also triggers the sparser chain if it only equals the best. (In the input and
in a history directly before it a tie does not. The one exception is a match that ends at n - 5, where nothing longer can follow.)

## Examples

Hex; `|` separates sequences. In the inputs `a*500` is 500 times the letter a. All were produced by the library. A row holds for the releases
from the one named up to the next one named; rows begin at the oldest release shown.

| input | level | from | output |
|---|---|---|---|
| empty | all | r116 | `00` |
| `a*12` | all | r116 | `c0 61 61 61 61 61 61 61 61 61 61 61 61` |
| `a*13` | all | r116 | `d0 61 61 61 61 61 61 61 61 61 61 61 61 61` |
| | | v1.8.2 | `13 61 01 00 \| 50 61 61 61 61 61` |
| `a*14` | all | r116 | `14 61 01 00 \| 50 61 61 61 61 61` |
| `a*32` | all | r116 | `1f 61 01 00 07 \| 50 61 61 61 61 61` |
| `abcdefgh_bcdefghijk_abcdefghijklmnop` | 9 | r116 | `93 61 62 63 64 65 66 67 68 5f 08 00 \| 44 69 6a 6b 5f 14 00 \| 80 69 6a 6b 6c 6d 6e 6f 70` |
| `12345_345678_1234567890abc` (step 1, 3) | 9 | r116 | `d1 31 32 33 34 35 5f 33 34 35 36 37 38 5f 0d 00 \| 80 36 37 38 39 30 61 62 63` |
| `cdef;abcdxy;cdefgh;fghijklm;abcdefghijklm;vwxyz` (step 2) | 9 | r116 | `c0 63 64 65 66 3b 61 62 63 64 78 79 3b 0c 00 \| b1 67 68 3b 66 67 68 69 6a 6b 6c 6d 17 00 \| 00 12 00 \| b0 69 6a 6b 6c 6d 3b 76 77 78 79 7a` |
| `ehebabhehehebabcdcdefvwxyz` | 8 | r116 | `92 65 68 65 62 61 62 68 65 68 09 00 \| b0 63 64 63 64 65 66 76 77 78 79 7a` |
| | | r124 | `a1 65 68 65 62 61 62 68 65 68 65 09 00 \| b0 63 64 63 64 65 66 76 77 78 79 7a` |
| | | r128 | as r116 |
| `abcdef.abcdabcdeabcdvwxyz` (a close first candidate) | 1 | r116 | `70 61 62 63 64 65 66 2e 07 00 \| 01 0b 00 \| 90 61 62 63 64 76 77 78 79 7a` |
| | | r125, to v1.8.0 | `70 61 62 63 64 65 66 2e 07 00 \| 00 04 00 \| a0 65 61 62 63 64 76 77 78 79 7a` |
| | | v1.8.1, to v1.9.4 | `70 61 62 63 64 65 66 2e 07 00 \| 01 0b 00 \| 90 61 62 63 64 76 77 78 79 7a` |
| `efghefghdefghefghaabcvwxyz` (the floor) | 1 | r128 | `40 65 66 67 68 04 00 \| 23 64 65 09 00 \| 90 61 61 62 63 76 77 78 79 7a` |
| | | v1.7.3 | `40 65 66 67 68 04 00 \| 14 64 09 00 \| 90 61 61 62 63 76 77 78 79 7a` |
| `defgh.babcde.efgh_devwxyz` (the margin) | 3 | v1.7.3 | `f0 0a 64 65 66 67 68 2e 62 61 62 63 64 65 2e 65 66 67 68 5f 64 65 76 77 78 79 7a` |
| | | v1.8.2 | `d0 64 65 66 67 68 2e 62 61 62 63 64 65 2e 0c 00 \| 80 5f 64 65 76 77 78 79 7a` |
| `a*500`, `b`, `a*500`, `vwxyz` (repeated bytes) | 9 | v1.7.3 | `1f 61 01 00 ff e1 \| 2f 62 61 01 00 ff e1 \| 50 76 77 78 79 7a` |
| | | v1.8.1 | `1f 61 01 00 ff e1 \| 1f 62 f5 01 ff e2 \| 50 76 77 78 79 7a` |
| the same | 8 | v1.8.1 | `1f 61 01 00 ff e1 \| 1f 62 f5 01 ff e2 \| 50 76 77 78 79 7a` |
| | | v1.8.2 | `1f 61 01 00 ff e1 \| 2f 62 61 01 00 ff e1 \| 50 76 77 78 79 7a` |
