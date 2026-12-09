// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "strings"

// Linux's file types and mode bits, which 9P2000.L carries whatever
// system the server and the client run on.
const (
	SIFMT   = 0170000 // mask for the file type
	SIFSOCK = 0140000
	SIFLNK  = 0120000
	SIFREG  = 0100000
	SIFBLK  = 0060000
	SIFDIR  = 0040000
	SIFCHR  = 0020000
	SIFIFO  = 0010000
	SISUID  = 0004000
	SISGID  = 0002000
	SISVTX  = 0001000
)

// LinuxMode returns the Linux mode of a file whose 9P2000.u mode is mode
// and whose extension is ext. Its type is the one DMDIR, DMSYMLINK,
// DMNAMEDPIPE, DMSOCKET or DMDEVICE gives, a device being a block device
// unless ext names a character device, or else a regular file; DMSETUID
// and DMSETGID are its setuid and setgid bits.
func LinuxMode(mode uint32, ext string) uint32 {
	var lmode uint32
	switch {
	case mode&DMDIR != 0:
		lmode = SIFDIR
	case mode&DMSYMLINK != 0:
		lmode = SIFLNK
	case mode&DMNAMEDPIPE != 0:
		lmode = SIFIFO
	case mode&DMSOCKET != 0:
		lmode = SIFSOCK
	case mode&DMDEVICE != 0 && strings.HasPrefix(ext, "c"):
		lmode = SIFCHR
	case mode&DMDEVICE != 0:
		lmode = SIFBLK
	default:
		lmode = SIFREG
	}

	lmode |= mode & 0777
	if mode&DMSETUID != 0 {
		lmode |= SISUID
	}
	if mode&DMSETGID != 0 {
		lmode |= SISGID
	}
	return lmode
}

// DirMode returns the 9P2000.u mode of a file whose Linux mode is lmode,
// the inverse of LinuxMode. 9P2000.u has no sticky bit, and a regular
// file no type bit.
func DirMode(lmode uint32) uint32 {
	var mode uint32
	switch lmode & SIFMT {
	case SIFDIR:
		mode = DMDIR
	case SIFLNK:
		mode = DMSYMLINK
	case SIFIFO:
		mode = DMNAMEDPIPE
	case SIFSOCK:
		mode = DMSOCKET
	case SIFCHR, SIFBLK:
		mode = DMDEVICE
	}

	mode |= lmode & 0777
	if lmode&SISUID != 0 {
		mode |= DMSETUID
	}
	if lmode&SISGID != 0 {
		mode |= DMSETGID
	}
	return mode
}

// DirentType returns the type a Treaddir entry gives a file whose Linux
// mode is lmode.
func DirentType(lmode uint32) uint8 {
	switch lmode & SIFMT {
	case SIFIFO:
		return DTFIFO
	case SIFCHR:
		return DTCHR
	case SIFDIR:
		return DTDIR
	case SIFBLK:
		return DTBLK
	case SIFREG:
		return DTREG
	case SIFLNK:
		return DTLNK
	case SIFSOCK:
		return DTSOCK
	}
	return DTUNKNOWN
}

// LinuxDev returns Linux's encoding of the device number major, minor,
// glibc's makedev, which 9P2000.L carries.
func LinuxDev(major, minor uint32) uint64 {
	return uint64(minor&0xff) | uint64(major&0xfff)<<8 |
		uint64(minor&^0xff)<<12 | uint64(major&^0xfff)<<32
}

// LinuxMajor returns the major number of the device LinuxDev encoded.
func LinuxMajor(dev uint64) uint32 { return uint32(dev>>8&0xfff | dev>>32&^0xfff) }

// LinuxMinor returns the minor number of the device LinuxDev encoded.
func LinuxMinor(dev uint64) uint32 { return uint32(dev&0xff | dev>>12&^0xff) }
