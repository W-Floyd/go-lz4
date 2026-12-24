# LZ4 fast compressor with a dictionary, and chains of blocks: behaviour

What an encoder must reproduce to give the same bytes as the fast compressor of the LZ4 library when it may refer to
bytes before its input: a preset dictionary, or earlier blocks. `LZ4_loadDict`, `LZ4_loadDictSlow`, `LZ4_attach_dictionary`,
`LZ4_compress_fast_continue`, `LZ4_saveDict` and the older `LZ4_compress_continue`, `LZ4_compress_limitedOutput_continue`.
Described from reading and experiment, not code.

This builds on [SPEC-FAST.md](SPEC-FAST.md), its terms and its behaviours. What is not mentioned is as written there.
The LZ4 block format has no trace of the history: with a wrong one the block decodes to wrong bytes, or is refused.

## Behaviours

| behaviour | releases | what is new |
|---|---|---|
| r116 | r116, r117 | [an older interface](#r116-and-r117): chains only, no dictionary |
| r118 | r118 to r128 | |
| r129 | r129 to v1.8.1.2 | "five", acceleration, the [loading](#loading-a-dictionary) |
| v1.8.2 | v1.8.2, v1.8.3 | Z = n - 11, the loading, attached dictionaries, very short histories |
| v1.9.0 | v1.9.0, v1.9.1 | a history of 4 bytes |
| v1.9.2 | v1.9.2 to v1.10.0 | dictionaries of less than 8 bytes |
| v1.11.0 | v1.11.0, v1.11.1 | the new rule after a match, blocks without history |

r129 here covers what SPEC-FAST.md splits in r129 and v1.7.3: as the table is always the large one, they agree (except on big-endian
machines, where their entry numbers differ).
[Blocks that fail](#a-block-that-does-not-fit) split some of these further. `LZ4_loadDictSlow` exists from v1.10.0 on.

The 32-bit and big-endian variants of SPEC-FAST.md apply, by way of the entry number and of the number U: **U is 8 on 64-bit machines
and 4 on 32-bit ones**. On 32 bits r129 is therefore the same as r118.

## State

A stream has

- a **table** of 4096 entries, each a position. It is the one for large inputs, with its entry numbers, **whatever the size of the block**.
- **C**, the position the next input byte will have. Positions go on counting from block to block.
- the **history**: the h bytes at positions C - h to C - 1.
- whether the history is **adjacent**, that is directly before the next input in memory, or **apart**, anywhere else. This changes the output.

A new stream, or one reset by `LZ4_resetStream` or `LZ4_initStream`, has C = 0, h = 0, and all entries 0. As in SPEC-FAST.md, an entry never written is
one that holds position 0. Whether that is good for a match is decided by the general rule below.

Positions grow without limit in this description. The library sometimes subtracts a number from all of them (near 2^31), and that has no effect.

## Compressing a block

The block has n bytes, at positions C to C + n - 1. First:

- In **v1.11.0**, if h = 0, no dictionary is attached, and n >= 1024, the stream becomes a new one: C = 0, all entries 0.
- If the history is apart and very short, it is dropped (h = 0): 1 to 4 bytes in v1.8.2, 1 to 3 from v1.9.0 on. Before, it is kept
  ([but](#undefined-behaviour)).

Then the block is compressed as in SPEC-FAST.md, with position C as its first and the limits (Z, n - 11, n - 5) counted from there. The outline, the search with
its gaps, the encoding, and what is entered are the same. n = 0 gives the one byte 0. With n <= 12 the block is only literals and
**enters nothing**, not even position C.

These things differ:

**Which candidate matches.** q must be in the history or the block, q >= C - h, besides being at most 65535 before p and having the same four bytes. Anything else in the entry
is no match. So left-over entries of older data do no harm, but they are not looked behind either. An entry never written is good only if position 0 is in the history or the block,
that is if h = C, and near enough.

**Backwards.** p does not go below the anchor, which is C at first. For q the lower limit is

- adjacent: C - h. A match with q in the block can go on into the history.
- apart: C if q is in the block when found, C - h if it is in the history. It does not cross from the block into the history.

**Length.** History and block count as one string without a seam, adjacent or not: a match may start in the history and run on into the block.

**The new rule after a match** (v1.11.0). Position r + 1 must meet the same conditions as a candidate, r + 1 >= C - h among them, but r need not. An entry never written gives r = 0, on 32-bit
machines too. If the history is **apart** and r + 1 is in it, the eight bytes from r + 1 on must also lie in the history:
r + 9 <= C. If not, q is the entry for e. An adjacent history does not have this condition.

**Afterwards** C grows by n, and the history is

- adjacent: the old history and the block, h + n bytes.
- apart: **the block only**, h = n. The old history is lost, even if the block is short or empty.

It is also so if the block failed. The history stays where it is in memory, at the end of the block just compressed, unless it is saved.

No match is searched at the first byte of a block, but one found further on can extend backwards to it. The last 5 bytes are literals, whatever the history holds.

More than 65535 bytes of history are never of use, so h may be cut to 65536.

## Loading a dictionary

`LZ4_loadDict` with d bytes. Only the last 65536 count; let d be at most that from here on. Its bytes become the history, replacing any other. They are adjacent if
the next input comes directly after them in memory.

| behaviour | d too small | otherwise |
|---|---|---|
| r118 | d < 4: h = 0, C as it was | it gets the positions from C on, and C grows by d |
| r129 | d < U: h = 0, C as it was | C grows by 65536, then as in r118 |
| v1.8.2, v1.9.0 | d < U: as on the right, but nothing is entered | the stream becomes new, C = 65536, and the dictionary ends there: positions 65536 - d to 65535 |
| v1.9.2, v1.11.0 | d < U: the stream becomes new, h = 0, **C = 65536** | as v1.8.2 |

h is d in the last column. Then every third position is entered, beginning with the dictionary's first byte (after the cut to 65536), in rising order, as long as it has U bytes in the
dictionary (4 in r118, on any machine). So the last positions of a dictionary are not entered.

Consequences of the numbers, on a new stream:

- r118: an entry never written means the first byte of the dictionary. As that is entered itself and "four" is used, this can give no match.
- Otherwise such an entry gives nothing. This holds also for a dictionary that is too small in v1.8.2 and later, while in r129 the block is then compressed as
  without a dictionary: the entry means the first byte of the block. (For n >= 1024 the latter is so in v1.11.0, too.)

**`LZ4_loadDictSlow`** (v1.10.0 and later) does the same, and then goes through all positions again, in rising order and by steps of 1, up to the same last one. It enters a position if the entry still holds 0. So
the third positions win, the last of them if there are several; other entries get the first position that fits.

**`LZ4_attach_dictionary`** (v1.8.2 and later) lets a stream use the dictionary loaded in another one. The next block's output is the same as if the dictionary had been
loaded into the stream itself, and lay apart. After that block, the history is the block only, as usual. (The library works in two different ways depending on n, with the
same result.) The stream should be new or reset before. A very short
dictionary that is attached is not dropped: in v1.8.2 this makes a difference for one of 4 bytes on 32-bit machines.

## Other operations

**Saving**, `LZ4_saveDict` with room for k bytes: the history becomes its own last min(k, h, 65536) bytes, in another place. C and the table do not change. The next block then has its
history apart, unless it is put directly after the saved bytes.

**Fast reset**, `LZ4_resetStream_fast` (v1.8.2 and later): h = 0, no dictionary is attached. If C is not 0, it grows by 65536; so entries never written give nothing in the next block, which can change
its output against that of a new stream. The stream becomes a new one if C is over 2^30, or if it was used last by a one-shot function for a small input.
In v1.9.0 to v1.9.2, attaching a dictionary does this first.

**History overwritten.** If the input ends inside the history's place in memory (a ring buffer), only the history after the input's end remains: h is the number of those
bytes, at most 65536, or 0 if that is below 4. It is apart.

## A block that does not fit

With an output size M that is too small the result is 0, and the caller has to store the block in another way. The state still moves on: C and the history as above. **The table keeps what was
entered before the compressor gave up**, so for the next block it matters where that was. The .lz4 frame functions depend on this, as they store a block that does not shrink, and go on with the same
stream.

It gives up at the first of these points where the condition holds. o is the number of bytes written so far, R the literals of the sequence, L its match length.

1. A search has found a match (its last probe is entered), and backwards extension is done:
   o + R + 9 + R/255 > M, with o counted before the token.
2. The match length is known, and nothing entered for it yet: o + 6 + x > M, with o counted after the distance, and

   | releases | x |
   |---|---|
   | r116 to v1.9.1 | (L-4)/256 |
   | v1.9.2 and later | (L-4+240)/255 |

   In r118 to r124 this test is made only if L >= 19.
3. At the last literals: o + 1 + R + (R+240)/255 > M. Nothing would be entered after that anyway.

If M is negative, point 3 does not apply before v1.8.2, so a block without a match is written all the same.

A match right after another one has no test 1. A block that fits exactly is never given up.
The old `LZ4_compress_continue` has no size and never gives up.

## r116 and r117

A stream is made for one input buffer (`LZ4_create`), and each block has to follow the one before in it. That is a new stream here, with an adjacent history all the time, "four", the gaps of
r116, and Z = n - 12. `LZ4_slideInputBuffer` moves the last 65536 bytes to the start of the buffer, where the next block then follows; this does not change the
output. It is meant to be used with at least that much in the buffer.

Except for the gaps, this is the r118 behaviour. There is no way to load a dictionary.

## 64-bit ARM, r118 to r124

The shortened lengths of [SPEC-FAST.md](SPEC-FAST.md#64-bit-arm-r118-to-r124) apply. If the history is apart and the match starts in it, the part in the history is counted by itself, with its end as the limit in place of n - 5 (if
that comes first), and the count goes on in the block, as a new count from the block's start, only if the first part reached the end. For that second count, too, the shortening applies: x is then the
number of equal bytes from there on, and the place where it starts takes the place of p + 4.

## Consequences

- **Linked blocks of a .lz4 frame**: a chain with the last 65536 bytes saved after some blocks. The output depends on which blocks found their history adjacent and which apart, so on
  the sizes of the caller's writes.
- For one block, adjacent and apart differ in: extending backwards over the start of the block; in v1.11.0, the last eight bytes of the history;
  very short histories; and what 64-bit ARM does in r118 to r124.
- A new stream compresses its first block like the one-shot functions do a large input: "five" even if the block is small. So the first block of a chain is not
  what `LZ4_compress_default` gives, in general. In r116 to r128 it is "four" in both cases, but the size of the table still differs.
- Two blocks of a chain, the first of at most 12 bytes: the first enters nothing. The second can use it only by way of an entry never written, or by extending
  backwards into it.
- A chain whose blocks have all at most 12 bytes has no matches.

## Undefined behaviour

In r118 to v1.8.1.2, a history of 1 to 3 bytes that lies apart is kept. An entry never written then can mean position 0 in it, and the compressor compares four bytes there, of which
some lie behind the history: whatever is in memory. This needs a new stream, a first block of 1 to 3 bytes, and a second one elsewhere. A match found so would be
wrong. Treat such a history as empty.

An input that overwrites the end of the history, not only its start, is not noticed before v1.11.0, and gives wrong output; v1.11.0 drops the history.

## Examples

Dictionary and input as text, output in hex with a space between sequences and before distances. A new stream each time. "64" and "32" are the kinds of machine.

| dictionary, input | history | behaviour | output |
|---|---|---|---|
| `0123456789abcdefghij`, the same again | either | all | `0b 1400 50666768696a` |
| `0123456789abcdefghij`, `zabcdefghij01234567` | either | all | `167a 0b00 803031323334353637` |
| `abcdefgh`, `efghefghefghefghefgh` (the match begins in the block and is extended backwards into the dictionary) | adjacent | all | `0b 0400 506865666768` |
| | apart | all | `4765666768 0400 506865666768` |
| `x345`, `345345345z345wxx34` (dictionary too small on 64, but reached backwards) | adjacent | 64: r118, v1.8.2, v1.9.0; 32: all | `05 0300 907a3334357778783334` |
| | adjacent | 64: r129, v1.9.2, v1.11.0 | `32333435 0300 907a3334357778783334` |
| | apart | all | `32333435 0300 907a3334357778783334` |
| `abcd`, `xabcdabcdefghabcdefghx` (4 bytes) | adjacent | r118; 32: all | `1078 0500 00 0400 d065666768616263646566676878` |
| | adjacent | 64: r129 and later | `f007`, the input |
| | apart | 32: v1.8.2 | `507861626364 0400 d065666768616263646566676878` |
| | attached | 32: v1.8.2 | as adjacent |

Chains of two blocks, each with room enough:

| blocks | history | behaviour | output |
|---|---|---|---|
| `a*16`, twice | adjacent | all | `1661 0100 506161616161`, then `07 0100 506161616161` |
| | apart | all | `1661 0100 506161616161`, both times |
| `0123456789`, three times | either | all | `a030313233343536373839`, each time |

A block that fails: `abcdefghabcdefgh0123456789ABCDEF` with M bytes of room, then, adjacent, `z0123012301230123012301230123012` with the same room.

| M | behaviour | output |
|---|---|---|
| 31 | r118 | `846162636465666768 0800 f00130313233343536373839414243444546`, then `107a 1100 0f 0400 03 503233303132` |
| 17 | r118 | fails at point 3, then the same |
| 16 | r118 | fails at point 1, so the digits are not entered: then `5f7a30313233 0400 03 503233303132` |
| any of these | 64: r129 and later | the second is always this last one, as only four bytes repeat |
