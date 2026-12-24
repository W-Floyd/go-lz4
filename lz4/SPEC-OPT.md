# LZ4_compress_HC, levels 10 to 12 (optimal parsing): behaviour

What an encoder must reproduce to give the same bytes as the levels of the LZ4 library that weigh whole paths
of sequences instead of taking matches as they come. Described from reading and experiment, not code.
The stream is that of [FORMAT.md](FORMAT.md). The levels below, and levels 10 and up of the releases that have no such parser,
are in [SPEC-HC.md](SPEC-HC.md).

n is the input length, b[i] its bytes, `/` rounds down. A *run* is a run of literals.

## Which release does what

A level below 1 is level 9, one above the highest is the highest.

| release | level 10 | level 11 | level 12 | higher |
|---|---|---|---|---|
| up to v1.7.4.2 | SPEC-HC.md | SPEC-HC.md | SPEC-HC.md | up to 16, SPEC-HC.md |
| v1.7.5 | SPEC-HC.md, 32768 candidates | [tree](#tree) | tree | as 12, but [no match at all](#level-13-of-v175) |
| v1.8.0 | SPEC-HC.md, 4096 candidates | tree | tree | as 12 |
| v1.8.1, v1.8.1.2 | [v1.8.1](#v181) | v1.8.1 | v1.8.1 | as 12 |
| v1.8.2 | [v1.8.2](#v182-to-v191) | v1.8.2 | v1.8.2 | as 12 |
| v1.8.3, v1.9.0, v1.9.1 | [v1.8.3](#v182-to-v191) | v1.8.3 | v1.8.3 | as 12 |
| v1.9.2, v1.9.3, v1.9.4, v1.10.0 | [v1.9.2](#v192-to-v1100) | v1.9.2 | v1.9.2 | as 12 |
| v1.11.0, v1.11.1 | [v1.11.0](#v1110) | v1.11.0 | v1.11.0 | as 12 |

Within a row the releases are the same for one input at a time. With a dictionary there are more
differences: [Dictionary and chained blocks](#dictionary-and-chained-blocks).

The parameters, from v1.8.1 on:

| | level 10 | level 11 | level 12 |
|---|---|---|---|
| candidates per search, A | 96 | 512 | 16384 (v1.8.1: 8192) |
| sufficient length, G | 64 | 128 | 4095 |
| v1.11.0 with speed favoured: candidates of a small search, A' | 1 | 2 | 64 |

**Favouring decompression speed** is a setting of the stream (LZ4_favorDecompressionSpeed, and a field of the
frame preferences), from v1.8.2 on, off by default. It matters to these levels only. LZ4_compress_HC cannot set it. It is called
"speed" below. Some calls [switch it off again](#what-switches-speed-off).

## v1.11.0

### Outline

Nothing is searched beyond position n - 12, and no match goes beyond n - 5: E = n - 5. So with n below 12 the output is one run,
and with n = 12 too, for want of candidates at 0.

p is the position, a the end of the last match (0 at first), so p - a literals are pending.

1. If p > n - 12, stop: the bytes from a on are the last run.
2. Search at p (below), with A and a floor of 3. Nothing found: add 1 to p, go to 1.
3. The match is longer than G: emit it, with its literals. p and a are its end. Go to 1.
4. Otherwise open a window at p, which gives a list of literals and matches, starting at p. Emit the matches, each with
   the literals pending before it. p is the end of the list, a the end of its last match. Go to 1.

A list of this version always ends in a match.

### Hash and links

w(i) is the four bytes at i as a number, first byte lowest (but see [Machine](#machine)). Two positions are in the same class if
((w * 2654435761) mod 2^32) >> 17 is the same for both, a value of 15 bits.

link(i) is the distance from i to the nearest earlier position of the same class, and 65535 if there is none or if it is farther.

Every position before the one searched counts, searched itself or not, inside a match or not. So links are a property of the
input alone. (The library keeps them in a table of 65536 entries, which is enough for the distances in use.)

### Search

A search at p has a number of candidates it may look at, and a floor: only a match longer than the floor counts. It gives the
longest match found, and among equals the first found.

best starts as the floor, k as 0, and q as the nearest earlier position in the class of p. While q is not less than
0 or p - 65535, and candidates are left, q is a candidate, and uses up one:

1. **Compare.** m is the number of equal bytes from q and p on, up to E; it counts as 0 if less than 4.
   With speed, m is 0 if p - q < 8.
2. **If m > best**, then best = m, and the match is at distance p - q. If also q + m <= p (no overlap), look at
   link(q + i) for i from 0 to m - 4, in the order below, for the largest link, the first one among equals. If it is more than 1,
   set k to its i, subtract that link from q, and go on with the next candidate. If it is 1, k stays what it was, and step 3 follows.
3. **Runs of one byte.** If link(q) is 1, and k is 0, and the four bytes at p are equal, and q - 1 is not less than 0 or
   p - 65535, and the four bytes at q - 1 are that byte too, let
   - S be the number of such bytes from p on, up to E,
   - F the number from q - 1 on, up to E,
   - B the number just before q - 1, going back no further than 0 and p - 65535.

   If F <= S and B + F >= S, q becomes q - 1 + F - S. Otherwise q becomes q - 1 - B; then if
   min(S, B + F) > best, that is the new best, at distance p - q, without a comparison and even if
   speed is on and the distance below 8; and then link(q) is subtracted from q. Either way, go on with the next candidate.
4. Otherwise subtract link(q + k) from q.

A new best from step 3 does not change k. k is never set back to 0 unless step 2 finds 0. (No input is known where setting it back in step 2 would matter.) An earlier end of the search is allowed
as soon as best reaches E - p.

**Order in step 2.** Not every i is looked at. A counter c starts at 16, i at 0. For each i: the next one will be i + c/16, then
c grows by 1, and if link(q + i) was a new largest, c is set back to 16. So the first 16 advances after each find are by 1, the
next 16 by 2, and so on, the advance from a find itself having been settled before it. "New largest" means more than the
largest so far, which starts as 1.

With speed on, the search's result is changed after this: a length of 19 to 36 becomes 18.

### Prices

Prices are in quarters of a byte. The price of r literals is 4 * r, plus 4 * (1 + (r - 15)/255) if r >= 15.
The price of a sequence of r literals and a match of m is 12 + the price of r literals, plus
4 * (1 + (m - 19)/255) if m >= 19. With speed on, a sequence costs 1 more.

### Window

The window has cells 0, 1, 2, ..., cell c for position p + c. A cell holds a price, how the position is reached (a
literal, or a match with its length and distance), and a number of literals, its *run*. Z is the farthest end of a match so far.

*Adding a match* of length M at distance d, found at cell c:

1. Let r be the run of cell c, and P the price of cell c - r, or 0 if r > c.
2. For m from 4 to M, the price of cell c + m by this match is P + the price of a sequence of r literals and a match of m.
   Write it to the cell (this price, match, length m, distance d, run 0) if
   the cell is beyond Z + 3, or the price is **less than or equal to** the cell's; with speed, only if less. If m = M was written
   and c + M > Z, Z becomes c + M. Z stays as it was until then, so the test uses the old one.
3. Write cells Z + 1, Z + 2, Z + 3, always: a literal, runs of 1, 2, 3, prices that of cell Z + 4, 8, 12.

Beginning: cells 0 to 3 are literals, with runs p - a, p - a + 1, ... and the prices of those runs. Z is 0. Add the first match at cell 0.

Then for c = 1, 2, ... while c < Z and p + c <= n - 12:

1. If the price of cell c + 1 is not more than that of cell c, go on to the next c.
2. With speed, if it is less than 4 more: if Z - c > 4, go on to the next c, else the search uses A' in place of A.
3. Search at p + c with a floor of 3. Nothing: next c.
4. If the match is longer than G, or c + its length is at least 4096, the window ends here: the list is the way to cell c, followed
   by this whole match.
5. Otherwise add the match at cell c.

If the loop ends without that, the list is the way to cell Z.

The way to a cell is read backwards: a cell that is a literal comes from the one before it, a match of length m from the cell m
before it. The distances and lengths are those in the cells at the end. Where the run of a cell and the
way to it disagree, because an earlier cell was rewritten, the run serves the prices and the way the output.

Only differences of prices count within a window. With hundreds of millions of pending literals the numbers pass 32 bits;
the library avoids that by an equivalent reduction.

### Small cases

`x*n` is n times the byte x.

- n <= 12: one run.
- `a*n`, n >= 13: one literal, a match at distance 1 up to n - 5, a last run of 5.
- With speed, `a*n` starts with two literals and a match at distance 2, as distance 1 is never compared and step 3 first applies at position 2.
  The match can be cut to 18, see [Examples](#examples).
- The last run is never shorter than 5, unless n is.
- At most n + n/255 + 16 bytes are written.
- Limited output: with a buffer smaller than n + n/255 + 16 the bytes are the same if they fit, and 0 is returned if not (all releases with these parsers).
- LZ4_compress_HC_destSize: the rule in [SPEC-HC-DICT.md](SPEC-HC-DICT.md#a-given-output-size) holds, applied to the sequences that these levels give for the whole input
  (checked from v1.8.1 on, at all three levels).

## v1.9.2 to v1.10.0

As v1.11.0, but for the window and what follows from it.

- **Prices** are in bytes: r literals cost r, plus 1 + (r - 15)/255 if r >= 15; a sequence costs 3 + that of its literals, plus 1 + (m - 19)/255 if
  m >= 19. Speed adds nothing to the price of a sequence. It does still turn "less than or equal" into "less" when adding a match,
  skip candidates nearer than 8, and turn lengths 19 to 36 into 18.
- **Run of a match cell.** A cell written by a match has as its run the r used in its price, that is, the literals *before* that match, not 0. When a
  match is added at a cell c that is itself the end of a match, r is nevertheless 0 and P the price of cell c.
  For a cell that is a literal: r is its run, P the price of cell c - r if c > r, else 0.
- **Literals after a cell.** Before a match is added at c (after the test of length, step 4; not for the first match, at cell 0),
  the cells c + 1, c + 2, c + 3 are tried as literals, in this order. With R the run of cell c, whether that is a literal or a match,
  the price for c + i is the price of cell c, less that of R literals, plus that of R + i literals.
  If it is **less** than the cell's price, the cell becomes a literal with that price and run R + i. (After a match, R counts
  literals of another run. That is a flaw, and it must be reproduced: such a cell later gives r = R + i.)
- **Which cells are searched, levels 10 and 11.** As step 1 there. The floor of the search is not 3 but Z - c, which can be 1 or 2: only a match that ends
  beyond Z counts.
- **Which cells are searched, level 12.** Cell c is passed over only if the price of cell c + 1 is not more than that of cell c **and** the price of cell
  c + 4 is less than that of cell c plus 3. The floor is 3.
- Step 2 of the loop, the small search, does not exist.
- The floor is compared with the length found before speed turns 19 to 36 into 18.

As far as could be found, the literals after a cell never win: tens of thousands of inputs, also with a library built for only 2 candidates, gave no case. It is not proven,
so the rule stands here. The run of a match cell is used for nothing else. If the rule did rewrite cell Z, the way to it would end in literals:
they stay pending, p goes on from the end of the list, and a is the end of the last match.

## v1.8.2 to v1.9.1

As v1.9.2, but in step 2 of the search every i from 0 to m - 4 is looked at. The largest link, and the first among equals, is then exact.

**v1.8.2** has besides a flaw that v1.8.3 mended. In step 3 of the search, the condition on q - 1 is only that it is not less than 0. If q is p - 65535, q - 1 is
too far, B is 0, and the new best, if any, has distance 65536. The library writes it as 0, which no decoder accepts. It is rare: a run of exactly five must start
at p - 65536, a longer one at p, and the price of one more literal must be 2 (p - a = 14, 269, ...), or a better way is found from p + 1. Such output is damaged,
so there is no use in reproducing it, but an encoder that wants the same bytes can.

## v1.8.1

As v1.9.2, but:

- A is 8192 at level 12.
- **Every search** and every match starts at n - 13 at the latest, not n - 12: in the outline, stop if p > n - 13, and in the loop p + c <= n - 13.
- Step 2 of the search only sets best. There is no change of chain, and k is always 0.
- In step 3, the case "otherwise" is only: q becomes q - 1 - B. It is the next candidate, compared like any other.
- There is no speed setting.

## Tree

Levels 11 and 12 of v1.7.5 and v1.8.0. The parser is of the same kind, the search is another one. w and the classes are as above.

| | level 11 | level 12 |
|---|---|---|
| candidates per search, A | 128 | 1024 |
| sufficient length, G | 128 | 4095 (v1.7.5: 4096) |
| positions not searched | never entered | entered |

### Tree search

Each class has a binary tree of positions, with a newest position as its root and up to two links at every position: to its *lower* and *higher* child.
The strings from two positions are compared byte by byte up to E, as far as they are equal; their next bytes, as unsigned numbers, decide.

Entering p makes it the new root of its class, and splits the old tree:

There are two open ends: L, at first the lower link of p, and H, at first the higher link of p. q starts at the old root. While q exists and is not less than 0 or
p - 65534, and candidates are left (A in all, one for each q):

1. m is the number of equal bytes from q and p on, up to E (it may be below 4).
2. If m is greater than the longest so far, which starts as 3, it is the longest, and (m, p - q) is appended to the list of matches found. If it is more than 4096, stop.
3. If p + m = E, stop.
4. If b[p + m] < b[q + m], q goes to the open end H, H becomes q's lower link, and the next q is what that link held.
   Otherwise q goes to the open end L, L becomes q's higher link, and the next q is what that held.
   If it held nothing, stop.

However it ends, both open ends are then made to hold nothing. So everything not yet reached at that moment is lost, q too if it stopped at 2 or 3.

The list has growing lengths, and the last is the longest. The farthest distance is 65534.

Unlike the chains of the other releases, the tree depends on which positions have been entered. Positions are entered in order, each
at most once. A search at p enters p. At level 12, all positions before p that have not been are entered first, in the same way
(their lists are dropped). At level 11 they are not, now or later.

### Window for the tree

p starts at 1, a at 0. Position 0 is entered at level 12 by the first search, and never at level 11. Searches are at p <= n - 13 only.

1. Search at p. An empty list: p + 1, and again.
2. If the longest is longer than G, emit it and go on from its end.
3. Otherwise there are cells as before, with prices in bytes, cell 0 a literal with run 0 and price 0. Prices are relative to the p - a literals pending:
   the *opening price* of r literals here is the price of p - a + r literals, less that of p - a.
   For each m from 4 to the longest, take the first match in the list at least that long, and write its distance to cell m with run 0
   and the price of a sequence with p - a literals, less that of p - a literals. Cells 1 to 3 have an infinite price. Z is the longest.
4. For c = 1, 2, ... up to Z:
   - *Literal.* If cell c - 1 is a literal, r is its run plus 1, and the price is that of cell c - r plus that of r literals if r < c,
     or the opening price of r literals if r = c. If cell c - 1 is a match, r is 1, and the price that of cell c - 1 plus 1.
     If that is **less** than the price of cell c, write it there, as a literal with run r.
   - If c = Z or p + c > n - 13, the loop ends.
   - Search at p + c. This is done at every cell. If the longest found is longer than G, the list is the way to cell c, then this match, and the window ends.
   - For each m from 4 to the longest, but not beyond cell 4096, with the first match in the list at least that long: if cell c is a literal with run r, the price is
     that of cell c - r plus that of a sequence of r literals and m if r < c, or 3 plus the opening price of r literals, plus the length bytes of m if r = c. If cell c is
     a match, it is the price of cell c plus that of a sequence of 0 literals and m. If c + m > Z, or the price is **less** than that of cell c + m,
     write it there with length m, that distance and run r (0 after a match). If c + m > Z, that is the new Z, and
     the cells jumped over, if any, have an infinite price.
5. The list is the way to cell Z, read backwards as above. It can end in literals.

Note that equal prices keep the older solution here, while from v1.8.1 on they take the newer.

v1.7.5 with G = 4096 takes a first match of exactly 4096 into the window, and v1.8.0 emits it at once.

The last run is as in all releases. With n <= 13 there is one run.

### Level 13 of v1.7.5

In v1.7.5, levels above 12 have the rules of level 12 but A = 0. Nothing is ever found, and the output is one run.

## Machine

The output is a function of the input, the level and the speed setting. 32-bit and 64-bit machines give the same (checked for x86 and ARM, both sizes), and
neither the address of the input, the compiler configuration nor old contents of memory matters. (With history elsewhere in memory there are two exceptions, both
damage or flaws of old releases: [Compare](#history-elsewhere) up to v1.9.3, and [the tree of v1.7.5](#the-tree-releases).)

Byte order does matter: on big-endian machines w has the first byte highest, 2^24*b[i] + 65536*b[i+1] + 256*b[i+2] + b[i+3]. Everything else is the same.
That puts other positions into the same class by accident. It shows seldom at these levels, as it takes a search that runs out of candidates, or a chain
changed because of such an accident (checked on s390x).

## Examples

Hex, `|` between sequences, all from the library, by LZ4_compress_HC, or with speed by a stream so set.

| input | level | speed | release | output |
|---|---|---|---|---|
| empty | 10 to 12 | either | all | `00` |
| `a*13` | 10 to 12 | off | v1.8.2 on | `13 61 01 00 \| 50 61 61 61 61 61` |
| | 10 to 12 | off | v1.8.1 | one run: `d0`, 13 times `61` |
| | 11, 12 | off | v1.7.5, v1.8.0 | the same |
| | 10 to 12 | on | all | one run |
| `a*32` | 10 to 12 | off | v1.8.1 on | `1f 61 01 00 07 \| 50 61 61 61 61 61` |
| | 12 | off | v1.7.5, v1.8.0 | the same |
| | 11 | off | v1.7.5, v1.8.0 | `2f 61 61 01 00 06 \| 50 61 61 61 61 61` |
| | 13 | off | v1.7.5 | one run: `f0 11`, 32 times `61` |
| | 10, 11 | on | all | `2e 61 61 02 00 \| 03 14 00 \| 50 61 61 61 61 61` |
| | 12 | on | v1.8.2 to v1.10.0 | `2d 61 61 02 00 \| 04 13 00 \| 50 61 61 61 61 61` |
| | 12 | on | v1.11.0 | `2e 61 61 02 00 \| 03 14 00 \| 50 61 61 61 61 61` |
| `a*60` | 10 to 12 | on | all | `2f 61 61 02 00 22 \| 50 61 61 61 61 61` |
| `cb`, `a*25` | 10, 11 | off | v1.8.1 to v1.10.0 | `3f 63 62 61 01 00 00 \| 50 61 61 61 61 61` |
| | 12 | off | v1.8.1 to v1.10.0 | `4e 63 62 61 61 01 00 \| 50 61 61 61 61 61` |
| | 10 to 12 | off | v1.11.0 | the same as the line above |
| | 11, 12 | off | v1.7.5, v1.8.0 | `3f 63 62 61 01 00 00 \| 50 61 61 61 61 61` |
| `dccabcabcaccabcaa` | 10 to 12 | off | v1.8.2 on | `51 64 63 63 61 62 03 00 \| 70 63 63 61 62 63 61 61` |
| | 10 to 12 | off | v1.8.1 | one run |
| | 11, 12 | off | v1.7.5, v1.8.0 | one run |
| `bbcccbcccbcccbcaccccacccbcaccccbcaccccabcc` | 12 | off | v1.11.0, v1.8.1 | `56 62 62 63 63 63 04 00 \| 66 61 63 63 63 63 61 0b 00 \| b0 62 63 61 63 63 63 63 61 62 63 63` |
| | 12 | off | v1.8.2 to v1.10.0 | `56 62 62 63 63 63 04 00 \| 65 61 63 63 63 63 61 0b 00 \| 03 07 00 \| 50 63 61 62 63 63` |
| | 11, 12 | off | v1.7.5, v1.8.0 | `56 62 62 63 63 63 04 00 \| 63 61 63 63 63 63 61 0b 00 \| 05 07 00 \| 50 63 61 62 63 63` |
| `bbccbbbbbbbccbbbbbabbbbabbb` | 10 to 12 | off | v1.8.1 on | `52 62 62 63 63 62 01 00 \| 03 09 00 \| 90 61 62 62 62 62 61 62 62 62` |
| | 11 | off | v1.7.5, v1.8.0 | `51 62 62 63 63 62 01 00 \| 04 09 00 \| 90 61 62 62 62 62 61 62 62 62` |
| | 12 | off | v1.7.5, v1.8.0 | `50 62 62 63 63 62 01 00 \| 05 09 00 \| 90 61 62 62 62 62 61 62 62 62` |
| | 10 to 12 | on | v1.11.0 | `95 62 62 63 63 62 62 62 62 62 09 00 \| 90 61 62 62 62 62 61 62 62 62` |
| | 10, 11 | on | v1.8.2 to v1.10.0 | `61 62 62 63 63 62 62 02 00 \| 03 09 00 \| 90 61 62 62 62 62 61 62 62 62` |

"All" with speed on means v1.8.2 on. The difference between v1.8.3 and v1.9.2 needs matches of more than 20 bytes and nested history; in a test it
appeared at levels 10 and 11 in 5 to 8% of inputs of 4096 bytes to 200000 of many kinds, and never at level 12.

## Dictionary and chained blocks

How a stream is fed, what of its history remains, and which calls lead to which case below is the same as for the hash-chain levels: [SPEC-HC-DICT.md](SPEC-HC-DICT.md).
This section says what these levels do with it, and is complete for loading a dictionary and for chained blocks. It counts positions from the start of the stream, where that document
counts from the start of the block; its P is what lies from c to s here, its E what lies from h to c.

Number all bytes of a stream through, dictionary first. A block goes from s to t, its history from h to s, at most the bytes that are still in reach. For a loaded dictionary
(LZ4_loadDictHC) that is its last 65536 bytes. The rules above hold with s in place of 0 as the first p and a, and t in place of n (E = t - 5, last search at t - 12, or t - 13 where that is the
rule), with "not less than 0" replaced by "not less than h" everywhere, and with links and classes over history and block together. Matches may start in the history and run
into the block.

So the first byte of a block can start a match. A block of exactly 12 bytes is searched at its first byte in v1.8.2 to v1.10.0, but not in v1.8.1 and v1.11.0.

What else changes depends on where the history lies in memory. A *piece* is a stretch of the stream that is contiguous in memory. c is the start of the piece that holds
the block; c = s if the block starts one. Further blocks that follow in place belong to the same piece, and c stays.

### History right in front of the block

The block follows the dictionary or the previous block in memory, and there is no older piece: h = c. **Nothing else changes**: it is a single input of which only the part from s on is encoded.
The last positions of a block, which were never searched, are in their classes for the next.

### History elsewhere

A block has started a new piece at c: the usual case for a loaded dictionary, for LZ4_saveDictHC, and for blocks that alternate between buffers. The history is then the piece that ends at c and
what the present one has before s; everything older is lost, and h is the start of the older of the two. (After LZ4_saveDictHC, what was saved is a piece of its own, at most 65536 bytes and at most the
piece it is taken from, and nothing before it is left. If a block overlaps the memory of the older piece, h moves up to the first byte of it that is not
overlapped, and to c if fewer than 4 bytes remain.)

**The last three positions** of the older piece, c - 3 to c - 1, belong to no class, and never will: no search finds them as nearest earlier position, and links pass over them.
But the search can read their link, in step 2 and step 4 (q + i or q + k can be one of them). What it reads is

| release | link of c - 3 to c - 1 |
|---|---|
| v1.11.0 | 0 |
| v1.9.3 to v1.10.0 | what the position 65536 before it had, if there was one in this stream; otherwise 0 |
| v1.8.2 to v1.9.2 | the same, but otherwise 65535 |

(The position 65536 before may itself be one of a former last three, and then has what that had; and so on back. In a state used again without being cleared, a former stream
stands in for "otherwise": the numbering goes on from its end with a gap of 65536.)

A 0 is never the largest link, and following it with step 4 looks at the same candidate again, until the candidates run out. A 65535 as the largest ends the search in effect.

**Compare** (step 1). For a candidate q in the last three positions, m is 0 from v1.9.4 on. Up to v1.9.3 the library compares four bytes there, of which the last one to three come from beyond the end
of the history's buffer. If they happen to equal those at p, m is 4, and if that match is used, the output is damaged. Such a q can only come from step 2 or 4 with k above 0. Taking m as 0 is
right in all other cases.

**Ties** (step 2, v1.8.2 on). For a candidate below c, step 2's change of chain is also made if m is *equal* to best (m is at least 4): best and the match stay, i runs from 0 to m - 4,
and the condition q + m <= p holds as before. For a candidate from c on, only if m > best, as before. It does not apply to v1.8.1, which has no change of chain.

**Runs** (step 3).

- v1.8.1 to v1.9.1: only within the present piece. The condition is q - 1 >= c, and B stops at c.
- v1.9.2 on: across the seam too, S, F and B counting as in one piece, F also past c and B also below it. But q - 1 must not be one of the last three positions, or
  the step does not apply. And if the new q, q - 1 + F - S or q - 1 - B, is one of the last three, it becomes c instead, and that is the next candidate; nothing else is done then (no new
  best, no link subtracted).

### Attached dictionary

LZ4_attach_HC_dictionary, v1.8.2 on, and what uses it. U is what the working stream holds before this block.

- U is 65536 bytes or more: the dictionary is dropped.
- U is empty, and the block has more than 4096 bytes: as a loaded dictionary elsewhere. In v1.11.0, that is for blocks of 4096 bytes or more at level 10, 2048 at level 11, 1024 at level 12.
  (From v1.10.0 on not if the dictionary's stream has level 1 or 2, see SPEC-HC-DICT.md.)
- Otherwise the search is done in the stream's own data first, as if there were no dictionary, h being its start. If candidates are left after it, the search goes on in the dictionary: q starts as
  the last position in the dictionary of the class of p, the classes being those of the dictionary alone, without its last three positions, and goes back by the dictionary's links. The distance counts as if the dictionary ended
  right before h. It goes on while that distance is not above 65535 and candidates are left, each q using up one. m counts up to the end of the dictionary only, and is a match if at least 4. If m > best it is the
  best. There is no change of chain here, no step 3, and speed does not exclude near ones.

When the stream's blocks are not contiguous, the dictionary is dropped at the first jump from v1.9.2 on. Before, it stays, and h is the start of the last piece, so that
from the second jump on its distances are too short by what was lost and the output is damaged.

### What switches speed off

A stream's setting stays over blocks, jumps, LZ4_saveDictHC, a change of level, LZ4_resetStreamHC_fast and LZ4_compress_HC_extStateHC_fastReset. It is off after

- LZ4_resetStreamHC, LZ4_compress_HC_extStateHC and LZ4_compress_HC_destSize, in all releases
- LZ4_loadDictHC up to v1.10.0. To have both, set it after loading. v1.11.0 keeps it.
- LZ4_resetStreamHC_fast or LZ4_compress_HC_extStateHC_fastReset after a compression that failed for lack of room, from v1.9.0 to v1.10.0. v1.11.0 and v1.8.x keep it.

When an attached dictionary is taken over (second case above), the stream has from then on, and for this block, the setting of the **dictionary's** stream up to v1.10.0, usually off. v1.11.0 keeps its own.

### The tree releases

v1.7.5 and v1.8.0, levels 11 and 12.

The first search of a block is at s + 1. So position s is entered at level 12 only.

**Loading a dictionary** enters its positions up to 13 before its end, at both levels, with the end of the dictionary less 5 as E, and A as in a search. But they still count as *not entered*:
whatever next enters all positions that have not been, begins at the start of the dictionary again. When a position is entered whose class has as its root the same or a later
position, the tree of the class is taken as empty. So such a second entering builds the trees anew, as if the first had not been.

- Level 12, block right behind the dictionary: the first search enters the whole dictionary again, with the E of the block. The loading has no effect at all, and dictionary and block are like one input.
- Level 11, block right behind: the trees are those from the loading, with matches cut at the E of the dictionary, which also decides what was lost from the trees. The last 12 positions of the dictionary are never entered.
- Block elsewhere: the next rule.

**When a block starts a new piece**, first all positions up to 13 before the end of the last piece that have not been entered are entered in the same way, at both levels, with the end of that piece less 5 as E.
At level 11 that means those after the last one searched, not the ones jumped over. After a loading with no search since, it is all from the start of the dictionary, with the same result as the loading if no block came between.
The rest of that piece never will be entered.

LZ4_saveDictHC enters nothing. What was not entered before the saved bytes never will be, the rest of it is entered later like other positions.

m counts across the seam. In v1.8.0 the bytes that decide on lower or higher do so too. **v1.7.5** takes the deciding byte of q from the wrong place if q < c <= q + m: from the memory q + m - c bytes beyond the end
of the older piece, whatever is there. So with history elsewhere its output depends on that memory. It is valid all the same.

### Not checked

By reading only: what an attached dictionary does after a jump up to v1.9.1; streams of more than 2^31 bytes, and pending literals by the hundred million; the literals after a cell (v1.8.1 to v1.10.0), as no input shows them; the limit 4096 in step 4 of the window of v1.11.0 being "at least" and not "more than".
