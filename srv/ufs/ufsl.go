// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"io"
	"math"
	"os"
	"path"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/srv"
	"golang.org/x/sys/unix"
)

// The 9P2000.L operations. srv has checked the fids and names of each
// request before it reaches them.

// The largest attribute value, or list of names, a client is given:
// Linux's XATTR_SIZE_MAX and XATTR_LIST_MAX, past which no Linux client
// could take it.
const xattrMax = 64 * 1024

// newPath returns the path of name in the directory of fid.
func newPath(fid *srv.Fid, name string) string {
	dir, _ := fid.Aux.(*Fid).paths()
	return path.Join(dir, name)
}

// respondMade answers the request that made the file at p, with err if
// it failed and otherwise with respond and the file's qid.
func (u *Ufs) respondMade(req *srv.Req, p string, err error, respond func(*ninep.Qid)) {
	var qid *ninep.Qid
	if err == nil {
		qid, err = u.qid(node{path: p})
	}
	if err != nil {
		req.RespondError(err)
		return
	}
	respond(qid)
}

func (u *Ufs) Statfs(req *srv.Req) {
	n := req.Fid.Aux.(*Fid).node()
	var s unix.Statfs_t
	var err error
	if n.file != nil {
		err = unix.Fstatfs(int(n.file.Fd()), &s)
	} else {
		err = unix.Statfs(n.path, &s)
	}
	if err != nil {
		req.RespondError(&os.PathError{Op: "statfs", Path: n.path, Err: err})
		return
	}

	st := statfsOf(&s)
	req.RespondRstatfs(&st)
}

func (u *Ufs) Lopen(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	p, _ := fid.paths()
	flags := hostFlags(req.Tc.Flags)
	f, err := openFile(p, flags, 0)
	if err != nil {
		req.RespondError(err)
		return
	}

	qid, err := u.qid(node{path: p, file: f})
	if err != nil {
		f.Close()
		req.RespondError(err)
		return
	}

	fid.opened(p, f, flags&unix.O_APPEND != 0)
	req.RespondRlopen(qid, 0)
}

func (u *Ufs) Lcreate(req *srv.Req) {
	tc := req.Tc
	p := newPath(req.Fid, tc.Name)
	flags := hostFlags(tc.Flags)
	f, err := u.create(p, flags, tc.Perm, uint32(req.Fid.User.Id()), tc.Ngid)
	if err != nil {
		req.RespondError(err)
		return
	}

	qid, err := u.qid(node{path: p, file: f})
	if err != nil {
		f.Close()
		req.RespondError(err)
		return
	}

	req.Fid.Aux.(*Fid).opened(p, f, flags&unix.O_APPEND != 0)
	req.RespondRlcreate(qid, 0)
}

func (u *Ufs) Symlink(req *srv.Req) {
	tc := req.Tc
	p := newPath(req.Fid, tc.Name)
	err := u.symlink(tc.Target, p, uint32(req.Fid.User.Id()), tc.Ngid)
	u.respondMade(req, p, err, req.RespondRsymlink)
}

func (u *Ufs) Mknod(req *srv.Req) {
	tc := req.Tc
	p := newPath(req.Fid, tc.Name)
	err := u.mknod(p, tc.Perm, tc.Major, tc.Minor, uint32(req.Fid.User.Id()), tc.Ngid)
	u.respondMade(req, p, err, req.RespondRmknod)
}

func (u *Ufs) Mkdir(req *srv.Req) {
	tc := req.Tc
	p := newPath(req.Fid, tc.Name)
	err := u.mkdir(p, tc.Perm, uint32(req.Fid.User.Id()), tc.Ngid)
	u.respondMade(req, p, err, req.RespondRmkdir)
}

func (u *Ufs) Rename(req *srv.Req) {
	from, _ := req.Fid.Aux.(*Fid).paths()
	if err := u.rename(from, newPath(req.Dfid, req.Tc.Name)); err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRrename()
}

func (u *Ufs) Renameat(req *srv.Req) {
	tc := req.Tc
	if err := u.rename(newPath(req.Fid, tc.Oldname), newPath(req.Dfid, tc.Name)); err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRrenameat()
}

func (u *Ufs) Link(req *srv.Req) {
	from, _ := req.Fid.Aux.(*Fid).paths()
	if err := link(from, newPath(req.Dfid, req.Tc.Name)); err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRlink()
}

func (u *Ufs) Unlinkat(req *srv.Req) {
	p := newPath(req.Fid, req.Tc.Name)
	op, rm := "unlink", unix.Unlink
	if req.Tc.Flags&ninep.ATREMOVEDIR != 0 {
		op, rm = "rmdir", unix.Rmdir
	}
	if err := rm(p); err != nil {
		req.RespondError(&os.PathError{Op: op, Path: p, Err: err})
		return
	}
	req.RespondRunlinkat()
}

