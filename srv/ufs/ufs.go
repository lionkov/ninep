// Copyright 2012 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ufs

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lionkov/ninep"
	"github.com/lionkov/ninep/srv"
	"golang.org/x/sys/unix"
)

type Fid struct {
	// mu guards path, root and file. A rename of the file, or of a
	// directory above it, changes path and root while other requests
	// use the fid.
	mu        sync.Mutex
	path      string
	root      string   // the attached tree's root: ".." does not leave it
	file      *os.File // the open file, once the fid is opened
	appending bool     // file was opened O_APPEND: every write goes to its end

	// dirMu guards the listings of the open directory that a 9P2000
	// read and a 9P2000.L Treaddir take at offset 0 and go on reading.
	dirMu      sync.Mutex
	diroffset  uint64
	direntends []int
	dirents    []byte
	entries    []ninep.Dirent
}

// Ufs serves the host's files below Root. Every client acts as the
// server's own user (BUGS.md).
//
// A client's file owners, groups, modes and device numbers are kept by
// one of two models. Under the mapped model, the default, they are kept
// beside each file in extended attributes, as QEMU's
// security_model=mapped-xattr keeps them: user.virtfs.uid, .gid and
// .mode, of four bytes each, and .rdev, of eight, all little-endian. The
// files themselves are the server's, made 0600, or 0700 for a directory,
// whatever mode the client asks for. A file that has none of the
// attributes reads as owned by 0:0, with its own mode and device number,
// so that a tree the server's user owns reads as root's. A device node,
// fifo or socket a client makes is a regular file whose attributes give
// its type, and a symlink it makes is a regular file that holds its
// target; a symlink already in the tree stays one, reads as 0:0, and
// cannot be chowned, since Linux keeps user.* attributes off symlinks. A
// client can neither read, write nor list the user.virtfs.* attributes.
//
// The mapped model covers every dialect. A 9P2000 or 9P2000.u Tcreate
// records the attaching user's uid, the user's primary group and the
// mode asked for; a Twstat of the mode, owner or group changes the
// attributes; and a Tstat reports them. A client can make files only on
// a filesystem that supports user extended attributes.
type Ufs struct {
	srv.Srv
	Root string

	// Passthrough makes a file's owner, group, mode and device number
	// the host file's own, which a client changes only as far as the
	// server's privileges allow. Set it before the first connection.
	Passthrough bool

	// Every live Fid, so that a rename can move the paths of those it
	// affects. A Fid's own lock nests inside fidsMu.
	fidsMu sync.Mutex
	fids   map[*Fid]struct{}

	// The open file descriptions that hold the 9P2000.L locks of each
	// live connection, one for each owner and file it locks. ConnOpened
	// and ConnClosed add and remove a connection, so that a Tlock that a
	// closed connection left in progress keeps no lock.
	locksMu sync.Mutex
	locks   map[*srv.Conn]map[lockKey]*os.File
}

var root = flag.String("root", "/", "root filesystem")
var Enoent = &ninep.Error{"file not found", ninep.ENOENT}

// paths returns the fid's path and the root of its tree.
func (fid *Fid) paths() (p, root string) {
	fid.mu.Lock()
	defer fid.mu.Unlock()
	return fid.path, fid.root
}

func (fid *Fid) setPath(p string) {
	fid.mu.Lock()
	fid.path = p
	fid.mu.Unlock()
}

// node returns what names the fid's file to the host.
func (fid *Fid) node() node {
	fid.mu.Lock()
	defer fid.mu.Unlock()
	return node{path: fid.path, file: fid.file}
}

// handle returns the fid's open file, if it has one, and whether every
// write goes to the file's end.
func (fid *Fid) handle() (f *os.File, appending bool) {
	fid.mu.Lock()
	defer fid.mu.Unlock()
	return fid.file, fid.appending
}

// opened makes the fid stand for the file at p, open as f, which is nil
// for a file Tcreate made without opening it.
func (fid *Fid) opened(p string, f *os.File, appending bool) {
	fid.mu.Lock()
	fid.path, fid.file, fid.appending = p, f, appending
	fid.mu.Unlock()
}

func (u *Ufs) addFid(fid *Fid) {
	u.fidsMu.Lock()
	if u.fids == nil {
		u.fids = make(map[*Fid]struct{})
	}
	u.fids[fid] = struct{}{}
	u.fidsMu.Unlock()
}

