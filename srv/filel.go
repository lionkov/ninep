// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package srv

import (
	"fmt"
	"time"

	"github.com/lionkov/ninep"
)

// Fsrv's 9P2000.L operations. Each goes through the same permission
// checks and file operations as its 9P2000 counterpart: Tlopen through
// FOpenOp, Tlcreate and Tmkdir through FCreateOp, Tsetattr, Trename and
// Trenameat through FWstatOp, and Tunlinkat through FRemoveOp. A file
// tree has no symlinks, devices or hard links a client can make, holds
// no locks and keeps no extended attributes, and a rename stays within
// its directory.

var errXdev error = &ninep.Error{Err: "cannot rename to another directory", Errornum: ninep.EXDEV}
var errNoLocks error = &ninep.Error{Err: "no locks available", Errornum: ninep.ENOLCK}
var errNoXattrs error = &ninep.Error{Err: "extended attributes not supported", Errornum: ninep.EOPNOTSUPP}
var errNotSymlink error = &ninep.Error{Err: "not a symbolic link", Errornum: ninep.EINVAL}

// The type Linux gives a 9P filesystem, which Tstatfs answers with, and
// the block size a file tree's files and filesystem report: nominal, as
// neither occupies blocks.
const (
	v9fsMagic = 0x01021997
	blockSize = 4096
)

func (*Fsrv) Statfs(req *Req) {
	req.RespondRstatfs(&ninep.Statfs{Type: v9fsMagic, Bsize: blockSize, Namelen: 255})
}

func (*Fsrv) Lopen(req *Req) {
	fid := req.Fid.Aux.(*FFid)
	if open(req, req.Fid.Omode) {
		req.RespondRlopen(&fid.F.Qid, 0)
	}
}

// Lcreate gives the new file the permissions of Tc.Perm; its group is
// the one FCreateOp gives it, not Tc.Ngid.
func (*Fsrv) Lcreate(req *Req) {
	fid := req.Fid.Aux.(*FFid)
	tc := req.Tc
	if f := create(req, tc.Name, ninep.DirMode(tc.Perm&07777)); f != nil {
		fid.F = f
		req.RespondRlcreate(&f.Qid, 0)
	}
}

func (*Fsrv) Mkdir(req *Req) {
	tc := req.Tc
	if f := create(req, tc.Name, ninep.DMDIR|ninep.DirMode(tc.Perm&07777)); f != nil {
		req.RespondRmkdir(&f.Qid)
	}
}

func (*Fsrv) Symlink(req *Req) { req.RespondError(Eperm) }
func (*Fsrv) Mknod(req *Req)   { req.RespondError(Eperm) }
func (*Fsrv) Link(req *Req)    { req.RespondError(Eperm) }

// rename renames the file of fid, which is in the directory dir, to name,
// as the Twstat of the name 9P2000 would send. Like that Twstat, it
// fails on a name the directory has.
func rename(req *Req, fid *FFid, dir *File, name string) bool {
	if fid.F.Parent != dir {
		req.RespondError(errXdev)
		return false
	}

	d := ninep.NewWstatDir()
	d.Name = name
	return wstat(req, fid, d)
}

func (*Fsrv) Rename(req *Req) {
	if rename(req, req.Fid.Aux.(*FFid), req.Dfid.Aux.(*FFid).F, req.Tc.Name) {
		req.RespondRrename()
	}
}

// child returns an FFid for the file name in the directory of the
// request's fid, which FWstatOp and FRemoveOp take for a Trenameat or a
// Tunlinkat as for the Twstat or Tremove of a fid. Its Fid is the
// directory's. If there is no such file, child responds with Enoent and
// returns nil.
func child(req *Req, name string) *FFid {
	f := req.Fid.Aux.(*FFid).F.Find(name)
	if f == nil {
		req.RespondError(Enoent)
		return nil
	}
	return &FFid{F: f, Fid: req.Fid}
}

func (*Fsrv) Renameat(req *Req) {
	tc := req.Tc
	dir := req.Dfid.Aux.(*FFid).F
	if fid := child(req, tc.Oldname); fid != nil && rename(req, fid, dir, tc.Name) {
		req.RespondRrenameat()
	}
}

