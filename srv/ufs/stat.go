// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"

	"github.com/lionkov/ninep"
	"golang.org/x/sys/unix"
)

// A node names a file to the calls that read or change it: by its open
// file, if it has one, which stays the same file through a rename or an
// unlink, and otherwise by its path.
type node struct {
	path string
	file *os.File
}

// A stat is what a client is told of a file: the host's attributes, with
// those of the mapped model laid over them.
type stat struct {
	hostMode uint32 // the host's file type and permissions
	mode     uint32 // the client's: an S_IF* type and the permission bits
	uid      uint32
	gid      uint32
	rdev     uint64 // Linux's encoding, which 9P2000.L carries
	ino      uint64
	nlink    uint64
	size     uint64
	blksize  uint64
	blocks   uint64 // of 512 bytes
	atime    ninep.Timespec
	mtime    ninep.Timespec
	ctime    ninep.Timespec
}

// hostStat returns the host's attributes of n.
func (n node) hostStat() (*stat, error) {
	var st unix.Stat_t
	if n.file != nil {
		if err := unix.Fstat(int(n.file.Fd()), &st); err != nil {
			return nil, &os.PathError{Op: "fstat", Path: n.path, Err: err}
		}
	} else if err := unix.Lstat(n.path, &st); err != nil {
		return nil, &os.PathError{Op: "lstat", Path: n.path, Err: err}
	}

	return statOf(&st), nil
}

// statOf converts the host's stat, whose field types vary from system
// to system.
func statOf(st *unix.Stat_t) *stat {
	rdev := uint64(st.Rdev)
	return &stat{
		hostMode: uint32(st.Mode),
		mode:     uint32(st.Mode),
		uid:      st.Uid,
		gid:      st.Gid,
		rdev:     linuxDev(unix.Major(rdev), unix.Minor(rdev)),
		ino:      uint64(st.Ino),
		nlink:    uint64(st.Nlink),
		size:     uint64(st.Size),
		blksize:  uint64(st.Blksize),
		blocks:   uint64(st.Blocks),
		atime:    timespec(st.Atim),
		mtime:    timespec(st.Mtim),
		ctime:    timespec(st.Ctim),
	}
}

func timespec(ts unix.Timespec) ninep.Timespec {
	return ninep.Timespec{Sec: uint64(ts.Sec), Nsec: uint64(ts.Nsec)}
}

// linuxDev returns Linux's encoding of the device number major, minor,
// glibc's makedev, whatever the host's own.
func linuxDev(major, minor uint32) uint64 {
	return uint64(minor&0xff) | uint64(major&0xfff)<<8 |
		uint64(minor&^0xff)<<12 | uint64(major&^0xfff)<<32
}

func linuxMajor(dev uint64) uint32 { return uint32(dev>>8&0xfff | dev>>32&^0xfff) }

func linuxMinor(dev uint64) uint32 { return uint32(dev&0xff | dev>>12&^0xff) }

func (st *stat) typ() uint32 { return st.mode & unix.S_IFMT }

func (st *stat) hostTyp() uint32 { return st.hostMode & unix.S_IFMT }

func (st *stat) qid() *ninep.Qid {
	q := &ninep.Qid{
		Path:    st.ino,
		Version: uint32(int64(st.mtime.Sec)*1000 + int64(st.mtime.Nsec)/1000000),
	}

	switch st.typ() {
	case unix.S_IFDIR:
		q.Type = ninep.QTDIR
	case unix.S_IFLNK:
		q.Type = ninep.QTSYMLINK
	}
	return q
}

// attr returns the file's attributes as Rgetattr carries them.
func (st *stat) attr() *ninep.Attr {
	return &ninep.Attr{
		Valid:   ninep.GABASIC,
		Qid:     *st.qid(),
		Mode:    st.mode,
		Uid:     st.uid,
		Gid:     st.gid,
		Nlink:   st.nlink,
		Rdev:    st.rdev,
		Size:    st.size,
		Blksize: st.blksize,
		Blocks:  st.blocks,
		Atime:   st.atime,
		Mtime:   st.mtime,
		Ctime:   st.ctime,
	}
}