// rename renames the file at from to to, and moves with it every fid that
// names it or a file below it: a fid stands for a file, not for a name.
func (u *Ufs) rename(from, to string) error {
	u.fidsMu.Lock()
	defer u.fidsMu.Unlock()
	if err := unix.Rename(from, to); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}

	for fid := range u.fids {
		fid.mu.Lock()
		fid.path = moved(fid.path, from, to)
		fid.root = moved(fid.root, from, to)
		fid.mu.Unlock()
	}
	return nil
}

// moved returns p as a rename of from to to leaves it.
func moved(p, from, to string) string {
	switch {
	case p == from:
		return to
	case len(p) > len(from) && p[len(from)] == '/' && strings.HasPrefix(p, from):
		return to + p[len(from):]
	default:
		return p
	}
}

// stat returns the attributes of n as the client sees them.
func (u *Ufs) stat(n node) (*stat, error) {
	st, err := n.hostStat()
	if err == nil && !u.Passthrough {
		err = mapStat(n, st)
	}
	return st, err
}

// qid returns the qid of n. Of the mapped model it needs only a regular
// file's mode, which says whether the file is a symlink.
func (u *Ufs) qid(n node) (*ninep.Qid, error) {
	st, err := n.hostStat()
	if err == nil && !u.Passthrough && st.hostTyp() == unix.S_IFREG {
		err = mapMode(n, st)
	}
	if err != nil {
		return nil, err
	}
	return st.qid(), nil
}

// chown gives n the owner uid and the group gid, either of which may be
// ninep.NOUID to leave it as it is.
func (u *Ufs) chown(n node, uid, gid uint32) error {
	if !u.Passthrough {
		if uid != ninep.NOUID {
			if err := setMapped(n, mappedUid, 4, uint64(uid)); err != nil {
				return err
			}
		}
		if gid != ninep.NOUID {
			return setMapped(n, mappedGid, 4, uint64(gid))
		}
		return nil
	}

	// NOUID is -1 to chown(2).
	var err error
	if n.file != nil {
		err = unix.Fchown(int(n.file.Fd()), int(int32(uid)), int(int32(gid)))
	} else {
		err = unix.Lchown(n.path, int(int32(uid)), int(int32(gid)))
	}
	if err != nil {
		return &os.PathError{Op: "chown", Path: n.path, Err: err}
	}
	return nil
}

// chmod sets the permissions of n, the 07777 bits of mode. Under the
// mapped model the file keeps its type. A host symlink's permissions
// cannot be set: chmod(2) would set its target's.
func (u *Ufs) chmod(n node, mode uint32) error {
	st, err := u.stat(n)
	if err != nil {
		return err
	}

	switch {
	case !u.Passthrough:
		return setMapped(n, mappedMode, 4, uint64(st.typ()|mode&07777))
	case st.hostTyp() == unix.S_IFLNK:
		return &os.PathError{Op: "chmod", Path: n.path, Err: unix.EOPNOTSUPP}
	default:
		return hostChmod(n, mode&07777)
	}
}

// utimes sets the access and modification times of n, either of which
// may be omitTime to leave it as it is or nowTime to make it the present.
// It sets them through n's open file, if it has one, which a remove or a
// rename cannot take away; of a symlink, through its path, it sets the
// symlink's own times, not its target's.
func utimes(n node, atime, mtime unix.Timespec) error {
	ts := [2]unix.Timespec{atime, mtime}
	var err error
	if n.file != nil {
		err = futimens(n.file, &ts)
	} else {
		err = unix.UtimesNanoAt(unix.AT_FDCWD, n.path, ts[:], unix.AT_SYMLINK_NOFOLLOW)
	}
	if err != nil {
		return &os.PathError{Op: "utimes", Path: n.path, Err: err}
	}
	return nil
}

// writable reports whether n has an open file, opened for writing as fid
// says.
func writable(n node, fid *srv.Fid) bool {
	m := fid.Omode & 3
	return n.file != nil && (m == ninep.OWRITE || m == ninep.ORDWR)
}

// truncate sets the size of n. It truncates n's open file, which a remove
// or a rename cannot take away, if ftruncate(2) can: if the file is open
// for writing.
func truncate(n node, writable bool, size uint64) error {
	var err error
	if writable {
		err = unix.Ftruncate(int(n.file.Fd()), int64(size))
	} else {
		err = unix.Truncate(n.path, int64(size))
	}
	if err != nil {
		return &os.PathError{Op: "truncate", Path: n.path, Err: err}
	}
	return nil
}