func (*Fsrv) Unlinkat(req *Req) {
	fid := child(req, req.Tc.Name)
	if fid == nil {
		return
	}

	fid.F.Lock()
	isDir := fid.F.Mode&ninep.DMDIR != 0
	fid.F.Unlock()
	switch rmdir := req.Tc.Flags&ninep.ATREMOVEDIR != 0; {
	case rmdir && !isDir:
		req.RespondError(Enotdir)
	case !rmdir && isDir:
		req.RespondError(Eisdir)
	default:
		if remove(req, fid) {
			req.RespondRunlinkat()
		}
	}
}

func (*Fsrv) Readlink(req *Req) {
	f := req.Fid.Aux.(*FFid).F
	f.Lock()
	mode, target := f.Mode, f.Ext
	f.Unlock()

	if mode&ninep.DMSYMLINK == 0 {
		req.RespondError(errNotSymlink)
		return
	}
	req.RespondRreadlink(target)
}

// Getattr gives the basic attributes of the file, after its FStatOp, if
// it has one, has brought them up to date.
func (*Fsrv) Getattr(req *Req) {
	fid := req.Fid.Aux.(*FFid)
	f := fid.F
	if sop, ok := (f.Ops).(FStatOp); ok {
		if err := sop.Stat(fid); err != nil {
			req.RespondError(err)
			return
		}
	}

	f.Lock()
	a := attr(&f.Dir, req.Conn.Srv.Upool)
	f.Unlock()
	req.RespondRgetattr(a)
}

// unknownID is the owner or group that a 9P2000.L client is told of a
// file whose own is not known. NOUID, 9P2000.u's "none", would be an
// invalid id to Linux, which refuses every change to a file that has
// one; 65534 is the id Linux itself shows for one it cannot map, its
// overflowuid and overflowgid.
const unknownID = 65534

// attr returns the attributes of a file whose stat is d as Rgetattr
// carries them. An owner or group that d names but does not number is
// looked up in upool, and one still not known is unknownID; ctime is
// mtime, which is all d keeps.
func attr(d *ninep.Dir, upool ninep.Users) *ninep.Attr {
	a := &ninep.Attr{
		Valid:   ninep.GABASIC,
		Qid:     d.Qid,
		Mode:    ninep.LinuxMode(d.Mode, d.Ext),
		Uid:     d.Uidnum,
		Gid:     d.Gidnum,
		Nlink:   1,
		Size:    d.Length,
		Blksize: blockSize,
		Blocks:  (d.Length + 511) / 512,
		Atime:   ninep.Timespec{Sec: uint64(d.Atime)},
		Mtime:   ninep.Timespec{Sec: uint64(d.Mtime)},
		Ctime:   ninep.Timespec{Sec: uint64(d.Mtime)},
	}

	if a.Uid == ninep.NOUID {
		a.Uid = unknownID
		if u := upool.Uname2User(d.Uid); u != nil {
			a.Uid = uint32(u.Id())
		}
	}
	if a.Gid == ninep.NOUID {
		a.Gid = unknownID
		if g := upool.Gname2Group(d.Gid); g != nil {
			a.Gid = uint32(g.Id())
		}
	}

	if d.Mode&ninep.DMDEVICE != 0 {
		var c rune
		var major, minor uint32
		if n, _ := fmt.Sscanf(d.Ext, "%c %d %d", &c, &major, &minor); n == 3 {
			a.Rdev = ninep.LinuxDev(major, minor)
		}
	}
	return a
}

// Setattr asks the file's FWstatOp for the Twstat that 9P2000 would send
// to make the changes; a request that changes nothing but ctime, which a
// file tree does not keep, succeeds without it.
func (*Fsrv) Setattr(req *Req) {
	fid := req.Fid.Aux.(*FFid)
	sa := &req.Tc.SetAttr
	upool := req.Conn.Srv.Upool
	d := ninep.NewWstatDir()

	// A Twstat's mode keeps the file's type.
	if sa.Valid&ninep.SAMODE != 0 {
		fid.F.Lock()
		typ := fid.F.Mode &^ (0777 | ninep.DMSETUID | ninep.DMSETGID)
		fid.F.Unlock()
		d.Mode = typ | ninep.DirMode(sa.Mode&07777)
	}

	// The owner and group go by number and, if the pool knows them, by
	// name.
	if sa.Valid&ninep.SAUID != 0 {
		d.Uidnum = sa.Uid
		if u := upool.Uid2User(int(sa.Uid)); u != nil {
			d.Uid = u.Name()
		}
	}
	if sa.Valid&ninep.SAGID != 0 {
		d.Gidnum = sa.Gid
		if g := upool.Gid2Group(int(sa.Gid)); g != nil {
			d.Gid = g.Name()
		}
	}

	if sa.Valid&ninep.SASIZE != 0 {
		d.Length = sa.Size
	}
	if sa.Valid&ninep.SAATIME != 0 {
		d.Atime = setTime(sa.Valid&ninep.SAATIMESET != 0, sa.Atime)
	}
	if sa.Valid&ninep.SAMTIME != 0 {
		d.Mtime = setTime(sa.Valid&ninep.SAMTIMESET != 0, sa.Mtime)
	}

	const changes = ninep.SAMODE | ninep.SAUID | ninep.SAGID | ninep.SASIZE | ninep.SAATIME | ninep.SAMTIME
	if sa.Valid&changes == 0 || wstat(req, fid, d) {
		req.RespondRsetattr()
	}
}

