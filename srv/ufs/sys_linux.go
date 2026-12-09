// Copyright 2012 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"os"
	"unsafe"

	"github.com/lionkov/ninep"
	"golang.org/x/sys/unix"
)

// The timestamps utimensat leaves as they are, or sets to the present.
const (
	utimeOmit = unix.UTIME_OMIT
	utimeNow  = unix.UTIME_NOW
)

// errNoAttr is getxattr's errno for an attribute the file does not have.
const errNoAttr = unix.ENODATA

// The 9P2000.L open flags only Linux has, with its own value for each.
var osOpenFlags = []openFlag{
	{ninep.LONOATIME, unix.O_NOATIME},
}

func fdatasync(f *os.File) error { return unix.Fdatasync(int(f.Fd())) }

// futimens sets the access and modification times of the open file f, as
// utimensat(2) sets a path's. It is utimensat with no path, which is how
// the C library makes futimens(3); x/sys/unix offers neither futimens nor
// a utimensat without a path.
func futimens(f *os.File, ts *[2]unix.Timespec) error {
	_, _, e := unix.Syscall6(unix.SYS_UTIMENSAT, f.Fd(), 0, uintptr(unsafe.Pointer(ts)), 0, 0, 0)
	if e != 0 {
		return e
	}
	return nil
}

func statfsOf(s *unix.Statfs_t) ninep.Statfs {
	return ninep.Statfs{
		Type:    uint32(s.Type),
		Bsize:   uint32(s.Bsize),
		Blocks:  s.Blocks,
		Bfree:   s.Bfree,
		Bavail:  s.Bavail,
		Files:   s.Files,
		Ffree:   s.Ffree,
		Fsid:    uint64(uint32(s.Fsid.Val[0])) | uint64(uint32(s.Fsid.Val[1]))<<32,
		Namelen: uint32(s.Namelen),
	}
}

// setlk and getlk take, release and test the locks of an open file
// description, not of the process: each client's open conflicts with the
// others', though all are the server's, and closing one file does not
// release the locks of another.
func setlk(f *os.File, lk *unix.Flock_t) error {
	return unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK, lk)
}

func getlk(f *os.File, lk *unix.Flock_t) error {
	return unix.FcntlFlock(f.Fd(), unix.F_OFD_GETLK, lk)
}