var (
	omitTime = unix.Timespec{Nsec: utimeOmit}
	nowTime  = unix.Timespec{Nsec: utimeNow}
)

// hostTime returns sec and nsec as the host's timespec, or ERANGE if it
// cannot hold them.
func hostTime(sec, nsec int64) (unix.Timespec, error) {
	return unix.TimeToTimespec(time.Unix(sec, nsec))
}

func omode2uflags(mode uint8) int {
	ret := int(0)
	switch mode & 3 {
	case ninep.OREAD:
		ret = os.O_RDONLY
		break

	case ninep.ORDWR:
		ret = os.O_RDWR
		break

	case ninep.OWRITE:
		ret = os.O_WRONLY
		break

	case ninep.OEXEC:
		ret = os.O_RDONLY
		break
	}

	if mode&ninep.OTRUNC != 0 {
		ret |= os.O_TRUNC
	}

	return ret
}

// Dir is an instantiation of the ninep.Dir structure
// that can act as a receiver for local methods.
type Dir struct {
	ninep.Dir
}

// ConnOpened readies conn to take locks. A type that embeds Ufs and has
// its own ConnOpened must call this one.
func (u *Ufs) ConnOpened(conn *srv.Conn) {
	if conn.Srv.Debuglevel > 0 {
		log.Println("connected")
	}

	u.locksMu.Lock()
	if u.locks == nil {
		u.locks = make(map[*srv.Conn]map[lockKey]*os.File)
	}
	u.locks[conn] = make(map[lockKey]*os.File)
	u.locksMu.Unlock()
}

// ConnClosed releases the locks of conn's clients. A type that embeds
// Ufs and has its own ConnClosed must call this one.
func (u *Ufs) ConnClosed(conn *srv.Conn) {
	if conn.Srv.Debuglevel > 0 {
		log.Println("disconnected")
	}

	u.locksMu.Lock()
	held := u.locks[conn]
	delete(u.locks, conn)
	u.locksMu.Unlock()
	for _, lf := range held {
		lf.Close()
	}
}

func (u *Ufs) FidDestroy(sfid *srv.Fid) {
	fid, ok := sfid.Aux.(*Fid)
	if !ok {
		return
	}

	u.fidsMu.Lock()
	delete(u.fids, fid)
	u.fidsMu.Unlock()
	if f, _ := fid.handle(); f != nil {
		f.Close()
	}
}

func (u *Ufs) Attach(req *srv.Req) {
	if req.Afid != nil {
		req.RespondError(srv.Enoauth)
		return
	}

	// You can think of the ufs.Root as a 'chroot' of a sort.
	// client attaches are not allowed to go outside the
	// directory represented by ufs.Root. Joining aname to "/" first
	// removes the ".." elements that would climb above it.
	p := path.Join(u.Root, path.Join("/", req.Tc.Aname))
	qid, err := u.qid(node{path: p})
	if err != nil {
		req.RespondError(err)
		return
	}

	fid := &Fid{path: p, root: p}
	u.addFid(fid)
	req.Fid.Aux = fid
	req.RespondRattach(qid)
}

func (*Ufs) Flush(req *srv.Req) {}

func (u *Ufs) Walk(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	tc := req.Tc

	cur, root := fid.paths()
	wqids := make([]ninep.Qid, 0, len(tc.Wname))
	for _, name := range tc.Wname {
		// srv has refused names with a slash in them. path.Join takes
		// ".." lexically, so that a symlink cannot turn it into a step
		// out of the tree; at the root, ".." stays at the root.
		p := path.Join(cur, name)
		if name == ".." && cur == root {
			p = cur
		}

		qid, err := u.qid(node{path: p})
		if err != nil {
			if len(wqids) == 0 {
				req.RespondError(err)
				return
			}

			break
		}

		wqids = append(wqids, *qid)
		cur = p
	}

	// A walk that stops short leaves fid as it was when newfid is fid,
	// and makes no new one.
	if len(wqids) == len(tc.Wname) {
		if req.Newfid.Aux == nil {
			nfid := &Fid{path: cur, root: root}
			u.addFid(nfid)
			req.Newfid.Aux = nfid
		} else {
			req.Newfid.Aux.(*Fid).setPath(cur)
		}
	}
	req.RespondRwalk(wqids)
}

