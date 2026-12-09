// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"errors"
	"os"

	"github.com/lionkov/ninep"
	"golang.org/x/sys/unix"
)

// openFile opens p with the host's open flags and, for a file it makes,
// mode, whose setuid, setgid and sticky bits os.OpenFile would drop.
func openFile(p string, flags int, mode uint32) (*os.File, error) {
	for {
		fd, err := unix.Open(p, flags|unix.O_CLOEXEC, mode)
		switch err {
		case nil:
			return os.NewFile(uintptr(fd), p), nil
		case unix.EINTR:
			continue
		default:
			return nil, &os.PathError{Op: "open", Path: p, Err: err}
		}
	}
}

type openFlag struct {
	lo   uint32 // ninep.LO*
	host int
}

// The 9P2000.L open flags the host is given, with its value for each. A
// client's O_CREAT, O_NOCTTY, O_ASYNC, O_DIRECT, O_LARGEFILE and
// O_CLOEXEC are not: Tlcreate does the creating, and the others concern
// the client's open file, not the server's.
var openFlags = []openFlag{
	{ninep.LOEXCL, unix.O_EXCL},
	{ninep.LOTRUNC, unix.O_TRUNC},
	{ninep.LOAPPEND, unix.O_APPEND},
	{ninep.LONONBLOCK, unix.O_NONBLOCK},
	{ninep.LODSYNC, unix.O_DSYNC},
	{ninep.LODIRECTORY, unix.O_DIRECTORY},
	{ninep.LONOFOLLOW, unix.O_NOFOLLOW},
	{ninep.LOSYNC, unix.O_SYNC},
}

// hostFlags returns the host's open flags for the LO* flags of a Tlopen
// or Tlcreate, whose access mode srv has checked.
func hostFlags(lo uint32) int {
	var flags int
	switch lo & ninep.LOACCMODE {
	case ninep.LOWRONLY:
		flags = unix.O_WRONLY
	case ninep.LORDWR:
		flags = unix.O_RDWR
	default:
		flags = unix.O_RDONLY
	}

	for _, table := range [][]openFlag{openFlags, osOpenFlags} {
		for _, f := range table {
			if lo&f.lo != 0 {
				flags |= f.host
			}
		}
	}
	return flags
}

// hostMode returns the mode the host file a client makes is given: the
// one asked for, or under the mapped model the server's own.
func (u *Ufs) hostMode(mode, mapped uint32) uint32 {
	if u.Passthrough {
		return mode & 07777
	}
	return mapped
}

// made finishes a file a client has just made at n. It gives the file
// mode, which the server's umask may have narrowed, or under the mapped
// model records mode, which holds the file's type, uid, gid and a
// device's number rdev. If it cannot, it removes the file.
func (u *Ufs) made(n node, mode, uid, gid uint32, rdev uint64) error {
	var err error
	if u.Passthrough {
		err = hostChmod(n, mode&07777)
	} else {
		err = mapCreate(n, uid, gid, mode, rdev)
	}

	if err != nil {
		os.Remove(n.path)
	}
	return err
}

// hostChmod sets the permissions of n, which must not be a symlink: chmod(2)
// would change its target's.
func hostChmod(n node, mode uint32) error {
	var err error
	if n.file != nil {
		err = unix.Fchmod(int(n.file.Fd()), mode)
	} else {
		err = unix.Chmod(n.path, mode)
	}

	if err != nil {
		return &os.PathError{Op: "chmod", Path: n.path, Err: err}
	}
	return nil
}

// create opens the regular file p with the host's open flags, making it
// with mode, owned under the mapped model by uid and gid, if it is not
// there. A file that is there is opened as it is, unless flags hold
// O_EXCL: its owner and mode stay its own.
func (u *Ufs) create(p string, flags int, mode, uid, gid uint32) (*os.File, error) {
	f, err := openFile(p, flags|unix.O_CREAT|unix.O_EXCL, u.hostMode(mode, mappedFileMode))
	if errors.Is(err, unix.EEXIST) && flags&unix.O_EXCL == 0 {
		return openFile(p, flags, 0)
	}
	if err != nil {
		return nil, err
	}

	if err := u.made(node{path: p, file: f}, unix.S_IFREG|mode&07777, uid, gid, 0); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// mkdir makes the directory p with mode, owned under the mapped model by
// uid and gid.
func (u *Ufs) mkdir(p string, mode, uid, gid uint32) error {
	if err := unix.Mkdir(p, u.hostMode(mode, mappedDirMode)); err != nil {
		return &os.PathError{Op: "mkdir", Path: p, Err: err}
	}
	return u.made(node{path: p}, unix.S_IFDIR|mode&07777, uid, gid, 0)
}

// symlink makes p a symlink to target, owned under the mapped model by
// uid and gid. The mapped model's symlink is a regular file that holds
// the target, since Linux keeps user.* attributes off a symlink.
func (u *Ufs) symlink(target, p string, uid, gid uint32) error {
	if u.Passthrough {
		if err := unix.Symlink(target, p); err != nil {
			return &os.LinkError{Op: "symlink", Old: target, New: p, Err: err}
		}
		return nil
	}

	f, err := openFile(p, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, mappedFileMode)
	if err != nil {
		return err
	}
	_, err = f.WriteString(target)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(p)
		return err
	}

	return u.made(node{path: p}, unix.S_IFLNK|0777, uid, gid, 0)
}

// mknod makes p a file of the type and permissions mode gives, a device
// numbered major, minor, owned under the mapped model by uid and gid. A
// type of 0 makes a regular file, as mknod(2) does. Under the mapped
// model every one is a regular file whose attributes give its type.
func (u *Ufs) mknod(p string, mode, major, minor, uid, gid uint32) error {
	typ := mode & unix.S_IFMT
	switch typ {
	case 0:
		typ = unix.S_IFREG
	case unix.S_IFREG, unix.S_IFCHR, unix.S_IFBLK, unix.S_IFIFO, unix.S_IFSOCK:
	default:
		return &os.PathError{Op: "mknod", Path: p, Err: unix.EINVAL}
	}
	mode = typ | mode&07777

	var err error
	switch {
	case !u.Passthrough || typ == unix.S_IFREG:
		var f *os.File
		if f, err = openFile(p, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, u.hostMode(mode, mappedFileMode)); err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			os.Remove(p)
			return err
		}
	case typ == unix.S_IFIFO:
		err = unix.Mkfifo(p, mode&07777)
	default:
		err = unix.Mknod(p, mode, int(unix.Mkdev(major, minor)))
	}
	if err != nil {
		return &os.PathError{Op: "mknod", Path: p, Err: err}
	}

	return u.made(node{path: p}, mode, uid, gid, ninep.LinuxDev(major, minor))
}

// link makes new a hard link to the file at old, which is the symlink
// itself if old is one.
func link(old, new string) error {
	if err := unix.Linkat(unix.AT_FDCWD, old, unix.AT_FDCWD, new, 0); err != nil {
		return &os.LinkError{Op: "link", Old: old, New: new, Err: err}
	}
	return nil
}
