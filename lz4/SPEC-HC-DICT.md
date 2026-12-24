# LZ4 HC with a dictionary, in chained blocks, and with a limited output

What changes in [SPEC-HC.md](SPEC-HC.md) (hash-chain levels) and [SPEC-MID.md](SPEC-MID.md) (levels 1 and 2 since v1.10.0) if there is a history, or if
the output is limited. Described from reading and experiment, not code. For the optimal-parsing levels the state below is the
same (but levels 11 and up of v1.7.5 and v1.8.0 keep one of their own), their search is in [SPEC-OPT.md](SPEC-OPT.md).

## Behaviours

| behaviour | releases | new in it |
|---|---|---|
| r116 | r116 to r123 | [chained blocks](#r116-to-r123) only if they follow one another in memory; no dictionary |
| r124 | r124, r125 | `LZ4_loadDictHC`, `LZ4_saveDictHC`, history elsewhere in memory; [a bug in saving](#saving) |
| r126 | r126 to v1.7.5 | saving repaired |
| v1.8.0 | v1.8.0 | [destSize](#a-given-output-size) |
| v1.8.1 | v1.8.1, v1.8.1.2 | position 0 can match; repeated bytes |
| v1.8.2 | v1.8.2, v1.8.3 | [attached dictionary](#attached-dictionary); extension backwards into the external history |
| v1.9.0 | v1.9.0, v1.9.1 | destSize counts differently |
| v1.9.2 | v1.9.2 | repeated bytes across both parts of the history; an attached dictionary is dropped at a jump |
| v1.9.3 | v1.9.3, v1.9.4 | destSize shortens its last match |
| v1.10.0 | v1.10.0 | levels 1 and 2 |
| **v1.11.0** | v1.11.0, v1.11.1 | the rest after destSize; the size from which an attached dictionary is copied |

These come on top of the behaviours of SPEC-HC.md and SPEC-MID.md, which hold for each release as they do without a history.

## The history

Positions count from the start of the block being compressed, so history has negative ones: its last byte is position -1. n and n - 5, n - 12 and so on
are those of the block. The history has one or two parts:

- the **prefix** P: the bytes directly before the block in memory
- the **external history** E: bytes elsewhere in memory. They are numbered as if they came directly before P (or before the block, if P is empty).

A match may reach any of it, at a distance up to 65535. The numbers decide the distance, not the memory. The output does not depend on
where things lie, except that it decides what is P and what is E, or in the case of [overlap](#overlap).

How the history comes about:

| | P | E |
|---|---|---|
| new state | empty | empty |
| `LZ4_loadDictHC` | the last 65536 bytes of the dictionary | empty |
| a block that starts where the last one (or the dictionary) ended | P and the last block | E |
| a block that starts elsewhere | empty | P and the last block |
| `LZ4_saveDictHC` | what was saved | empty |

So only one part elsewhere is remembered. A second jump forgets the first E, even if it would still be in reach. And a block after a small one elsewhere has only the small one
as history. A block of length 0 is a jump too if it is given at another place. A block whose compression failed (0) becomes history like any other, but at levels 1 and 2 with
[fewer entries](#limited-output).

P and E can be longer than 65536 bytes.

### Overlap

If the new block occupies memory of E (a ring buffer), E loses everything up to the last byte that the block covers. If fewer than 4 bytes
remain, E is empty.

## Hash-chain levels

### What is entered

Every position of P, up to the one where the search is, as if the block had begun with P. This includes the last 3 bytes of a dictionary, whose four bytes
extend into the block.

Every position of E but its **last 3**. These are never candidates, nor do they appear among the predecessors. An E shorter than 4 bytes has nothing.

pred is defined over these positions of E, P and the block together.

### If there is only P

Everything is as in SPEC-HC.md with these changes:

- candidates: q >= max(start of P, p - 65535)
- backwards: q - j >= start of P, but still p - j >= f, so never into a former block
- the outer search starts at 0, the start of the block, or at **1 up to v1.8.0**. So up to v1.8.0 position 0 is always a literal.

With a dictionary of 65536 bytes or less this is what the block would give as the tail of dictionary and block together, were the selection to start afresh there.

r116's rule for a close first candidate and r124's limit on extending backwards hold unchanged. As f >= 0, the latter means: a match with q
in the history is never extended backwards.

### Candidates in E

They count and are compared as all others, with

- forward: the comparison goes on from the end of E to the start of P (of the block, if P is empty), up to n - 5.
- backward: j as usual, p - j >= f, and q - j >= the start of E. Up to v1.8.1 instead q - j >= max(start of E, p - 65535). The rule of r124 does **not** apply here: r124
  to r127 extend a match in E backwards.

A match in P is not extended backwards into E, even though the bytes may be equal there.

### For the optimal-parsing levels

From reading only, not tested here. The [sparser chains](SPEC-HC.md#for-the-other-documents) can look at the last 3 positions of E, which were not entered, and need a d for them. It is 65535 (so the
search ends there) up to v1.9.2, and 0 (so it is never the greatest) from v1.9.3 on. In v1.9.3 to v1.10.0 this holds for a new state only; one that was used before can have an older
value there.

### Repeated bytes

At the levels where it exists:

**v1.8.1 to v1.9.1**: only if q - 1 is in P or the block. B stops at the start of P. In E all candidates are taken one by one.

**From v1.9.2**: also in E, and F and B are counted across the boundary between E and P. The rule does not apply if q - 1 is one of the last 3 positions of E. If the next
candidate that the rule arrives at (q - 1 + F - S, or z) is one of these 3, it is the first position after E instead, without the early match.

## Levels 1 and 2 (v1.10.0 on)

**Entered**: by former blocks what SPEC-MID.md says, and nothing more at a jump. By `LZ4_loadDictHC`, if the dictionary (its last 65536 bytes) has m > 8 bytes, with
positions counted from its start and T = m - 8:

1. for i = 0, 3, 6, ... below T: i in the short table, i + 1 in the long one
2. for i = max(0, T - 32768) up to T - 1: i in the long table. (From 0 if m <= 32776.)

A later one replaces an earlier one. The entries hold for P and E alike.

**Matches**: with q in P as usual. With q in E a match ends at the end of E at the latest: it does **not** go on into P.

**One further**: v1.11.0 allows a candidate in E for p + 1. v1.10.0 does not, nor does it look one further if the match found at p is in E.

**Backwards**: b[p-1-D] must be in P or the block. So a match in E is never extended.

**Enter the end**: e - 5 is left out if e is less than 6 after the start of P, instead of after the start of the block.

p starts at 0 and can match there.

## Attached dictionary

`LZ4_attach_HC_dictionary`, from v1.8.2. The dictionary is a state D of its own, usually filled by `LZ4_loadDictHC`. It is not changed. Which of two
things happens is decided when a block is compressed:

**Copied.** If the working state has no history and the block is large, D is taken over as **E**, everything as above. Large is

- n > 4096 up to v1.10.0
- n >= 4096 from v1.11.0, but n >= 2048 at level 11 and n >= 1024 at level 12

and, from v1.10.0, only if the levels of D and of the working state are both 1 or 2, or neither is. The level is the working state's.

**Referred to** otherwise. The bytes of D are numbered as if directly before the working state's own history h (its start being the block's if there is none), and searched after it:

- Hash-chain levels: when the own candidates are exhausted and fewer than N were looked at, D's own chain for p's H is followed, from D's last entered position (at most its fourth from the end), the count going on. Again only
  distances up to 65535. The candidates are compared as those in E, but forward only to the **end of D**, never on into the own history, and backward to the start of D. "Repeated bytes" does not apply in D.
- Levels 1 and 2: only if steps 1 and 2 of SPEC-MID.md found nothing, and only if p is less than 65527 after the start of h. If D has level 1 or 2: the candidate of D's long table, or, if it is no match, that of
  its short table. If D has another level: the first **2** of D's chain, the longer one, the first of equals. The match ends at the end of D. It is not extended backwards, and there is no look one further.
- Hash-chain levels with a D loaded at level 1 or 2 (v1.10.0 on): D's tables are taken for what they are not. There is one candidate only, the entry
  number H(p) of the short table with the long table appended to it: slot H(p) of the short one if H(p) < 16384, else slot H(p) - 16384 of the long one. It is compared as above.
- D stays attached for the following blocks as long as it is within reach. A jump detaches it from v1.9.2 on. Before, it stays, and comes before E.

## r116 to r123

There is no dictionary. `LZ4_createHC` and `LZ4_compressHC2_continue` chain blocks that follow one another. A block that starts elsewhere gives 0. This is the case "only P".
The level is given with each block and may change.

`LZ4_slideInputBufferHC` moves the last 65536 bytes of history to an earlier place, and tells where the next block goes. The bytes that follow are the same as without the move.
(From r125 on it is `LZ4_saveDictHC` to the start of the buffer.)

## Saving

`LZ4_saveDictHC` keeps the last k bytes of P, k being the least of the size asked for, 65536 and P's length, or 0 if fewer than 4 are asked for. E is not saved, and forgotten.
After it the history is only those k bytes, and all else goes on as if nothing had been moved: a block that follows the saved bytes has them as P. At levels 1 and 2 the entries stay as they are.

r124 and r125 can read outside of the saved bytes if some earlier position is not yet entered then, that is, if the last block ended with a match longer than k or so. What they give is undefined then.

## Kept state

`LZ4_resetStreamHC_fast` and `LZ4_compress_HC_extStateHC_fastReset` keep the tables. All that they contain is out of reach. The output is the same as with a new state, also after a failed compression.

**Levels.** A stream's level is set by `LZ4_resetStreamHC`, and it means the same as in SPEC-HC.md, with one exception: in **v1.8.1** a level below 1 is level **1**, not 9.
`LZ4_setCompressionLevel` of v1.8.0 does not do what it is asked: it sets level 9 if the level was below 10, and 12 otherwise.

Changing from level 1 or 2 to another or back in a stream with history (v1.10.0 on) reads the one's tables as the other's. That is not described here.

**Long streams.** If more than 2^31 positions were counted since the state was new, or since the tables were last cleared (the count starts at 65536 from v1.8.2 on, and includes earlier streams of a
kept state), P is cut to its last 65536 bytes and entered anew, as by `LZ4_loadDictHC`, and E is dropped.

## Limited output

`LZ4_compress_HC`, `LZ4_compress_HC_continue` and the older functions with an output limit give the same bytes if they fit, and 0 if not.

What a failed block leaves behind matters only at levels 1 and 2, to a chained block after it. It ends at the first sequence that is refused, of which steps 1 to 6 of SPEC-MID.md were done but not step 8, or else at the last run. A
sequence is refused by the rule [below](#a-given-output-size) with 9 in place of 14 and 6 in place of 11, Z being counted from the capacity. A capacity
of at least n + n/255 + 16 is no limit.

## A given output size

`LZ4_compress_HC_destSize` and `LZ4_compress_HC_continue_destSize`, from v1.8.0: C bytes of output at most, and as much of the input as they hold. They tell how much of the input was used. C < 1 gives 0. In **v1.8.0** all levels above 9
are level 10 here (4096 candidates).

Everything runs as without a limit, with the n of the whole input, until a sequence is **refused**. Let Z = C minus the bytes written before the sequence, R its literals, L its match length,
and x = 1 + R + (R + 240)/255, the size of token, length bytes and literals. The sequence is refused if

- R + R/255 + 14 > Z, or
- x + 2 + (L - 4)/255 + 11 > Z

**Up to v1.8.3** with R/256 and (L - 4)/256 in place of R/255 and (L - 4)/255.

Then:

1. **From v1.9.3 on**: if x + 8 <= Z, the sequence is written all the same if there is room for the rest, with the length L' = min(L, 18 + 255 * (Z - 8 - x)). There is room if Z - x + L' >= 15.
2. No other sequence follows. The rest of the input is the last run of literals. If it does not fit, it is cut to what does: with r = (bytes left) - 1 it gets

   - r - (r + 241)/256 literals from v1.9.3 on
   - r - (r + 240)/255 before

   Before v1.9.3 one byte of the output can stay unused at some sizes, as this subtracts too much; the difference between the two starts at r = 270.

The last run is cut in the same way if no sequence was refused, but it does not fit. An input that has fewer than 13 bytes is only a last run.

At the optimal-parsing levels the sequences are others, but the rest is the same.

**The rest of the input** in `LZ4_compress_HC_continue_destSize`: the caller gives it again with the next block.

- **Up to v1.10.0** the whole input counts as history, not only the part that was used. The next block then starts inside it, which is a jump with an [overlap](#overlap). If it goes to the end of the former input or beyond, as is usual, no history is left at all.
- **From v1.11.0** the unused part is not history, and the next block follows on. But entries of the unused part had been made. They are removed, by emptying their slots, so **the older positions of these slots are lost** too: a slot whose newest
  entry lies in the unused part has none afterwards. Entries of the unused part made are, at the hash-chain levels, all positions before the greatest one at which a search was made (this includes the searches of step 1 and 2);
  at levels 1 and 2 those of SPEC-MID.md, including steps 1 to 6 for the refused sequence but not step 8.

## Examples

Hex; `|` separates sequences. All were produced by the library. "prefix": the dictionary was loaded and is directly before the input. "ext": loaded, and elsewhere. "attach": attached
(and referred to, as the input is small).

| dictionary | input | where | level | releases | output |
|---|---|---|---|---|---|
| `abcdefgh.0123456789` | `abcdefgh.0123456789-abcdefghvwxyz` | ext | 9 | r124 to v1.8.0 | `1e 61 13 00 \| 14 2d 14 00 \| 50 76 77 78 79 7a` |
|  |  |  |  | v1.8.1 to v1.11.1 | `0f 13 00 00 \| 14 2d 14 00 \| 50 76 77 78 79 7a` |
| `dabababa` | `bababab.bavwxyz` | prefix | 9 | v1.8.2 to v1.11.1 | `03 02 00 \| 80 2e 62 61 76 77 78 79 7a` |
| `dabababa` | `bababab.bavwxyz` | ext | 9 | v1.8.2 to v1.11.1 | `03 04 00 \| 80 2e 62 61 76 77 78 79 7a` |
| `dabababa` | `bababab.bavwxyz` | attach | 9 | v1.8.2 to v1.11.1 | `02 06 00 \| 90 62 2e 62 61 76 77 78 79 7a` |
| `ebbbdbbb` | `ddbbbdbbddbbddvwxyz` | prefix | 9 | r124 to r127 | `11 64 05 00 \| 02 08 00 \| 70 64 64 76 77 78 79 7a` |
|  |  |  |  | r128 to v1.11.1 | `22 64 64 09 00 \| b0 64 64 62 62 64 64 76 77 78 79 7a` |
| `aecfdecf` | `ecfecfdecevwxyz` | ext | 9 | r124 to v1.8.1.2 | `f0 00 65 63 66 65 63 66 64 65 63 65 76 77 78 79 7a` |
|  |  |  |  | v1.8.2 to v1.11.1 | `32 65 63 66 0a 00 \| 60 65 76 77 78 79 7a` |
| `cacaaacaaaaaaaac` | `caa_cacaaaaaaac.avwxyz` | ext | 9 | v1.8.2 to v1.9.1 | `55 63 61 61 5f 63 10 00 \| 80 63 2e 61 76 77 78 79 7a` |
|  |  |  |  | v1.9.2 to v1.11.1 | `42 63 61 61 5f 14 00 \| 01 0f 00 \| 70 2e 61 76 77 78 79 7a` |
| `cdeeccdeec` | `deecdeecdeevwxyz` | prefix | 2 | v1.10.0 to v1.11.1 | `07 04 00 \| 50 76 77 78 79 7a` |
| `cdeeccdeec` | `deecdeecdeevwxyz` | ext | 2 | v1.10.0 | `31 64 65 65 0d 00 \| 80 64 65 65 76 77 78 79 7a` |
|  |  |  |  | v1.11.0 to v1.11.1 | `43 64 65 65 63 04 00 \| 50 76 77 78 79 7a` |
| `cdeeccdeec` | `deecdeecdeevwxyz` | attach | 2 | v1.10.0 to v1.11.1 | `31 64 65 65 0d 00 \| 80 64 65 65 76 77 78 79 7a` |
| `bdfdbbdf-` | `dfdbdfdbdfdbvwxyz` | ext | 2 | v1.10.0 | `31 64 66 64 0c 00 \| 90 64 66 64 62 76 77 78 79 7a` |
|  |  |  |  | v1.11.0 to v1.11.1 | `44 64 66 64 62 04 00 \| 50 76 77 78 79 7a` |

A given output size C, level 9, with the bytes of input used:

| input | C | releases | used | output |
|---|---|---|---|---|
| `aecdcaecdc-aecdcae.caec_vwxyz` | 20 | v1.8.0 to v1.9.2 | 21 | `51 61 65 63 64 63 05 00 \| b0 2d 61 65 63 64 63 61 65 2e 63 61` |
|  |  | v1.9.3 to v1.11.1 | 25 | `51 61 65 63 64 63 05 00 \| 13 2d 0b 00 \| 70 2e 63 61 65 63 5f 76` |
| `acaddacad_addaddacad_d_avwxyz` | 24 | v1.8.0 to v1.9.2 | 25 | `50 61 63 61 64 64 05 00 \| 10 5f 08 00 \| b0 64 64 61 63 61 64 5f 64 5f 61 76` |
|  |  | v1.9.3 to v1.11.1 | 29 | `50 61 63 61 64 64 05 00 \| 10 5f 08 00 \| 03 0b 00 \| 80 64 5f 61 76 77 78 79 7a` |

The same with `LZ4_compress_HC_continue_destSize`, C = 20, the rest of the input given again:

| input | releases | used: output |
|---|---|---|
| `fafbdafbd-bdafb.fafbd-.faf-.fafbd-bdavwxyz` | v1.8.0 to v1.9.2 | 20: `50 66 61 66 62 64 04 00 \| b0 2d 62 64 61 66 62 2e 66 61 66 62` then 21: `61 64 2d 2e 66 61 66 05 00 \| a0 62 64 2d 62 64 61 76 77 78 79` then 1: `10 7a` |
|  | v1.9.3 to v1.10.0 | 22: `50 66 61 66 62 64 04 00 \| 11 2d 07 00 \| 70 2e 66 61 66 62 64 2d` then 20: `50 2e 66 61 66 2d 05 00 \| b0 62 64 2d 62 64 61 76 77 78 79 7a` |
|  | v1.11.0 to v1.11.1 | 22: `50 66 61 66 62 64 04 00 \| 11 2d 07 00 \| 70 2e 66 61 66 62 64 2d` then 20: `00 07 00 \| 01 05 00 \| b0 62 64 2d 62 64 61 76 77 78 79 7a` |