func (u *Ufs) Readlink(req *srv.Req) {
	n := req.Fid.Aux.(*Fid).node()
	st, err := u.stat(n)
	if err != nil {
		req.RespondError(err)
		return
	}

	target, err := u.readlink(n.path, st)
	if err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRreadlink(target)
}

// Getattr gives the basic attributes, whichever the request asks for.
func (u *Ufs) Getattr(req *srv.Req) {
	st, err := u.stat(req.Fid.Aux.(*Fid).node())
	if err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRgetattr(st.attr())
}

func (u *Ufs) Setattr(req *srv.Req) {
	n := req.Fid.Aux.(*Fid).node()
	if err := u.setattr(n, &req.Tc.SetAttr, writable(n, req.Fid)); err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRsetattr()
}

// setattr changes what sa asks of n, whose open file, if it has one, is
// writable or not. The owner changes before the mode, so that the mode
// is the one asked for: a chown clears the setuid and setgid bits.
func (u *Ufs) setattr(n node, sa *ninep.SetAttr, writable bool) error {
	if sa.Valid&(ninep.SAUID|ninep.SAGID) != 0 {
		uid, gid := ninep.NOUID, ninep.NOUID
		if sa.Valid&ninep.SAUID != 0 {
			uid = sa.Uid
		}
		if sa.Valid&ninep.SAGID != 0 {
			gid = sa.Gid
		}
		if err := u.chown(n, uid, gid); err != nil {
			return err
		}
	}

	if sa.Valid&ninep.SAMODE != 0 {
		if err := u.chmod(n, sa.Mode); err != nil {
			return err
		}
	}

	if sa.Valid&ninep.SASIZE != 0 {
		if err := truncate(n, writable, sa.Size); err != nil {
			return err
		}
	}

	if sa.Valid&(ninep.SAATIME|ninep.SAMTIME) != 0 {
		at, err := setTime(sa.Valid, ninep.SAATIME, ninep.SAATIMESET, sa.Atime)
		if err != nil {
			return err
		}
		mt, err := setTime(sa.Valid, ninep.SAMTIME, ninep.SAMTIMESET, sa.Mtime)
		if err != nil {
			return err
		}
		if err := utimes(n, at, mt); err != nil {
			return err
		}
	}

	// A change of ctime alone touches the file, as a chown that changes
	// nothing does; any other change has touched it already.
	const changes = ninep.SAMODE | ninep.SAUID | ninep.SAGID | ninep.SASIZE | ninep.SAATIME | ninep.SAMTIME
	if sa.Valid&ninep.SACTIME != 0 && sa.Valid&changes == 0 {
		var err error
		if n.file != nil {
			err = unix.Fchown(int(n.file.Fd()), -1, -1)
		} else {
			err = unix.Lchown(n.path, -1, -1)
		}
		if err != nil {
			return &os.PathError{Op: "chown", Path: n.path, Err: err}
		}
	}
	return nil
}

// setTime returns the timestamp a Tsetattr whose valid bits are valid
// gives a time: ts if the bits hold set as well as change, the present
// if they hold only change, and otherwise none.
func setTime(valid, change, set uint32, ts ninep.Timespec) (unix.Timespec, error) {
	switch {
	case valid&change == 0:
		return omitTime, nil
	case valid&set == 0:
		return nowTime, nil
	}

	t, err := hostTime(int64(ts.Sec), int64(ts.Nsec))
	if err != nil {
		return t, &os.PathError{Op: "utimes", Err: err}
	}
	return t, nil
}

func (u *Ufs) Fsync(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	f, _ := fid.handle()
	if f == nil {
		p, _ := fid.paths()
		req.RespondError(&os.PathError{Op: "fsync", Path: p, Err: unix.EBADF})
		return
	}

	var err error
	if req.Tc.Datasync != 0 {
		err = fdatasync(f)
	} else {
		err = f.Sync()
	}
	if err != nil {
		req.RespondError(err)
		return
	}
	req.RespondRfsync()
}

func (u *Ufs) Readdir(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	tc := req.Tc
	f, _ := fid.handle()
	if f == nil {
		req.RespondError(srv.Ebaduse)
		return
	}

	fid.dirMu.Lock()
	var err error
	if tc.Offset == 0 || fid.entries == nil {
		fid.entries, err = u.entries(fid, f)
	}
	var n int
	if err == nil {
		if err = ninep.InitRreaddir(req.Rc, tc.Count); err == nil {
			n, err = packDirents(req.Rc.Data, fid.entries, tc.Offset)
		}
	}
	fid.dirMu.Unlock()
	if err != nil {
		req.RespondError(err)
		return
	}

	ninep.SetRreaddirCount(req.Rc, uint32(n))
	req.Respond()
}