func (u *Ufs) Open(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	p, _ := fid.paths()
	f, err := openFile(p, omode2uflags(req.Tc.Mode), 0)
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

	fid.opened(p, f, false)
	req.RespondRopen(qid, 0)
}

func (u *Ufs) Create(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	tc := req.Tc
	dir, _ := fid.paths()
	p := path.Join(dir, tc.Name)
	mode := tc.Perm & 0777
	if req.Conn.Dotu {
		if tc.Perm&ninep.DMSETUID != 0 {
			mode |= unix.S_ISUID
		}
		if tc.Perm&ninep.DMSETGID != 0 {
			mode |= unix.S_ISGID
		}
	}

	var uid, gid uint32
	if !u.Passthrough {
		var err error
		if uid, gid, err = u.owner(req.Fid.User, dir); err != nil {
			req.RespondError(err)
			return
		}
	}

	// A symlink or special file is made, not opened: opening a symlink
	// would open its target, and opening a pipe would wait for a writer.
	var f *os.File
	var err error
	switch perm := tc.Perm; {
	case perm&ninep.DMDIR != 0:
		if err = u.mkdir(p, mode, uid, gid); err == nil {
			f, err = openFile(p, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		}

	case perm&ninep.DMSYMLINK != 0:
		err = u.symlink(tc.Ext, p, uid, gid)

	case perm&ninep.DMLINK != 0:
		err = linkFid(req, tc.Ext, p)

	case perm&(ninep.DMDEVICE|ninep.DMNAMEDPIPE|ninep.DMSOCKET) != 0:
		var typ, major, minor uint32
		if typ, major, minor, err = special(perm, tc.Ext); err == nil {
			err = u.mknod(p, typ|mode, major, minor, uid, gid)
		}

	default:
		f, err = u.create(p, omode2uflags(tc.Mode), mode, uid, gid)
	}
	if err != nil {
		req.RespondError(err)
		return
	}

	qid, err := u.qid(node{path: p, file: f})
	if err != nil {
		if f != nil {
			f.Close()
		}
		req.RespondError(err)
		return
	}

	fid.opened(p, f, false)
	req.RespondRcreate(qid, 0)
}

// owner returns the uid and gid that a 9P2000 Tcreate by usr in the
// directory dir records under the mapped model: the user's id, and the
// user's primary group or, if the user pool names none, the directory's
// group, as 9P2000's create(5) has it.
func (u *Ufs) owner(usr ninep.User, dir string) (uid, gid uint32, err error) {
	if groups := usr.Groups(); len(groups) > 0 && groups[0] != nil {
		return uint32(usr.Id()), uint32(groups[0].Id()), nil
	}

	st, err := u.stat(node{path: dir})
	if err != nil {
		return 0, 0, err
	}
	return uint32(usr.Id()), st.gid, nil
}

// special returns the type and device number of the 9P2000.u special
// file that perm and ext describe: a device's ext is "c major minor" or
// "b major minor".
func special(perm uint32, ext string) (typ, major, minor uint32, err error) {
	switch {
	case perm&ninep.DMNAMEDPIPE != 0:
		return unix.S_IFIFO, 0, 0, nil
	case perm&ninep.DMSOCKET != 0:
		return unix.S_IFSOCK, 0, 0, nil
	}

	var c rune
	if n, _ := fmt.Sscanf(ext, "%c %d %d", &c, &major, &minor); n == 3 {
		switch c {
		case 'c':
			return unix.S_IFCHR, major, minor, nil
		case 'b':
			return unix.S_IFBLK, major, minor, nil
		}
	}
	return 0, 0, 0, &ninep.Error{Err: "invalid device " + strconv.Quote(ext), Errornum: ninep.EINVAL}
}

// linkFid makes p a hard link to the file of the fid whose number ext
// holds, as a 9P2000.u Tcreate with DMLINK asks.
func linkFid(req *srv.Req, ext, p string) error {
	n, err := strconv.ParseUint(ext, 10, 32)
	if err != nil {
		return &ninep.Error{Err: "invalid fid " + strconv.Quote(ext), Errornum: ninep.EINVAL}
	}

	ofid := req.Conn.FidGet(uint32(n))
	if ofid == nil {
		return srv.Eunknownfid
	}
	defer ofid.DecRef()

	old, ok := ofid.Aux.(*Fid)
	if !ok {
		return srv.Eunknownfid
	}
	from, _ := old.paths()
	return link(from, p)
}

func (u *Ufs) Read(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	tc := req.Tc
	rc := req.Rc
	if err := ninep.InitRread(rc, tc.Count); err != nil {
		req.RespondError(err)
		return
	}

	// The open file is read, not the path, which a remove or a rename
	// may have taken away. A symlink or special file Tcreate made has no
	// open file.
	f, _ := fid.handle()
	if f == nil {
		req.RespondError(srv.Ebaduse)
		return
	}

	var count int
	var err error
	if req.Fid.Type&ninep.QTDIR != 0 {
		count, err = u.readDir(req, fid, f)
	} else if count, err = f.ReadAt(rc.Data, int64(tc.Offset)); err == io.EOF {
		err = nil
	}
	if err != nil {
		req.RespondError(err)
		return
	}

	ninep.SetRreadCount(rc, uint32(count))
	req.Respond()
}

// readDir fills the Rread of a read of the open directory f with the
// stats of the entries from the read's offset on; at offset 0 it lists
// the directory afresh.
func (u *Ufs) readDir(req *srv.Req, fid *Fid, f *os.File) (int, error) {
	dbg := u.Debuglevel&srv.DbgLogFcalls != 0
	tc := req.Tc
	rc := req.Rc
	fid.dirMu.Lock()
	defer fid.dirMu.Unlock()

	var count int
	if tc.Offset == 0 {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return 0, err
		}
		names, err := f.Readdirnames(-1)
		if err != nil {
			return 0, err
		}

		if dbg {
			log.Printf("Read: read %d entries", len(names))
		}
		dir, _ := fid.paths()
		fid.dirents = nil
		fid.direntends = nil
		for _, name := range names {
			path := dir + "/" + name
			st, err := u.stat(node{path: path})
			if err != nil {
				if dbg {
					log.Printf("dbg: stat of %v: %v", path, err)
				}
				continue
			}
			d := u.dir(path, st, req.Conn.Dotu, req.Conn.Srv.Upool)
			if dbg {
				log.Printf("Stat: %v is %v", path, d)
			}
			b := ninep.PackDir(d, req.Conn.Dotu)
			fid.dirents = append(fid.dirents, b...)
			count += len(b)
			fid.direntends = append(fid.direntends, count)
			if dbg {
				log.Printf("fid.direntends is %v\n", fid.direntends)
			}
		}
	}

	switch {
	case tc.Offset > uint64(len(fid.dirents)):
		count = 0
	case len(fid.dirents[tc.Offset:]) > int(tc.Count):
		count = int(tc.Count)
	default:
		count = len(fid.dirents[tc.Offset:])
	}

	if dbg {
		log.Printf("readdir: count %v @ offset %v", count, tc.Offset)
	}
	nextend := sort.SearchInts(fid.direntends, int(tc.Offset)+count)
	if nextend < len(fid.direntends) {
		if fid.direntends[nextend] > int(tc.Offset)+count {
			if nextend > 0 {
				count = fid.direntends[nextend-1] - int(tc.Offset)
			} else {
				count = 0
			}
		}
	}
	if dbg {
		log.Printf("readdir: count adjusted %v @ offset %v", count, tc.Offset)
	}
	if count == 0 && int(tc.Offset) < len(fid.dirents) && len(fid.dirents) > 0 {
		return 0, &ninep.Error{Err: "too small read size for dir entry", Errornum: ninep.EINVAL}
	}
	copy(rc.Data, fid.dirents[tc.Offset:int(tc.Offset)+count])
	return count, nil
}

