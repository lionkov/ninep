// Copyright 2012 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"os"
	"strconv"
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

// lockFile opens the file that f has open as a new open file description,
// to hold one lock owner's locks. It opens it through /proc, which
// reaches a file that has been removed, for reading and writing, which
// locks of either type need, if it can, and otherwise as f is open; it
// neither waits for a fifo's other end nor takes a terminal.
func lockFile(f *os.File) (*os.File, error) {
	p := "/proc/self/fd/" + strconv.Itoa(int(f.Fd()))
	const flags = unix.O_NONBLOCK | unix.O_NOCTTY
	lf, err := openFile(p, unix.O_RDWR|flags, 0)
	if err == nil {
		return lf, nil
	}
	mode, ferr := unix.FcntlInt(f.Fd(), unix.F_GETFL, 0)
	if ferr != nil || mode&unix.O_ACCMODE == unix.O_RDWR {
		return nil, err
	}
	return openFile(p, mode&unix.O_ACCMODE|flags, 0)
}

// setlk and getlk take, release and test the locks of an open file
// description, not of the process: one lock owner's conflict with every
// other owner's, though all are the server's, and closing one file does
// not release the locks of another.
func setlk(f *os.File, lk *unix.Flock_t) error {
	return unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK, lk)
}

func getlk(f *os.File, lk *unix.Flock_t) error {
	return unix.FcntlFlock(f.Fd(), unix.F_OFD_GETLK, lk)
}