// setTime returns the seconds a Twstat sets a time to: those of ts if
// set, or else the present's.
func setTime(set bool, ts ninep.Timespec) uint32 {
	if set {
		return uint32(ts.Sec)
	}
	return uint32(time.Now().Unix())
}

func (*Fsrv) Fsync(req *Req) { req.RespondRfsync() }

// Readdir lists the directory at offset 0, or at the first Treaddir of
// the fid, and serves the entries from that listing: ".", "..", and its
// files, each with its index plus one as the offset at which the listing
// resumes after it.
func (*Fsrv) Readdir(req *Req) {
	fid := req.Fid.Aux.(*FFid)
	tc := req.Tc

	fid.mu.Lock()
	if tc.Offset == 0 || fid.dirents == nil {
		fid.dirents = fid.F.dirents()
	}
	err := ninep.InitRreaddir(req.Rc, tc.Count)
	n := 0
	for i := tc.Offset; err == nil && i < uint64(len(fid.dirents)); i++ {
		m, perr := ninep.PackDirent(req.Rc.Data[n:], &fid.dirents[i])
		if perr != nil {
			continue // a name no message can carry
		}
		if m == 0 {
			if n == 0 {
				err = &ninep.Error{Err: "too small read size for dir entry", Errornum: ninep.EINVAL}
			}
			break
		}
		n += m
	}
	fid.mu.Unlock()

	if err != nil {
		req.RespondError(err)
		return
	}
	ninep.SetRreaddirCount(req.Rc, uint32(n))
	req.Respond()
}

// dirents lists the directory dir for Treaddir. It holds no two files'
// locks at once: Read holds a directory's while it takes its files'.
func (dir *File) dirents() []ninep.Dirent {
	dir.Lock()
	ents := []ninep.Dirent{dirent(".", &dir.Dir, 1)}
	parent := dir.Parent
	if parent == dir {
		ents = append(ents, dirent("..", &dir.Dir, 2))
	}
	var files []*File
	for f := dir.cfirst; f != nil; f = f.next {
		files = append(files, f)
	}
	dir.Unlock()

	if parent != dir {
		parent.Lock()
		ents = append(ents, dirent("..", &parent.Dir, 2))
		parent.Unlock()
	}

	for _, f := range files {
		f.Lock()
		if f.flags&Fremoved == 0 {
			ents = append(ents, dirent(f.Name, &f.Dir, uint64(len(ents)+1)))
		}
		f.Unlock()
	}
	return ents
}

func dirent(name string, d *ninep.Dir, offset uint64) ninep.Dirent {
	return ninep.Dirent{
		Qid:    d.Qid,
		Offset: offset,
		Type:   ninep.DirentType(ninep.LinuxMode(d.Mode, d.Ext)),
		Name:   name,
	}
}

func (*Fsrv) Lock(req *Req)        { req.RespondError(errNoLocks) }
func (*Fsrv) Getlock(req *Req)     { req.RespondError(errNoLocks) }
func (*Fsrv) Xattrwalk(req *Req)   { req.RespondError(errNoXattrs) }
func (*Fsrv) Xattrcreate(req *Req) { req.RespondError(errNoXattrs) }

// Xattrcommit is never called: Xattrcreate refuses every attribute.
func (*Fsrv) Xattrcommit(req *Req) { req.RespondError(errNoXattrs) }