func (*Ufs) Write(req *srv.Req) {
	fid := req.Fid.Aux.(*Fid)
	tc := req.Tc
	f, appending := fid.handle()
	if f == nil {
		req.RespondError(srv.Ebaduse)
		return
	}

	// A file opened O_APPEND takes each write at its end, and os.File
	// refuses it a WriteAt.
	var n int
	var err error
	if appending {
		n, err = f.Write(tc.Data)
	} else {
		n, err = f.WriteAt(tc.Data, int64(tc.Offset))
	}
	if err != nil {
		req.RespondError(err)
		return
	}

	req.RespondRwrite(uint32(n))
}

func (*Ufs) Clunk(req *srv.Req) { req.RespondRclunk() }

func (*Ufs) Remove(req *srv.Req) {
	p, _ := req.Fid.Aux.(*Fid).paths()
	if err := os.Remove(p); err != nil {
		req.RespondError(err)
		return
	}

	req.RespondRremove()
}

func (u *Ufs) Stat(req *srv.Req) {
	n := req.Fid.Aux.(*Fid).node()
	st, err := u.stat(n)
	if err != nil {
		req.RespondError(err)
		return
	}

	req.RespondRstat(u.dir(n.path, st, req.Conn.Dotu, req.Conn.Srv.Upool))
}

