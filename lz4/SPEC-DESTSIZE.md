# LZ4 fast compressor filling a given output size: behaviour

What an encoder must reproduce to give the same bytes as `LZ4_compress_destSize` of the LZ4 library (r129 and later): compress as much of the start of the input as fits in N bytes,
and tell how much that was. Described from reading and experiment, not code.

This builds on [SPEC-FAST.md](SPEC-FAST.md), its terms and its behaviours. What is not mentioned is as written there, for A = 1.

No other function of the fast compressor gives a partial result. With limited output (`LZ4_compress_default`, `LZ4_compress_fast` and the older ones), and in a chain of blocks, the result is
0 if the whole input does not fit, and what is in the output buffer then is of no meaning.

## Behaviours

| behaviour | releases | what is new |
|---|---|---|
| r129 | r129 to r131 | |
| v1.7.3 | v1.7.3 to v1.8.1.2 | as in SPEC-FAST.md |
| v1.8.2 | v1.8.2 to v1.9.1 | Z = n - 11; other limit for match lengths |
| v1.9.2 | v1.9.2 | the old limit for match lengths again |
| v1.9.3 | v1.9.3 to v1.10.0 | better use of the end by the last literals |
| v1.11.0 | v1.11.0, v1.11.1 | the new rule after a match, as in SPEC-FAST.md |

32-bit and big-endian machines differ as in SPEC-FAST.md, and in nothing else. On 32 bits r129 and v1.7.3 are the same.

## Outline

- N < 1: the result is 0 bytes, and the number of input bytes used is not set.
- N >= n + n/255 + 16: the output is that of the one-shot function, and all input is used.
- Otherwise the input is compressed as by the one-shot function, with the same table (its size depends on n, all of the input, whatever N is), the same search and rules, but

  1. [a sequence is given up](#when-a-sequence-is-given-up) if it leaves too little room,
  2. [a match is shortened](#when-a-match-is-shortened) if its length takes too many bytes,
  3. [the last literals](#last-literals) are cut to what fits.

After 1 or 2 has happened, only last literals follow, from the anchor. The number of input bytes used is the end of the last literals.

An output that ends early keeps the limits of the full input: Z, n - 11 and n - 5 are counted from n, not from the end of what is used.

In the following, x(k) = (k + 240)/255 is the number of length bytes for k literals, or for a match length of k + 4: 0 up to 14, 1 for 15 to 269, and so on.
o is the number of output bytes before the sequence, and R its literals.

## When a sequence is given up

If o + 12 + R + x(R) > N, nothing of the sequence is written. The anchor stays, and the last literals follow.

These 12 are the token, the distance, and 9 more. The rule is the same for a match right after another one (R = 0). It is decided after backwards extension, and the length of the match has no part in it.

## When a match is shortened

Let o be the size with the token, literals and distance of the sequence written, and ML = L - 4.

- **All but v1.8.2**: let k = N - 6 - o, the length bytes there is room for if 6 bytes are kept free. If x(ML) > k, ML becomes 14 + 255k. This is the longest that k bytes can express, and it leaves exactly 6 bytes of room.
- **v1.8.2**: if ML/256 > N - 6 - o, ML becomes 14 + 255(N - 8 - o), which leaves 8 bytes.

  As ML/256 can be smaller than x(ML), some matches are written in full that take more than the k bytes above. Then fewer than 6 bytes are left, and the output ends with
  fewer than 5 literals. Decoders that insist on the end rules can refuse it. From lengths of about 265000 bytes on, there may be no room left at all, not even for the last token;
  the library then writes outside its buffer.

The input goes on after the shortened match, so the anchor is its new end. (k is at least 3 by the rule before, so a shortened match has at least 783 bytes, 273 in v1.8.2.)

v1.9.2 and later also clear some entries of the table at this place. This cannot change the output, as no sequence fits any more.

## Last literals

R literals are left, from the anchor to n; o is the output size. If o + 1 + R + x(R) <= N they are all written. If not, let m = N - o - 1, and

- up to v1.9.2: m - (m + 240)/255 literals are written,
- from v1.9.3 on: m - (m + 241)/256. This is the greatest number that fits.

The older formula wastes one byte or more for some m: with m = 270 it gives 268 literals, though 269 fit. So the output is not always N bytes long.

The input can end anywhere then, and the last literals may be fewer than 5 only if the room was so small.

## Small cases and consequences

- n = 0 gives the byte 0, with 0 input bytes used, if N >= 1.
- n <= 12: literals only, cut as above.
- N = 1 gives a token of 0 and uses no input. For N <= 12 (and larger n) all output is literals, as no sequence fits.
- The output for N is not the start of the output for a larger N.
- If the input used is n, the output need not be the same as the one-shot function's, even if that would have fit: a sequence near the end of the output may have been given up. Example:
  the one-shot output of 13 zero bytes in v1.8.2 has 10 bytes, but N = 13 is needed to get it here.
- A result of the library can be compressed again with the one-shot function and give another output, as the limits are then other ones.

## Examples

Input as text, `a*13` being 13 times the letter a; output in hex, with a space between sequences and before distances. The same on all machines but for the last one.

| input | N | behaviour | input used | output |
|---|---|---|---|---|
| `a*13` | 12 | all | 11 | `b0 6161616161616161616161` |
| | 13 | r129, v1.7.3 | 12 | `c0 616161616161616161616161` |
| | 13 | v1.8.2 and later | 13 | `1361 0100 506161616161` |
| `0123456789ABCDEFGHIJ` | 16 | all | 14 | `e0 3031323334353637383941424344` (15 bytes) |
| | 17 | all | 15 | `f000 303132333435363738394142434445` |
| `a*1500` | 12 | all | 11 | as for `a*13` |
| | 13 | all but v1.8.2 | 789 | `1f61 0100 fffffe 506161616161` |
| | 13 | v1.8.2 | 281 | `1f61 0100 fe 7061616161616161` |
| `a*800` (length 794; the last output breaks the end rule) | 13 | all but v1.8.2 | 789 | `1f61 0100 fffffe 506161616161` |
| | 13 | v1.8.2 | 799 | `1f61 0100 ffffff0a 4061616161` |
| bytes 0 to 255, then 255 to 0 | 271 | to v1.9.2 | 268 | `f0fd` and the bytes (270) |
| | 271 | v1.9.3, v1.11.0 | 269 | `f0fe` and the bytes (271) |
| `abababbbbbababbbba`, twice | 24 | r129 on 64 bits | 36 | `206162 0200 34626262 0800 1961 1200 506262626261` |
| | 24 | v1.7.3 to v1.9.3; r129 on 32 bits | 30 | `206162 0200 34626262 0800 1061 1000 806162626262626162` |
| | 24 | v1.11.0 | 30 | `206162 0200 00 0100 03 0800 1061 0800 806162626262626162` |
