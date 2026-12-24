# LZ4 HC, levels 1 and 2: behaviour

What an encoder must reproduce to give the same bytes as `LZ4_compress_HC` at levels 1 and 2 of v1.10.0 to v1.11.1.
(Before v1.10.0 these levels are hash chain, see [SPEC-HC.md](SPEC-HC.md).) Described from reading and experiment, not code. One
input at a time, enough room for the output, no history: for the rest see [SPEC-HC-DICT.md](SPEC-HC-DICT.md).

| behaviour | releases | |
|---|---|---|
| v1.10.0 | v1.10.0 | differs in [when it looks one further](#v1100), and in what it enters after a match |
| **v1.11.0** | v1.11.0, v1.11.1 | described below |

Levels 1 and 2 are the same. Levels below 1 are level 9.

n is the input length, b[i] its bytes, positions count from 0. The output is the ordinary LZ4 block, in the shortest form, as in
[SPEC-HC.md](SPEC-HC.md#encoding).

## Tables

Two tables of 16384 entries, both empty at the start. An entry holds a position; an empty one offers no candidate. The slot of position p is

- **short table**: ((w * 2654435761) mod 2^32) >> 18, w the 4 bytes at p as a number, low byte first
- **long table**: ((v * 2^8 * 58295818150454627) mod 2^64) >> 50, v the 8 bytes at p as a number, low byte first. The highest byte
  drops out: 7 bytes count.

Entering a position replaces what the slot held, even if that was a later position. So where several positions are entered below,
the order counts.

The **match of p with q** (q < p) has the number of equal bytes from p and q on as its length, ending at n - 5 at the latest.
It counts if p - q <= 65535 and the length is at least 4. This holds for the long table too: an entry whose 7 bytes differ but whose
first 4 agree is a match.

## Procedure

If n < 13, everything is the last run of literals. Otherwise, with p = 0 and a = 0 (a is the end of the last match), as long as
p <= n - 12:

1. **Long.** Take the candidate from p's slot in the long table and enter p there. If it gives a match, that is the match.
2. **Short.** Only if step 1 gave none: the same with the short table. (So after a match in step 1, p is not entered in the short table.)
3. **None.** p goes up by 1 + (p - a)/512, rounded down, and it starts again at 1.
4. **One further.** If the match is shorter than 8 and p < n - 12, take the candidate from p + 1's slot in the long table, without entering p + 1. If
   it is not p itself, is within 65535 of p + 1, and gives a strictly longer match, enter p + 1 in the long table, and let that match and p + 1 take the place of the
   match and p.
5. **Backwards.** With D the distance: while p > a, p > D and b[p-1] = b[p-1-D], move the start back by one. Call the
   start s and the end e.
6. **Enter the start.** Long: s + 1, then s + 2. Short: s + 1.
7. **Write** the literals from a to s and the match. a = p = e.
8. **Enter the end**, only if e <= n - 7. Long: e - 5 (not if e = 5), e - 3, e - 2. Short: e - 2, e - 1. In this order.

After the loop the bytes from a on are the last run.

Nothing else is entered: neither the rest of a match, nor the positions passed over in step 3.

## v1.10.0

Steps 4 and 6 differ.

**4.** It applies only to a match found in step 2, but then whatever its length. p itself is a possible candidate for p + 1 (it is there from
step 1 if both share a slot), giving a match at distance 1.

**6.** The slots are the same, those of the positions s + 1 and s + 2, but the entries put there are counted from the p of steps 1 and 2, before
steps 4 and 5 moved it. With that p called t:

- long: the slot of s + 1 gets t + 1, the slot of s + 2 gets t + 2
- short: the slot of s + 1 gets t + 1

If neither step moved the start, s = t and there is no difference. Otherwise the entries are off by the shift, and will usually fail to
match when looked up.

## What it depends on

The input only; neither address, alignment, word size, compiler, nor leftover memory.

**Byte order**: on a big-endian machine w has b[p] as its highest byte, so the slots of the short table differ, and with them
which entries replace which. The long table is the same everywhere.

## Small cases

- n = 0 gives 00, n = 1 to 12 one run of n + 1 bytes. 13 is the smallest input with a match.
- Position 0 is always a literal.
- The last run has at least 5 bytes. No match starts after n - 12.

## Examples

Hex; `|` separates sequences. All were produced by the library, at level 2.

| input | release | output |
|---|---|---|
| `a*13` (13 times a) | all | `13 61 01 00 \| 50 61 61 61 61 61` |
| `a*32` | all | `1f 61 01 00 07 \| 50 61 61 61 61 61` |
| `012345678901234567890123456789` | all | `ab 30 31 32 33 34 35 36 37 38 39 0a 00 \| 50 35 36 37 38 39` |
| `abcdefgh_bcdefghijk_abcdefghijklmnop` | all | `93 61 62 63 64 65 66 67 68 5f 08 00 \| 44 69 6a 6b 5f 14 00 \| 80 69 6a 6b 6c 6d 6e 6f 70` |
| `dhdfaea-dhdfaeab_dhdfaea-dhvwxyz` | v1.10.0 | `83 64 68 64 66 61 65 61 2d 08 00 \| 23 62 5f 09 00 \| 80 2d 64 68 76 77 78 79 7a` |
| | v1.11.0, v1.11.1 | `83 64 68 64 66 61 65 61 2d 08 00 \| 26 62 5f 11 00 \| 50 76 77 78 79 7a` |
| `edabcdabcdefedabcdefabcdef-hbvwxyz` | v1.10.0 | `51 65 64 61 62 63 04 00 \| 33 65 66 65 08 00 \| 02 0e 00 \| 80 2d 68 62 76 77 78 79 7a` |
| | v1.11.0, v1.11.1 | `51 65 64 61 62 63 04 00 \| 33 65 66 65 08 00 \| 02 06 00 \| 80 2d 68 62 76 77 78 79 7a` |