// entries lists the open directory f of fid for Treaddir: ".", "..", and
// what the directory holds, each with its index plus one as the offset
// at which a listing resumes after it.
func (u *Ufs) entries(fid *Fid, f *os.File) ([]ninep.Dirent, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, err
	}

	// As in a walk, ".." at the root of the tree is the root.
	p, root := fid.paths()
	up := path.Dir(p)
	if p == root {
		up = p
	}
	dot, err := node{path: p, file: f}.hostStat()
	if err != nil {
		return nil, err
	}
	dotdot, err := node{path: up}.hostStat()
	if err != nil {
		return nil, err
	}

	ents := make([]ninep.Dirent, 0, len(names)+2)
	ents = append(ents, u.dirent(".", dot, 1), u.dirent("..", dotdot, 2))
	fd := int(f.Fd())
	for _, name := range names {
		var st unix.Stat_t
		switch err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err {
		case nil:
			ents = append(ents, u.dirent(name, statOf(&st), uint64(len(ents)+1)))
		case unix.ENOENT:
			// removed since the directory was read
		default:
			return nil, &os.PathError{Op: "lstat", Path: path.Join(p, name), Err: err}
		}
	}
	return ents, nil
}

// packDirents packs into buf as many of ents as fit, from the index
// offset on, and returns the bytes they take. An entry too large for an
// empty buf is an error, not the end of the listing.
func packDirents(buf []byte, ents []ninep.Dirent, offset uint64) (int, error) {
	n := 0
	for i := offset; i < uint64(len(ents)); i++ {
		m, err := ninep.PackDirent(buf[n:], &ents[i])
		if err != nil {
			continue // a name no message can carry
		}
		if m == 0 {
			if n == 0 {
				return 0, &ninep.Error{Err: "too small read size for dir entry", Errornum: ninep.EINVAL}
			}
			break
		}
		n += m
	}
	return n, nil
}

// getXattr returns what get, a getxattr or a listxattr, gives, asking it
// first for the size.
func getXattr(get func([]byte) (int, error)) ([]byte, error) {
	for tries := 0; ; tries++ {
		size, err := get(nil)
		if err != nil {
			return nil, err
		}
		if size > xattrMax {
			return nil, unix.E2BIG
		}

		buf := make([]byte, size)
		n, err := get(buf)
		if err == unix.ERANGE && tries < 3 {
			continue // the value grew after its size was asked for
		}
		if err != nil {
			return nil, err
		}
		return buf[:n], nil
	}
}

func (u *Ufs) Xattrwalk(req *srv.Req) {
	n := req.Fid.Aux.(*Fid).node()
	name := req.Tc.Name
	var value []byte
	var err error
	switch {
	case name == "":
		value, err = getXattr(n.listxattr)
		if err == nil && !u.Passthrough {
			value = unlistMapped(value)
		}
	case !u.Passthrough && isMapped(name):
		err = errNoAttr
	default:
		value, err = getXattr(func(b []byte) (int, error) { return n.getxattr(name, b) })
	}
	if err != nil {
		req.RespondError(&os.PathError{Op: "getxattr " + name, Path: n.path, Err: err})
		return
	}

	req.RespondRxattrwalk(value)
}

func (u *Ufs) Xattrcreate(req *srv.Req) {
	if name := req.Tc.Name; !u.Passthrough && isMapped(name) {
		p, _ := req.Fid.Aux.(*Fid).paths()
		req.RespondError(&os.PathError{Op: "setxattr " + name, Path: p, Err: unix.EACCES})
		return
	}
	req.RespondRxattrcreate()
}

func (u *Ufs) Xattrcommit(req *srv.Req) {
	p, _ := req.Fid.Aux.(*Fid).paths()
	name, flags, value, _ := req.Fid.Xattr()

	// An empty value asks for the attribute's removal: that is how
	// 9P2000.L carries removexattr.
	var err error
	if len(value) == 0 {
		err = unix.Lremovexattr(p, name)
	} else {
		var hflags int
		if flags&ninep.XATTRCREATE != 0 {
			hflags |= unix.XATTR_CREATE
		}
		if flags&ninep.XATTRREPLACE != 0 {
			hflags |= unix.XATTR_REPLACE
		}
		err = unix.Lsetxattr(p, name, value, hflags)
	}
	if err != nil {
		req.RespondError(&os.PathError{Op: "setxattr " + name, Path: p, Err: err})
		return
	}

	req.RespondRclunk()
}

