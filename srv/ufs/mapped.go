// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// The mapped model, ufs's default, keeps a client's owners, modes and
// device numbers in extended attributes beside each file, as QEMU's
// security_model=mapped-xattr does: user.virtfs.uid, .gid and .mode, of
// four bytes each, and .rdev, of eight, all little-endian. The files
// themselves are the server's.
const (
	mappedPrefix = "user.virtfs."
	mappedUid    = mappedPrefix + "uid"
	mappedGid    = mappedPrefix + "gid"
	mappedMode   = mappedPrefix + "mode"
	mappedRdev   = mappedPrefix + "rdev"
)

// The host modes of the files a client makes under the mapped model,
// whatever mode it asks for: the server's alone, so that it can serve
// the file whatever mode the client sets.
const (
	mappedFileMode = 0600
	mappedDirMode  = 0700
)

// The longest symlink target a mapped symlink's file is read for:
// Linux's PATH_MAX, which counts the terminating NUL.
const maxTarget = 4096 - 1

// isMapped reports whether name is one of the mapped model's attributes,
// which a client can neither read, write nor list.
func isMapped(name string) bool { return strings.HasPrefix(name, mappedPrefix) }

// getxattr, listxattr and setxattr reach n's attributes through its open
// file, if it has one, which a remove or a rename cannot take away, and
// otherwise through its path, a symlink's own.
func (n node) getxattr(name string, buf []byte) (int, error) {
	if n.file != nil {
		return unix.Fgetxattr(int(n.file.Fd()), name, buf)
	}
	return unix.Lgetxattr(n.path, name, buf)
}

func (n node) listxattr(buf []byte) (int, error) {
	if n.file != nil {
		return unix.Flistxattr(int(n.file.Fd()), buf)
	}
	return unix.Llistxattr(n.path, buf)
}

func (n node) setxattr(name string, value []byte) error {
	if n.file != nil {
		return unix.Fsetxattr(int(n.file.Fd()), name, value, 0)
	}
	return unix.Lsetxattr(n.path, name, value, 0)
}

// getMapped returns the size-byte attribute name of n, and whether n has
// it. A file on a filesystem without extended attributes has none, and
// so has a Linux symlink, which cannot carry a user.* attribute.
func getMapped(n node, name string, size int) (uint64, bool, error) {
	var buf [8]byte
	sz, err := n.getxattr(name, buf[:size])
	switch {
	case err == errNoAttr || err == unix.ENOTSUP || err == unix.EOPNOTSUPP || err == unix.EPERM:
		return 0, false, nil
	case err == unix.ERANGE, err == nil && sz != size:
		// Not a value the model wrote.
		return 0, false, &os.PathError{Op: "getxattr " + name, Path: n.path, Err: unix.EIO}
	case err != nil:
		return 0, false, &os.PathError{Op: "getxattr " + name, Path: n.path, Err: err}
	}

	var v [8]byte
	copy(v[:], buf[:size])
	return binary.LittleEndian.Uint64(v[:]), true, nil
}

func setMapped(n node, name string, size int, v uint64) error {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], v)
	if err := n.setxattr(name, buf[:size]); err != nil {
		return &os.PathError{Op: "setxattr " + name, Path: n.path, Err: err}
	}
	return nil
}

// mapStat lays n's mapped attributes over st, its host attributes. A
// file that has none is owned by 0:0, with its own mode and device
// number.
func mapStat(n node, st *stat) error {
	v, ok, err := getMapped(n, mappedUid, 4)
	if err != nil {
		return err
	}
	st.uid = uint32(v) // 0 if there is none

	if v, ok, err = getMapped(n, mappedGid, 4); err != nil {
		return err
	}
	st.gid = uint32(v)

	if err = mapMode(n, st); err != nil {
		return err
	}

	if v, ok, err = getMapped(n, mappedRdev, 8); err != nil {
		return err
	}
	if ok {
		st.rdev = v
	}
	return nil
}

// mapMode lays n's mapped mode over st.
func mapMode(n node, st *stat) error {
	v, ok, err := getMapped(n, mappedMode, 4)
	if ok {
		st.mode = clientMode(st.hostMode, uint32(v))
	}
	return err
}

// clientMode returns the mode a client sees for a file whose host mode
// is host and whose mode attribute is attr. The attribute gives the
// permissions; it gives the type only of a regular file, which may be a
// symlink or a special file the client made, so that no attribute can
// make a directory of a file or a file of a directory.
func clientMode(host, attr uint32) uint32 {
	typ := host & unix.S_IFMT
	if typ == unix.S_IFREG {
		switch t := attr & unix.S_IFMT; t {
		case unix.S_IFLNK, unix.S_IFCHR, unix.S_IFBLK, unix.S_IFIFO, unix.S_IFSOCK:
			typ = t
		}
	}
	return typ | attr&07777
}

// mapCreate records the attributes of a file a client has just made: its
// owner, its group, its mode with its type, and a device's number.
func mapCreate(n node, uid, gid, mode uint32, rdev uint64) error {
	if err := setMapped(n, mappedUid, 4, uint64(uid)); err != nil {
		return err
	}
	if err := setMapped(n, mappedGid, 4, uint64(gid)); err != nil {
		return err
	}
	if err := setMapped(n, mappedMode, 4, uint64(mode)); err != nil {
		return err
	}
	if typ := mode & unix.S_IFMT; typ == unix.S_IFCHR || typ == unix.S_IFBLK {
		return setMapped(n, mappedRdev, 8, rdev)
	}
	return nil
}

// unlistMapped removes the mapped model's attributes from list, a
// listxattr's NUL-terminated names.
func unlistMapped(list []byte) []byte {
	out := list[:0]
	for len(list) > 0 {
		i := bytes.IndexByte(list, 0)
		if i < 0 {
			break // no terminator: not a name
		}
		if !isMapped(string(list[:i])) {
			out = append(out, list[:i+1]...)
		}
		list = list[i+1:]
	}
	return out
}

// readTarget returns the target a mapped symlink's file holds.
func readTarget(p string) (string, error) {
	f, err := openFile(p, unix.O_RDONLY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()

	buf := make([]byte, maxTarget+1)
	n, err := io.ReadFull(f, buf)
	switch {
	case n > maxTarget:
		return "", &os.PathError{Op: "readlink", Path: p, Err: unix.ENAMETOOLONG}
	case err != nil && err != io.EOF && err != io.ErrUnexpectedEOF:
		return "", err
	}
	return string(buf[:n]), nil
}

// readlink returns the target of the symlink at p, whose attributes are
// st: a symlink of the host's, or under the mapped model a file that
// holds its target.
func (u *Ufs) readlink(p string, st *stat) (string, error) {
	switch {
	case st.hostTyp() == unix.S_IFLNK:
		return os.Readlink(p)
	case st.typ() == unix.S_IFLNK:
		return readTarget(p)
	default:
		return "", &os.PathError{Op: "readlink", Path: p, Err: unix.EINVAL}
	}
}
