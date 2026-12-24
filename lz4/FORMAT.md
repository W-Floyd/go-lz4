# The LZ4 block

What a decoder must accept from any LZ4 compressor, and what it should refuse.
Written from the published description of the block, a reading of LZ4 r116 to
v1.11.1 and experiment, in its own words: it holds no text or code of theirs. What
each compressor writes is in the SPEC documents; the format is broader.

"The library" is liblz4; its checked decompressor (`LZ4_decompress_safe` and its
relatives) is what the examples were run through. Bytes are in hex. A `0x` or a
decimal number is a value.

The block format has never changed: every release reads every other's blocks.

## Shape

A block is a series of sequences. It has no header, no stored length, no checksum
and **no end marker**. It ends where its bytes end, so the container must give the
exact compressed size (or else the exact expanded size: see
[Known expanded size](#known-expanded-size)).

A sequence is, in order:

1. one byte, the token
2. more bytes of the literal length, if it is long
3. the literals
4. the offset, 2 bytes, low byte first
5. more bytes of the match length, if it is long

The last sequence stops after its literals. That is how the end is recognised: after
copying the literals, if no input is left, the block is complete.

There is no state between sequences other than the output.

## Lengths

| | start | if the start is 15 | then |
|---|---|---|---|
| literals | high 4 bits of the token, 0..15 | add the bytes that follow | |
| match | low 4 bits of the token, 0..15 | add the bytes after the offset | add 4 |

The added bytes: read a byte, add it, and go on while the byte was 255. The first byte
below 255, which may be 0, is the last. So

| literals | token high bits | added bytes |
|---|---|---|
| 14 | E | |
| 15 | F | 00 |
| 16 | F | 01 |
| 269 | F | FE |
| 270 | F | FF 00 |
| 524 | F | FF FE |
| 525 | F | FF FF 00 |

and likewise for a match 4 longer: 18, 19, 20, 273, 274, 528, 529. A match has at
least 4 bytes and no greatest length. There is one way to write each length.

Each added byte stands for at most 255 bytes of output, so a block of n bytes expands to
less than 255 n.

**Overflow.** A length may be written with any number of FF bytes. Compare it as it grows
with what the output (or for literals, the input) has left, and stop there; or use 64
bits, which no real input can overflow.

## Match

The offset is how far back from the current end of the output the match begins, 1
being the last byte: 1..65535. There is no way to write 65536.

The match is copied one byte at a time, first to last. When the length exceeds the offset it
reads bytes it has just written, so the last `offset` bytes repeat. This is common:
offset 1 is a run of one byte.

- An offset beyond the start of the output (and of the dictionary, if there is one) is an
  error.
- **Offset 0** is an error by the format, but the library accepts it: see
  [below](#where-the-library-differs).

## The last sequence

- It has literals only. The low 4 bits of its token mean nothing: compressors write 0,
  and a decoder ignores them. If they are 15 no added bytes follow.
- It may have no literals: the token 00 alone.
- A block cannot end after a match: at least a token must follow. It cannot be of
  0 bytes.
- **The empty block** is one byte, 00 (0F would do as well).

## Compressors' habits

The library's compressors keep two rules at the end of every block that has a match:

- the last 5 bytes of the block's output are literals
- the last match starts at least 12 bytes before the end of the output

So input shorter than 13 bytes is all literals. These are not needed to
make sense of a block. They exist so that decoders may copy in wide steps, and a decoder
is allowed to refuse a block that breaks them. The library's does, in part: it refuses

| | |
|---|---|
| a match followed by fewer than 5 last literals, that is by fewer than 6 bytes of input | whatever the output's size, with the exceptions in the next section |
| a match ending less than 5 bytes before the end of the output **buffer** | |
| a match starting less than 12 bytes before the end of the output **buffer** | from r116 to v1.11.1 |

The last two look at the size of the buffer, not at the size of the output, so the same
block passes with a buffer a few bytes larger. A block from the library's compressors
always passes with a buffer of exactly its expanded size.

Other compressors do not all keep these rules, and blocks breaking them are found
where another decoder reads them.

Do not infer anything else from what compressors write: a match of 4 next to another
that would have joined it, literals that repeat the output, an offset beyond the last use,
any order of lengths, are all valid.

## Preset dictionary

A dictionary is up to 65535 useful bytes that the output is imagined to follow. An
offset larger than the output so far reaches into it: with P bytes written, offset
P+1 is the dictionary's last byte. A match may start in the dictionary and run on into the
output's first bytes, and may overlap itself there.

Of a dictionary longer than 65535 only the last 65535 bytes can be reached. An offset
before its first byte is an error. Nothing in the block says that a dictionary is needed;
without it, the usual symptom is an offset that is too large, but a wrong dictionary of
the right size gives wrong output silently.

Linked blocks (see [the frame](../lz4frame/FORMAT.md)) are the same thing: the output of the
blocks before is the dictionary.

## What to refuse

One behaviour is recommended, whatever release made the block:

| | |
|---|---|
| no input at all | error |
| input ends inside a length, in the literals, inside an offset, or just after a match | error: truncated |
| offset 0 | error |
| offset before the start of the output and dictionary | error |
| output would exceed the limit | error: too large, distinct from corrupt |
| the low 4 bits of the last token are not 0 | accept |
| fewer than 5 last literals, or a match in the last 12 bytes | accept |
| input left over | cannot be seen: it is read as more sequences |

**Trailing bytes.** With no end marker, anything appended to a block is taken as part of it.
The literals before it are then not the last, and what follows is
read as an offset. Nearly always that ends in an error, but not always. A decoder cannot
report "the block ended here, this much is left"; only the container knows.

**Truncation.** A block cut just after the literals of any sequence is itself a valid
block. Check the expanded size against the container's if it has one.

**Output limit.** Check before copying. A block may exceed the limit by any amount, and a
match that would cross it is an error as a whole, not a short copy (except when decoding
partially).

## Known expanded size

If the container gives only the expanded size N, a block can still be read: it
ends when the literals of a sequence bring the output to exactly N. The number of input
bytes used tells where the next thing starts. The library's `LZ4_decompress_fast` does
this. Rules to add:

- literals that bring the output past N, or a match that does, are an error
- a match that ends at N exactly is an error too, since a token must follow; read
  leniently, that token is 00 to 0F and the block ends after it
- for N = 0 the block is one byte
- never read past the end of the input actually available: the library's function does not
  know it, and is unsafe for that reason

Give preference to the compressed size where both are known, and check the other.

## Partial decoding

To get only the first T bytes of a block: decode as usual, and cut the literals or
the match that reaches T; what follows is not read, so damage there does not matter. If
the block ends first, the result is the whole output. T = 0 needs no input.

If the input itself is only the beginning of a block, everything up to the point where it
ends can be had, including the literals present of a cut run. Return it with an error
that says the input was truncated.

## Where the library differs

By experiment on all releases, r116 to v1.11.1. Among these, only the cases of this
table differ; all accept the same blocks of the library's own compressors with the same
output.

| case | releases | result | recommended |
|---|---|---|---|
| offset 0 | r116 to r131 | accepted; the output there is junk that depends on how the decoder copies | error |
| | v1.7.3 on | accepted; the match is as many bytes of 0 | error |
| 4 last literals after a match whose length has added bytes | r116, r117 | refused | accept |
| | r118 to v1.10.0 | accepted (0 to 3 are refused) | |
| | v1.11.0 on | refused | |
| 1 to 4 last literals (or none) after a sequence with 11 to 14 literals and a match length under 19 | to v1.8.1.2 | refused | accept |
| | v1.8.2 on | accepted if at least 15 - L bytes follow the match, L being its literals, and the output buffer has room to spare | |
| offset before the start of a dictionary shorter than 64 KB | r123 only | not detected: reads memory before it | error |
| | all others | error | |
| partial decoding to T bytes | r116 to v1.8.2 | T is where decoding may stop, not where it does: it goes on to the end of the sequence that passes T, often to the end of the block, and fails if the buffer is too small for that | exactly T |
| | v1.8.3 to v1.9.1 | exactly T, but an error if the block holds fewer than T bytes | |
| | v1.9.2 on | the smaller of T and the block's size | |
| partial decoding of cut input | to v1.9.2 | in general an error | what there is |
| | v1.9.3 on | what there is, except when the cut is inside an added length | |
| value returned for an error | to v1.10.0 | minus the input position, minus 1 (approximately) | |
| | v1.11.0 on | -1 malformed, -2 output too small, -3 offset out of range | |

## Examples

Each gives the stated result in every release unless said otherwise.

| block | output | |
|---|---|---|
| `00` | nothing | the empty block |
| `10 61` | `a` | literals only |
| `1F 61` | `a` | low bits of the last token ignored |
| `F0 00` + 15 bytes | the 15 bytes | added byte 0 |
| `F0 FF 00` + 270 bytes | the 270 bytes | 15 + 255 + 0 |
| `13 61 01 00 50 62 63 64 65 66` | `aaaaaaaabcdef` | 1 literal, a match of 7 at offset 1, 5 literals |
| `3F 61 62 63 03 00 05 50 76 77 78 79 7A` | `abc` 9 times, then `vwxyz` | match of 15 + 5 + 4 = 24 at offset 3 |
| `3F 61 62 63 03 00 00 05 02 00 50 76 77 78 79 7A` | `abcabcabcabcabcabcabca` `cacacacac` `vwxyz` | match of 19 at offset 3; a sequence without literals, 9 at offset 2 |
| `04 03 00 50 76 77 78 79 7A` with dictionary `61 62 63 64 65` | `cdecdecdvwxyz` | begins in the dictionary, continues in the output |

Refused by every release:

| block | why |
|---|---|
| no bytes | |
| `20 61` | literals missing |
| `10 61 62` | an offset of one byte |
| `13 61 01 00` | nothing after the match |
| `F0 FF FF` | the length does not end |
| `13 61 02 00 50 62 63 64 65 66` | offset before the start |

Valid by this document, refused by every release:

| block | output | |
|---|---|---|
| `13 61 01 00 00` | `aaaaaaaa` | no last literals |
| `13 61 01 00 40 62 63 64 65` | `aaaaaaaabcde` | 4 last literals |

Accepted with a buffer of 13 bytes or more, refused with 12, by every release:

| block | output | |
|---|---|---|
| `12 61 01 00 50 62 63 64 65 66` | `aaaaaaabcdef` | 12 bytes, whose match starts 11 before the end |

Refused here, accepted by the library:

| block | the library's output |
|---|---|
| `13 61 00 00 50 62 63 64 65 66` | r116 to r131: `61`, junk, `bcdef`; v1.7.3 on: `61`, seven 00, `bcdef` |
