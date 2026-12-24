// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

package lz4

// CompressLinux is Compress with the output of the Linux kernel's "lz4" from 4.11 on,
// which is that of v1.7.3. It has that release's accelerations and levels too.
func CompressLinux(dst, src []byte) []byte { return Version{Release: V1_7_3}.Compress(dst, src) }

// CompressLinuxHC is the same for "lz4hc", whose level is 9 in most of its uses.
func CompressLinuxHC(dst, src []byte, level int) []byte {
	return Version{Release: V1_7_3}.CompressHC(dst, src, level)
}

// CompressLinuxOld is Compress with the output of "lz4" in Linux 3.11 to 4.10, which
// is that of r116, and of ZFS. Vendors have the older code in newer kernels, and the
// newer in older ones, so try both.
func CompressLinuxOld(dst, src []byte) []byte { return Version{Release: R116}.Compress(dst, src) }

// CompressLinuxOldHC is CompressLinuxOld for "lz4hc". It has no levels.
//
// The kernel has a fault, and so its output may expand to something else than src: of
// the right size, but with up to 3 wrong bytes near the end. On 32-bit machines the
// output differs, and is always right.
func CompressLinuxOldHC(dst, src []byte, machine Machine) []byte {
	if len(src) > maxInput {
		panic("lz4: input too long")
	}
	f := finders.Get().(*finder)
	defer finders.Put(f)
	f.prepare(src, Version{Release: R116, Machine: machine}, settings{tries: 256})
	defer f.done()
	f.fault = 8
	if machine == LittleEndian32 {
		f.fault = 4
	}
	o := output{src: src, dst: dst, limit: noLimit, release: R116}
	f.lazy(&o)
	dst, _ = o.end()
	return dst
}
