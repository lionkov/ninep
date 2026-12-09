// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "testing"

func TestLinuxMode(t *testing.T) {
	for _, tc := range []struct {
		mode  uint32
		ext   string
		lmode uint32
		dtype uint8
	}{
		{0644, "", SIFREG | 0644, DTREG},
		{DMDIR | 0755, "", SIFDIR | 0755, DTDIR},
		{DMSYMLINK | 0777, "target", SIFLNK | 0777, DTLNK},
		{DMNAMEDPIPE | 0600, "", SIFIFO | 0600, DTFIFO},
		{DMSOCKET | 0600, "", SIFSOCK | 0600, DTSOCK},
		{DMDEVICE | 0620, "c 1 3", SIFCHR | 0620, DTCHR},
		{DMDEVICE | 0660, "b 8 1", SIFBLK | 0660, DTBLK},
		{DMSETUID | DMSETGID | 0755, "", SIFREG | SISUID | SISGID | 0755, DTREG},
	} {
		if got := LinuxMode(tc.mode, tc.ext); got != tc.lmode {
			t.Errorf("LinuxMode(%#o, %q) = %#o, want %#o", tc.mode, tc.ext, got, tc.lmode)
		}
		if got := DirMode(tc.lmode); got != tc.mode {
			t.Errorf("DirMode(%#o) = %#o, want %#o", tc.lmode, got, tc.mode)
		}
		if got := DirentType(tc.lmode); got != tc.dtype {
			t.Errorf("DirentType(%#o) = %d, want %d", tc.lmode, got, tc.dtype)
		}
	}

	if got, want := DirMode(SIFDIR|SISVTX|01777), uint32(DMDIR|0777); got != want {
		t.Errorf("DirMode of a sticky directory = %#o, want %#o", got, want)
	}
}

// LinuxDev agrees with glibc's makedev, whose values these are.
func TestLinuxDev(t *testing.T) {
	for _, tc := range []struct {
		major, minor uint32
		dev          uint64
	}{
		{0, 0, 0},
		{1, 3, 0x103},
		{8, 1, 0x801},
		{259, 65536, 0x10010300},
		{4096, 256, 0x100000100000},
		{1 << 31, 1 << 31, 0x8000080000000000},
	} {
		dev := LinuxDev(tc.major, tc.minor)
		if dev != tc.dev {
			t.Errorf("LinuxDev(%d, %d) = %#x, want %#x", tc.major, tc.minor, dev, tc.dev)
		}
		if LinuxMajor(dev) != tc.major || LinuxMinor(dev) != tc.minor {
			t.Errorf("%#x decodes to %d, %d", dev, LinuxMajor(dev), LinuxMinor(dev))
		}
	}
}