// lookupUser returns the uid of the user called name, or ninep.NOUID if
// name is empty.
func lookupUser(name string) (uint32, error) {
	if name == "" {
		return ninep.NOUID, nil
	}
	usr, err := user.Lookup(name)
	if err != nil {
		return ninep.NOUID, err
	}
	id, err := strconv.ParseUint(usr.Uid, 10, 32)
	if err != nil {
		return ninep.NOUID, err
	}
	return uint32(id), nil
}

// lookupGroup returns the gid of the group called name, or ninep.NOUID if
// name is empty.
func lookupGroup(name string) (uint32, error) {
	if name == "" {
		return ninep.NOUID, nil
	}
	grp, err := user.LookupGroup(name)
	if err != nil {
		return ninep.NOUID, err
	}
	id, err := strconv.ParseUint(grp.Gid, 10, 32)
	if err != nil {
		return ninep.NOUID, err
	}
	return uint32(id), nil
}

func (u *Ufs) Wstat(req *srv.Req) {
	var changed bool
	fid := req.Fid.Aux.(*Fid)
	fpath, root := fid.paths()
	f, _ := fid.handle()
	n := node{path: fpath, file: f}
	dir := &req.Tc.Dir

	uid, gid := ninep.NOUID, ninep.NOUID
	if req.Conn.Dotu {
		uid = dir.Uidnum
		gid = dir.Gidnum
	}

	// Try to find local uid, gid by name.
	if (dir.Uid != "" || dir.Gid != "") && !req.Conn.Dotu {
		changed = true
		var err error
		if uid, err = lookupUser(dir.Uid); err != nil {
			req.RespondError(err)
			return
		}
		if gid, err = lookupGroup(dir.Gid); err != nil {
			req.RespondError(err)
			return
		}
	}

	// The owner changes before the mode, so that the mode is the one
	// asked for: a chown clears the setuid and setgid bits.
	if uid != ninep.NOUID || gid != ninep.NOUID {
		changed = true
		if err := u.chown(n, uid, gid); err != nil {
			req.RespondError(err)
			return
		}
	}

	if dir.Mode != 0xFFFFFFFF {
		changed = true
		mode := dir.Mode & 0777
		if req.Conn.Dotu {
			if dir.Mode&ninep.DMSETUID > 0 {
				mode |= unix.S_ISUID
			}
			if dir.Mode&ninep.DMSETGID > 0 {
				mode |= unix.S_ISGID
			}
		}
		if err := u.chmod(n, mode); err != nil {
			req.RespondError(err)
			return
		}
	}

	if dir.Name != "" {
		changed = true
		// If we path.Join dir.Name to / before adding it to
		// the fid path, that ensures nobody gets to walk out of the
		// root of this server.
		newname := path.Join(path.Dir(fpath), path.Join("/", dir.Name))

		// absolute renaming. Ufs can do this, so let's support it.
		// We'll allow an absolute path in the Name and, if it is,
		// we will make it relative to the attached tree's root. This
		// is a gigantic performance improvement in systems that allow it.
		if filepath.IsAbs(dir.Name) {
			newname = path.Join(root, path.Join("/", dir.Name))
		}

		if err := u.rename(fpath, newname); err != nil {
			req.RespondError(err)
			return
		}
		n.path = newname
	}

	if dir.Length != 0xFFFFFFFFFFFFFFFF {
		changed = true
		if err := truncate(n, writable(n, req.Fid), dir.Length); err != nil {
			req.RespondError(err)
			return
		}
	}

	if dir.Mtime != ^uint32(0) || dir.Atime != ^uint32(0) {
		changed = true
		at, mt := omitTime, omitTime
		if dir.Atime != ^uint32(0) {
			at = unix.NsecToTimespec(int64(dir.Atime) * 1e9)
		}
		if dir.Mtime != ^uint32(0) {
			mt = unix.NsecToTimespec(int64(dir.Mtime) * 1e9)
		}
		if err := utimes(n, at, mt); err != nil {
			req.RespondError(err)
			return
		}
	}

	if !changed && f != nil {
		f.Sync()
	}
	req.RespondRwstat()
}

func New() *Ufs {
	return &Ufs{Root: *root}
}