// npMode returns the file's mode as a 9P2000 stat carries it. The file
// types other than a directory, and the setuid and setgid bits, are
// 9P2000.u's.
func (st *stat) npMode(dotu bool) uint32 {
	mode := st.mode & 0777
	if st.typ() == unix.S_IFDIR {
		mode |= ninep.DMDIR
	}
	if !dotu {
		return mode
	}

	switch st.typ() {
	case unix.S_IFLNK:
		mode |= ninep.DMSYMLINK
	case unix.S_IFSOCK:
		mode |= ninep.DMSOCKET
	case unix.S_IFIFO:
		mode |= ninep.DMNAMEDPIPE
	case unix.S_IFBLK, unix.S_IFCHR:
		mode |= ninep.DMDEVICE
	}
	if st.mode&unix.S_ISUID != 0 {
		mode |= ninep.DMSETUID
	}
	if st.mode&unix.S_ISGID != 0 {
		mode |= ninep.DMSETGID
	}
	return mode
}

// dir returns the 9P2000 stat, or with dotu the 9P2000.u stat, of the
// file at p whose attributes are st.
func (u *Ufs) dir(p string, st *stat, dotu bool, upool ninep.Users) *ninep.Dir {
	d := &ninep.Dir{
		Qid:    *st.qid(),
		Mode:   st.npMode(dotu),
		Atime:  uint32(st.atime.Sec),
		Mtime:  uint32(st.mtime.Sec),
		Length: st.size,
		Name:   p[strings.LastIndex(p, "/")+1:],
		Muid:   "none",
	}

	if !dotu {
		d.Uid = strconv.FormatUint(uint64(st.uid), 10)
		d.Gid = strconv.FormatUint(uint64(st.gid), 10)
		if usr, err := user.LookupId(d.Uid); err == nil {
			d.Uid = usr.Username
		}
		if grp, err := user.LookupGroupId(d.Gid); err == nil {
			d.Gid = grp.Name
		}
		return d
	}

	// An id the user pool does not know keeps its number, and its
	// name is "none".
	d.Uid, d.Gid = "none", "none"
	d.Uidnum, d.Gidnum, d.Muidnum = st.uid, st.gid, ninep.NOUID
	if usr := upool.Uid2User(int(st.uid)); usr != nil && usr.Name() != "" {
		d.Uid = usr.Name()
	}
	if grp := upool.Gid2Group(int(st.gid)); grp != nil && grp.Name() != "" {
		d.Gid = grp.Name()
	}

	switch st.typ() {
	case unix.S_IFLNK:
		d.Ext, _ = u.readlink(p, st)
	case unix.S_IFBLK:
		d.Ext = fmt.Sprintf("b %d %d", linuxMajor(st.rdev), linuxMinor(st.rdev))
	case unix.S_IFCHR:
		d.Ext = fmt.Sprintf("c %d %d", linuxMajor(st.rdev), linuxMinor(st.rdev))
	}
	return d
}

// dirent returns the readdir entry of a file whose host attributes are
// st, with the offset that resumes a listing after it. Under the mapped
// model a regular file may be one of the client's symlinks or special
// files, so its type is left to the client's Tgetattr, and its qid says
// it is a file; the host's other types are the client's.
func (u *Ufs) dirent(name string, st *stat, offset uint64) ninep.Dirent {
	typ := uint8(ninep.DTUNKNOWN)
	if u.Passthrough || st.hostTyp() != unix.S_IFREG {
		typ = dtype(st.hostTyp())
	}
	return ninep.Dirent{Qid: *st.qid(), Offset: offset, Type: typ, Name: name}
}

func dtype(typ uint32) uint8 {
	switch typ {
	case unix.S_IFIFO:
		return ninep.DTFIFO
	case unix.S_IFCHR:
		return ninep.DTCHR
	case unix.S_IFDIR:
		return ninep.DTDIR
	case unix.S_IFBLK:
		return ninep.DTBLK
	case unix.S_IFREG:
		return ninep.DTREG
	case unix.S_IFLNK:
		return ninep.DTLNK
	case unix.S_IFSOCK:
		return ninep.DTSOCK
	}
	return ninep.DTUNKNOWN
}