// flock returns the host's lock of the 9P2000.L lock type typ over length
// bytes from start; a length of 0 runs to the end of the file.
func flock(typ uint8, start, length uint64) (*unix.Flock_t, error) {
	if start > math.MaxInt64 || length > math.MaxInt64 {
		return nil, unix.EINVAL
	}

	lk := &unix.Flock_t{Whence: io.SeekStart, Start: int64(start), Len: int64(length)}
	switch typ {
	case ninep.LTRDLCK:
		lk.Type = unix.F_RDLCK
	case ninep.LTWRLCK:
		lk.Type = unix.F_WRLCK
	default:
		lk.Type = unix.F_UNLCK
	}
	return lk, nil
}

// A lockKey names the locks that one owner holds on one host file. The
// owner is what fcntl(2) makes it on the client, a process, which a
// Tlock names by its id and the client's name; the connection, which
// keys the table of lockKeys, tells clients apart whatever their names.
type lockKey struct {
	client   string
	proc     uint32
	dev, ino uint64
}

// lockOwner returns the key of the locks that the owner a Tlock or a
// Tgetlock names holds on the fid's open file, and the open file.
func lockOwner(req *srv.Req) (lockKey, *os.File, error) {
	f, _ := req.Fid.Aux.(*Fid).handle()
	if f == nil {
		return lockKey{}, nil, unix.EBADF
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return lockKey{}, nil, err
	}
	l := &req.Tc.Lock
	return lockKey{l.ClientID, l.ProcID, uint64(st.Dev), uint64(st.Ino)}, f, nil
}

// Lock takes or releases a lock of the fid's open file for its owner, as
// fcntl(2) does for a process: an owner's locks conflict with those of
// every other owner, on any connection, but not with its own, through
// whichever fid; and its unlock releases its locks through whichever fid,
// but no other owner's. Linux sends an unlock of the whole file for each
// process that closes the file, including each one that has shared the
// open file and never locked it.
//
// The server never waits for a lock, whatever LFBLOCK says: it answers
// LSBLOCKED, and a client that would wait asks again.
func (u *Ufs) Lock(req *srv.Req) {
	l := &req.Tc.Lock
	lk, err := flock(l.Type, l.Start, l.Length)
	if err == nil {
		err = u.lock(req, lk)
	}

	switch err {
	case nil:
		req.RespondRlock(ninep.LSSUCCESS)
	case unix.EAGAIN, unix.EACCES:
		req.RespondRlock(ninep.LSBLOCKED)
	default:
		req.RespondError(err)
	}
}

// lock takes or releases lk for the owner that the Tlock names, through
// the open file description that holds the owner's locks on the file:
// the first lock opens it, and an unlock of the whole file, which leaves
// the owner none, closes it.
func (u *Ufs) lock(req *srv.Req, lk *unix.Flock_t) error {
	key, f, err := lockOwner(req)
	if err != nil {
		return err
	}

	u.locksMu.Lock()
	defer u.locksMu.Unlock()
	held, live := u.locks[req.Conn]
	if !live {
		return unix.ENOTCONN
	}
	lf := held[key]
	switch {
	case lk.Type == unix.F_UNLCK && lf == nil:
		return nil
	case lk.Type == unix.F_UNLCK && lk.Start == 0 && lk.Len == 0:
		delete(held, key)
		lf.Close()
		return nil
	case lf != nil:
		return setlk(lf, lk)
	}

	if lf, err = lockFile(f); err != nil {
		return err
	}
	if err := setlk(lf, lk); err != nil {
		lf.Close()
		return err
	}
	held[key] = lf
	return nil
}

// Getlock answers with a lock that would keep the owner from taking the
// one asked for, or with the request and the type LTUNLCK if none would.
// A conflicting lock's process and client are not known.
func (u *Ufs) Getlock(req *srv.Req) {
	l := req.Tc.Lock
	lk, err := flock(l.Type, l.Start, l.Length)
	if err == nil {
		err = u.getlock(req, lk)
	}
	if err != nil {
		req.RespondError(err)
		return
	}

	switch lk.Type {
	case unix.F_UNLCK:
		l.Type = ninep.LTUNLCK
	case unix.F_RDLCK:
		l = ninep.Lock{Type: ninep.LTRDLCK, Start: uint64(lk.Start), Length: uint64(lk.Len)}
	default:
		l = ninep.Lock{Type: ninep.LTWRLCK, Start: uint64(lk.Start), Length: uint64(lk.Len)}
	}
	req.RespondRgetlock(&l)
}

// getlock tests lk for the owner that the Tgetlock names, through the
// open file description that holds the owner's locks, which does not see
// them, or, if the owner has none, through the fid's own, which holds no
// lock.
func (u *Ufs) getlock(req *srv.Req, lk *unix.Flock_t) error {
	key, f, err := lockOwner(req)
	if err != nil {
		return err
	}

	u.locksMu.Lock()
	defer u.locksMu.Unlock()
	if lf := u.locks[req.Conn][key]; lf != nil {
		f = lf
	}
	return getlk(f, lk)
}
