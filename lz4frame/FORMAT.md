# The LZ4 frame, and the legacy frame

What a decoder must accept, and what it should refuse. Written from the published description of the frame, a reading
of LZ4 r116 to v1.11.1 and of the Linux kernel, and experiment, in its own words: it holds no text or code of theirs. What each release writes is in
[SPEC.md](SPEC.md). The block inside is in [../lz4/FORMAT.md](../lz4/FORMAT.md). Other containers that hold LZ4 blocks are in
[OTHERS.md](OTHERS.md).

"The library" is liblz4's `LZ4F_decompress`; "the tool" is the program `lz4`. All numbers in the formats are little-endian. Bytes are in hex.

A file is told apart by its first four bytes:

| bytes | number | |
|---|---|---|
| `04 22 4D 18` | 0x184D2204 | [frame](#frame) |
| `50 2A 4D 18` to `5F 2A 4D 18` | 0x184D2A50 to 0x184D2A5F | [skippable frame](#skippable-frame) |
| `02 21 4C 18` | 0x184C2102 | [legacy frame](#legacy-frame) |

## Frame

In order:

| | bytes |
|---|---|
| magic | 4 |
| flags | 1 |
| block size code | 1 |
| content size, if flagged | 8 |
| dictionary id, if flagged | 4 |
| header check | 1 |
| blocks | any number |
| end mark | 4, all 0 |
| content checksum, if flagged | 4 |

So the header takes 7, 11, 15 or 19 bytes.

### Flags

| bit | value | |
|---|---|---|
| 7, 6 | C0 | version: must be 01 (bit 6 set, bit 7 clear) |
| 5 | 20 | set: blocks are independent. Clear: [linked](#linked-blocks) |
| 4 | 10 | each block is followed by its checksum |
| 3 | 08 | content size present |
| 2 | 04 | content checksum present |
| 1 | 02 | reserved, must be 0 |
| 0 | 01 | dictionary id present |

### Block size code

Bits 6 to 4 give the most bytes a block may expand to. The other bits, 7 and 3 to 0, are reserved and must be 0.

| code | byte | block |
|---|---|---|
| 4 | 40 | 64 KB = 65536 |
| 5 | 50 | 256 KB = 262144 |
| 6 | 60 | 1 MB = 1048576 |
| 7 | 70 | 4 MB = 4194304 |

0 to 3 are not valid. The code is a maximum: any block, not only the last, may be shorter.

### Content size

The number of bytes the whole frame expands to. A frame that ends with another count is in error. The library takes a size
of **0 as "not known"** and does not check it; its writers leave the field out when the size is 0. Do the same.

Do not reserve memory by this number unchecked: it can be anything.

### Dictionary id

A number that names the dictionary, for the application. The library reads it and does nothing with it. A decoder should offer it to the caller, and need not refuse. The
field can be absent though a dictionary is needed.

### Header check

One byte: bits 15 to 8 of the [XXH32](#xxh32) (seed 0) of the header from the flags to the last optional field, without the
magic and without the check itself. That is 2, 6, 10 or 14 bytes.

Some old files have a check made over other bytes; see Kafka in [OTHERS.md](OTHERS.md). Refuse them unless asked.

### Blocks

Each block:

| | bytes |
|---|---|
| size | 4 |
| data | as many as the size says |
| block checksum, if flagged | 4 |

- Bit 31 of the size clear: data is an LZ4 block, of that many bytes.
- Bit 31 set: the other 31 bits are the length, and the data is **stored**: it is the output itself.
- All 32 bits 0: the end mark. No checksum follows it other than the content's.

The size, without bit 31, must not exceed the maximum block size, for either kind. A compressed block may be larger than what it
expands to, though not larger than the maximum; the library's writers never make one, except up to v1.9.3 one of equal size.
No block may expand to more than the maximum. One may expand to nothing.

**A stored block of length 0** (`00 00 00 80`) is an empty block. Up to v1.9.2 the library takes it as the end mark; from v1.9.3 it goes on. Go on.

**Block checksum**: XXH32, seed 0, of the data as it is in the file (compressed, if it is), without the size.

### Linked blocks

With flag 20 clear, a block may refer to output of the blocks before it in the frame, stored ones included, up to 65535 bytes back: what
a dictionary is to a single block. The distance is counted in the output, whatever the number of blocks it spans. Keep the last 64 KB.

With the flag set, every block stands alone, and an offset before its start is an error.

A frame of one block has nothing to link; the library sets the flag there.

**With a dictionary** (up to the last 64 KB of it count): in linked frames it lies before the first block's output, and remains in reach until 64 KB of output push it out. In
independent frames it lies directly before each block.

### End

The end mark, then XXH32 (seed 0) of the whole output, if flagged. For an empty frame that is `05 5D CC 02`.

Input that stops before the end mark, or before the checksum, is truncated. The data so far can be given along with the error.

### After the end

Any number of frames may follow one another, of all three kinds, mixed. The output is that of all, in order. A frame owes nothing to the one before: no history, no
settings. The library stops after each frame and reports it; the tool goes on to the end of the file.

Trailing bytes that are not a frame:

| | the tool |
|---|---|
| r116 to r127, r130 to v1.9.3 | ignores them if there are at least 4, and succeeds |
| r128, v1.9.4 on | keeps the output, reports an error |

A decoder should give the data and report what follows separately, so that a caller who expects padding can accept it.

## Skippable frame

Magic, a 4-byte length, and that many bytes (up to 2^32 - 1) with a meaning of their own. The length does not include itself. Decoders jump over it; it gives no output. A
length of 0 is valid. Of the 16 magics none has a meaning in LZ4 itself.

## XXH32

A 32-bit hash of any bytes with a 32-bit seed. All arithmetic is modulo 2^32; "rotate" is to the left. Five constants:

| | decimal | hex |
|---|---|---|
| A | 2654435761 | 9E3779B1 |
| B | 2246822519 | 85EBCA77 |
| C | 3266489917 | C2B2AE3D |
| D | 668265263 | 27D4EB2F |
| E | 374761393 | 165667B1 |

**Inputs of 16 bytes or more** go first through four lanes, which start at seed + A + B, seed + B, seed, and seed - A. Take each full 16 bytes in turn as four little-endian
words, one per lane, and replace

    lane by rotate(lane + word * B, 13) * A

Then h is the sum of the lanes rotated by 1, 7, 12 and 18, in the same order.

**Shorter inputs**: h = seed + E.

Then for all:

1. Add the length of the input (modulo 2^32) to h.
2. For each further full 4 bytes of what is left (0 to 15 bytes), as a little-endian word: h becomes rotate(h + word * C, 17) * D.
3. For each byte still left: h becomes rotate(h + byte * E, 11) * A.
4. h becomes h xor (h >> 15); multiply by B; h becomes h xor (h >> 13); multiply by C; h becomes h xor (h >> 16).

| input | seed 0 | seed 1 |
|---|---|---|
| nothing | 02CC5D05 | 0B2CB792 |
| `a` | 550D7456 | F514706F |
| `abc` | 32D153FF | AA3DA8FF |
| `0123456789abcdef` | C2C45B69 | F31FE1CF |
| the 100 bytes 00, 01 ... 63 | 7F89BA44 | 858AFCD2 |

In a file the hash is little-endian: that of `abc` is `FF 53 D1 32`.

## Legacy frame

The format before the frame, still written by `lz4 -l` and read by the Linux kernel.

| | bytes |
|---|---|
| magic | 4 |
| blocks: size | 4 |
| blocks: data | as many as the size says |

- The data is always an LZ4 block. There are no stored blocks, no flags and no checksums.
- Every block expands to 8 MB = 8388608 bytes, except the last, which has what remains. Accept shorter ones elsewhere too: the tool and the kernel proper do. More is an error.
- Blocks are independent.
- A size is at most 8421520, the most an 8 MB block can take (8 MB + 8 MB / 255 + 16).
- **No end mark.** The frame ends with the file, or where something follows that is not a block.

The magic alone is an empty file. The writers make no block then.

### Where it ends

What to do at a place where a block's size is expected:

| there is | meaning |
|---|---|
| nothing | end |
| the legacy magic | another legacy frame |
| the frame's or a skippable magic | that kind of frame |
| 0 | end; what follows is padding or not ours |
| exactly 4 bytes, whose number is the size of the output so far modulo 2^32 | end; an [appended size](#in-the-linux-kernel) |
| 1 to 3 bytes | end, trailing bytes |
| any other number above 8421520 | end, trailing bytes |
| any other | a block; if fewer bytes than that are left, it is truncated |

No magic can be mistaken for a size, as they are all larger than the bound. An appended size cannot be a block either, as nothing follows it. But an appended size with more after it
can be: only a container can tell.

The tool differs: it treats 0 as an error up to v1.10.0, and as the end from v1.11.0. An appended size up to the bound makes every release of it fail, after it has written all the data. A
larger one is trailing bytes (above).

### In the Linux kernel

**Kernel images** compressed with LZ4 are made by feeding the kernel to `lz4 -l` at level 9 (`lz4c -l -c1`, which is the same level, up to Linux 6.12). When the image is one that a small loader in front unpacks
(x86, arm, mips and others), the build appends the **expanded size, 4 bytes little-endian** (the total of the input files, modulo 2^32). It is outside the frame.

`Image.lz4`, as on arm64, is for the boot loader to unpack. Up to 5.16 it has the appended size too, from 5.17 not. A change merged in December 2026, after 7.4, makes it
a [frame](#frame) instead, with independent blocks: `lz4 -BI -9`.

The kernel's reader:

- needs the legacy magic at the start, and knows no other frame
- skips the legacy magic wherever a block's size could be, so concatenated frames work
- when the input is in memory, as it normally is: ends if fewer than 4 bytes are left, or at a size of 0 (since 5.14; earlier, both are errors)
- refuses a block that reaches past the input (older ones without checking in every case)
- expands each block to at most 8 MB

The small loader differs in one thing: it takes the last 4 bytes as the size, and gives each block its expanded size from that: 8 MB while so much remains, then the rest. It does not look at how much
input the block should use. So for it **all blocks but the last must be of exactly 8 MB**, and a wrong appended size is fatal.

**Initial RAM disks** (cpio archives) use the same frame, several of which may be put behind one another, with zero bytes between them for alignment. After the end of one the kernel looks for the
next archive, compressed or not, past the zeros. So "0 ends the frame" is what makes padding work.

**Android**: RAM disks in boot images are legacy frames too, if the device chooses LZ4; the platform's build makes them with `lz4 -l -12 --favor-decSpeed` (the last has no effect with `-l`). So is the
kernel if it is an `Image.lz4` of the above. A boot image holds each with its length in the header, padded with zeros to a page. If the vendor's and
the generic RAM disk are both compressed so, the boot loader puts them directly one after the other, and the kernel reads them as one input: two magics, no end between them. (From Android's documentation; not tried.)

## What to refuse

Tried with every release of the library, r123 to v1.11.1. "All" refuse or accept as in the last column unless a difference is stated.

| case | recommended | library |
|---|---|---|
| version other than 01, reserved bit set, block size code 0 to 3 | error | the same |
| header check wrong | error | the same |
| block checksum flag, dictionary id flag | accept | up to v1.7.5: error |
| content size flag, skippable frame | accept | up to r127: error |
| content size 0 and data present | accept | the same |
| content size wrong | error | the same from r128 |
| content checksum or block checksum wrong | error | the same |
| size of a block above the maximum | error | the same |
| compressed block larger than its output | accept | the same |
| block expands beyond the maximum | error | the same |
| compressed block that expands to nothing | accept | the same |
| stored block of length 0 | accept, go on | up to v1.9.2: end of the frame |
| offset before the block's start, independent | error | the same |
| no end mark, or no checksum after it | error: truncated | asks for more input |
| legacy magic | accept | error; only the tool reads it |

## Examples

Verified with every release that knows the features.

| frame | output |
|---|---|
| `04 22 4D 18 60 40 82` `00 00 00 00` | nothing |
| `04 22 4D 18 60 40 82` `03 00 00 80 61 62 63` `00 00 00 00` | `abc`, stored |
| `04 22 4D 18 60 40 82` `0A 00 00 00 13 61 01 00 50 62 63 64 65 66` `00 00 00 00` | `aaaaaaaabcdef` |
| `04 22 4D 18 64 40 A7` `03 00 00 80 61 62 63` `00 00 00 00` `FF 53 D1 32` | `abc`, content checksum |
| `04 22 4D 18 70 40 AD` `0A 00 00 00 13 61 01 00 50 62 63 64 65 66 51 05 9E D9` `00 00 00 00` | `aaaaaaaabcdef`, block checksum |
| `04 22 4D 18 68 40 03 00 00 00 00 00 00 00 87` `03 00 00 80 61 62 63` `00 00 00 00` | `abc`, content size 3 |
| `04 22 4D 18 69 40 03 00 00 00 00 00 00 00 07 00 00 00 0A` `03 00 00 80 61 62 63` `00 00 00 00` | `abc`, content size 3 and dictionary id 7 |
| `04 22 4D 18 40 40 C0` `08 00 00 80 61 62 63 64 65 66 67 68` `09 00 00 00 04 08 00 50 56 56 56 56 56` `00 00 00 00` | `abcdefghabcdefghVVVVV`: the second block, linked, copies 8 bytes from the stored one |
| `04 22 4D 18 60 40 82` `03 00 00 80 61 62 63` `00 00 00 80` `03 00 00 80 64 65 66` `00 00 00 00` | `abcdef` from v1.9.3; `abc` before |
| `50 2A 4D 18 05 00 00 00 68 65 6C 6C 6F` | nothing (skippable) |
| `02 21 4C 18` `0A 00 00 00 13 61 01 00 50 62 63 64 65 66` | `aaaaaaaabcdef` (legacy) |
| the last with `0D 00 00 00` behind it | the same; the 4 bytes are the appended size, and the tool reports an error |
| `02 21 4C 18` | nothing (legacy) |

Refused:

| frame | why |
|---|---|
| `04 22 4D 18 60 40 00` ... | header check |
| the linked example with flags `60` and check `82` | the second block refers to the first |
| `04 22 4D 18 60 40 82` `01 00 01 80` + 65537 bytes `00 00 00 00` | stored block above 64 KB |
