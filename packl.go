// Copyright 2026 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "fmt"

// The 9P2000.L messages. The functions follow the order of the fields on
// the wire; the comment of each says what lands where in the Fcall.

// Create a Rlerror message in the specified Fcall. The errno is Linux's.
func PackRlerror(fc *Fcall, errornum uint32) error {
	p, err := packCommon(fc, 4, Rlerror) /* ecode[4] */
	if err != nil {
		return err
	}

	fc.Errornum = errornum
	pint32(errornum, p)
	return nil
}

// Create a Tstatfs message in the specified Fcall.
func PackTstatfs(fc *Fcall, fid uint32) error {
	p, err := packCommon(fc, 4, Tstatfs) /* fid[4] */
	if err != nil {
		return err
	}

	fc.Fid = fid
	pint32(fid, p)
	return nil
}

// Create a Rstatfs message in the specified Fcall.
func PackRstatfs(fc *Fcall, st *Statfs) error {
	size := 4 + 4 + 8 + 8 + 8 + 8 + 8 + 8 + 4 /* type[4] bsize[4] blocks[8] bfree[8] bavail[8] files[8] ffree[8] fsid[8] namelen[4] */
	p, err := packCommon(fc, size, Rstatfs)
	if err != nil {
		return err
	}

	fc.Statfs = *st
	p = pint32(st.Type, p)
	p = pint32(st.Bsize, p)
	p = pint64(st.Blocks, p)
	p = pint64(st.Bfree, p)
	p = pint64(st.Bavail, p)
	p = pint64(st.Files, p)
	p = pint64(st.Ffree, p)
	p = pint64(st.Fsid, p)
	pint32(st.Namelen, p)
	return nil
}

// Create a Tlopen message in the specified Fcall. Flags are LO* values.
func PackTlopen(fc *Fcall, fid uint32, flags uint32) error {
	p, err := packCommon(fc, 4+4, Tlopen) /* fid[4] flags[4] */
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Flags = flags
	p = pint32(fid, p)
	pint32(flags, p)
	return nil
}

// Create a Rlopen message in the specified Fcall.
func PackRlopen(fc *Fcall, qid *Qid, iounit uint32) error {
	return packQidIounit(fc, Rlopen, qid, iounit)
}

// Create a Tlcreate message in the specified Fcall: create name in the
// directory fid, with the LO* flags, the Linux mode (in fc.Perm) and the
// group gid (in fc.Ngid), and open it.
func PackTlcreate(fc *Fcall, fid uint32, name string, flags, mode, gid uint32) error {
	size := 4 + 2 + len(name) + 4 + 4 + 4 /* fid[4] name[s] flags[4] mode[4] gid[4] */
	p, err := packCommon(fc, size, Tlcreate, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Name = name
	fc.Flags = flags
	fc.Perm = mode
	fc.Ngid = gid
	p = pint32(fid, p)
	p = pstr(name, p)
	p = pint32(flags, p)
	p = pint32(mode, p)
	pint32(gid, p)
	return nil
}

// Create a Rlcreate message in the specified Fcall.
func PackRlcreate(fc *Fcall, qid *Qid, iounit uint32) error {
	return packQidIounit(fc, Rlcreate, qid, iounit)
}

// Create a Tsymlink message in the specified Fcall: make name in the
// directory fid a symlink to target, with the group gid (in fc.Ngid).
func PackTsymlink(fc *Fcall, fid uint32, name, target string, gid uint32) error {
	size := 4 + 2 + len(name) + 2 + len(target) + 4 /* fid[4] name[s] symtgt[s] gid[4] */
	p, err := packCommon(fc, size, Tsymlink, name, target)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Name = name
	fc.Target = target
	fc.Ngid = gid
	p = pint32(fid, p)
	p = pstr(name, p)
	p = pstr(target, p)
	pint32(gid, p)
	return nil
}

// Create a Rsymlink message in the specified Fcall.
func PackRsymlink(fc *Fcall, qid *Qid) error {
	return packQid(fc, Rsymlink, qid)
}

// Create a Tmknod message in the specified Fcall: make name in the
// directory fid a special file with the Linux mode (in fc.Perm), the
// device number major and minor, and the group gid (in fc.Ngid).
func PackTmknod(fc *Fcall, fid uint32, name string, mode, major, minor, gid uint32) error {
	size := 4 + 2 + len(name) + 4 + 4 + 4 + 4 /* fid[4] name[s] mode[4] major[4] minor[4] gid[4] */
	p, err := packCommon(fc, size, Tmknod, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Name = name
	fc.Perm = mode
	fc.Major = major
	fc.Minor = minor
	fc.Ngid = gid
	p = pint32(fid, p)
	p = pstr(name, p)
	p = pint32(mode, p)
	p = pint32(major, p)
	p = pint32(minor, p)
	pint32(gid, p)
	return nil
}

// Create a Rmknod message in the specified Fcall.
func PackRmknod(fc *Fcall, qid *Qid) error {
	return packQid(fc, Rmknod, qid)
}

// Create a Trename message in the specified Fcall: move the file fid to
// name in the directory dfid.
func PackTrename(fc *Fcall, fid, dfid uint32, name string) error {
	size := 4 + 4 + 2 + len(name) /* fid[4] dfid[4] name[s] */
	p, err := packCommon(fc, size, Trename, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Dfid = dfid
	fc.Name = name
	p = pint32(fid, p)
	p = pint32(dfid, p)
	pstr(name, p)
	return nil
}

// Create a Rrename message in the specified Fcall.
func PackRrename(fc *Fcall) error {
	_, err := packCommon(fc, 0, Rrename)
	return err
}

// Create a Treadlink message in the specified Fcall.
func PackTreadlink(fc *Fcall, fid uint32) error {
	p, err := packCommon(fc, 4, Treadlink) /* fid[4] */
	if err != nil {
		return err
	}

	fc.Fid = fid
	pint32(fid, p)
	return nil
}

// Create a Rreadlink message in the specified Fcall.
func PackRreadlink(fc *Fcall, target string) error {
	p, err := packCommon(fc, 2+len(target), Rreadlink, target) /* target[s] */
	if err != nil {
		return err
	}

	fc.Target = target
	pstr(target, p)
	return nil
}

// Create a Tgetattr message in the specified Fcall. Mask holds the GA*
// bits of the attributes requested.
func PackTgetattr(fc *Fcall, fid uint32, mask uint64) error {
	p, err := packCommon(fc, 4+8, Tgetattr) /* fid[4] request_mask[8] */
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Mask = mask
	p = pint32(fid, p)
	pint64(mask, p)
	return nil
}

// Create a Rgetattr message in the specified Fcall.
func PackRgetattr(fc *Fcall, a *Attr) error {
	size := 8 + 13 + 4 + 4 + 4 + /* valid[8] qid[13] mode[4] uid[4] gid[4] */
		8 + 8 + 8 + 8 + 8 + /* nlink[8] rdev[8] size[8] blksize[8] blocks[8] */
		4*16 + /* atime, mtime, ctime, btime: sec[8] nsec[8] each */
		8 + 8 /* gen[8] data_version[8] */
	p, err := packCommon(fc, size, Rgetattr)
	if err != nil {
		return err
	}

	fc.Attr = *a
	p = pint64(a.Valid, p)
	p = pqid(&a.Qid, p)
	p = pint32(a.Mode, p)
	p = pint32(a.Uid, p)
	p = pint32(a.Gid, p)
	p = pint64(a.Nlink, p)
	p = pint64(a.Rdev, p)
	p = pint64(a.Size, p)
	p = pint64(a.Blksize, p)
	p = pint64(a.Blocks, p)
	p = ptimespec(&a.Atime, p)
	p = ptimespec(&a.Mtime, p)
	p = ptimespec(&a.Ctime, p)
	p = ptimespec(&a.Btime, p)
	p = pint64(a.Gen, p)
	pint64(a.DataVersion, p)
	return nil
}

// Create a Tsetattr message in the specified Fcall.
func PackTsetattr(fc *Fcall, fid uint32, a *SetAttr) error {
	size := 4 + 4 + 4 + 4 + 4 + 8 + /* fid[4] valid[4] mode[4] uid[4] gid[4] size[8] */
		2*16 /* atime, mtime: sec[8] nsec[8] each */
	p, err := packCommon(fc, size, Tsetattr)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.SetAttr = *a
	p = pint32(fid, p)
	p = pint32(a.Valid, p)
	p = pint32(a.Mode, p)
	p = pint32(a.Uid, p)
	p = pint32(a.Gid, p)
	p = pint64(a.Size, p)
	p = ptimespec(&a.Atime, p)
	ptimespec(&a.Mtime, p)
	return nil
}

// Create a Rsetattr message in the specified Fcall.
func PackRsetattr(fc *Fcall) error {
	_, err := packCommon(fc, 0, Rsetattr)
	return err
}

// Create a Txattrwalk message in the specified Fcall: make newfid a fid
// for reading the extended attribute name of the file fid, or, if name is
// empty, the list of the file's attribute names.
func PackTxattrwalk(fc *Fcall, fid, newfid uint32, name string) error {
	size := 4 + 4 + 2 + len(name) /* fid[4] newfid[4] name[s] */
	p, err := packCommon(fc, size, Txattrwalk, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Newfid = newfid
	fc.Name = name
	p = pint32(fid, p)
	p = pint32(newfid, p)
	pstr(name, p)
	return nil
}

// Create a Rxattrwalk message in the specified Fcall: the attribute's
// value is size bytes long.
func PackRxattrwalk(fc *Fcall, size uint64) error {
	p, err := packCommon(fc, 8, Rxattrwalk) /* size[8] */
	if err != nil {
		return err
	}

	fc.AttrSize = size
	pint64(size, p)
	return nil
}

// Create a Txattrcreate message in the specified Fcall: turn fid into a
// fid for writing the size bytes of the extended attribute name, with the
// XATTR* flags. The attribute is set when the fid is clunked.
func PackTxattrcreate(fc *Fcall, fid uint32, name string, size uint64, flags uint32) error {
	msize := 4 + 2 + len(name) + 8 + 4 /* fid[4] name[s] attr_size[8] flags[4] */
	p, err := packCommon(fc, msize, Txattrcreate, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Name = name
	fc.AttrSize = size
	fc.Flags = flags
	p = pint32(fid, p)
	p = pstr(name, p)
	p = pint64(size, p)
	pint32(flags, p)
	return nil
}

// Create a Rxattrcreate message in the specified Fcall.
func PackRxattrcreate(fc *Fcall) error {
	_, err := packCommon(fc, 0, Rxattrcreate)
	return err
}

// Create a Treaddir message in the specified Fcall. Offset is 0 or the
// Offset of the last entry a previous Rreaddir returned.
func PackTreaddir(fc *Fcall, fid uint32, offset uint64, count uint32) error {
	size := 4 + 8 + 4 /* fid[4] offset[8] count[4] */
	p, err := packCommon(fc, size, Treaddir)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Offset = offset
	fc.Count = count
	p = pint32(fid, p)
	p = pint64(offset, p)
	pint32(count, p)
	return nil
}

// Initializes the specified Fcall value to contain Rreaddir message with
// room for count bytes of entries. The user should pack the entries into
// fc.Data with PackDirent and call SetRreaddirCount with the number of
// bytes used.
func InitRreaddir(fc *Fcall, count uint32) error {
	return initCountData(fc, Rreaddir, count)
}

// Updates the size of the entries an Rreaddir holds. Expects that the
// Fcall value is already initialized by InitRreaddir.
func SetRreaddirCount(fc *Fcall, count uint32) {
	SetRreadCount(fc, count) // Rreaddir has Rread's layout
}

// Create a Rreaddir message in the specified Fcall from data, entries
// packed with PackDirent.
func PackRreaddir(fc *Fcall, data []byte) error {
	if err := InitRreaddir(fc, uint32(len(data))); err != nil {
		return err
	}

	copy(fc.Data, data)
	return nil
}

// Create a Tfsync message in the specified Fcall. If datasync is non-zero,
// only the file's data, not its metadata, need reach stable storage.
func PackTfsync(fc *Fcall, fid uint32, datasync uint32) error {
	p, err := packCommon(fc, 4+4, Tfsync) /* fid[4] datasync[4] */
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Datasync = datasync
	p = pint32(fid, p)
	pint32(datasync, p)
	return nil
}

// Create a Rfsync message in the specified Fcall.
func PackRfsync(fc *Fcall) error {
	_, err := packCommon(fc, 0, Rfsync)
	return err
}

// Create a Tlock message in the specified Fcall.
func PackTlock(fc *Fcall, fid uint32, l *Lock) error {
	size := 4 + 1 + 4 + 8 + 8 + 4 + 2 + len(l.ClientID) /* fid[4] type[1] flags[4] start[8] length[8] proc_id[4] client_id[s] */
	p, err := packCommon(fc, size, Tlock, l.ClientID)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Lock = *l
	p = pint32(fid, p)
	p = pint8(l.Type, p)
	p = pint32(l.Flags, p)
	p = pint64(l.Start, p)
	p = pint64(l.Length, p)
	p = pint32(l.ProcID, p)
	pstr(l.ClientID, p)
	return nil
}

// Create a Rlock message in the specified Fcall. Status is an LS* value.
func PackRlock(fc *Fcall, status uint8) error {
	p, err := packCommon(fc, 1, Rlock) /* status[1] */
	if err != nil {
		return err
	}

	fc.LockStatus = status
	pint8(status, p)
	return nil
}

// Create a Tgetlock message in the specified Fcall. The lock's Flags are
// not sent.
func PackTgetlock(fc *Fcall, fid uint32, l *Lock) error {
	p, err := packCommon(fc, 4+getlockSize(l), Tgetlock, l.ClientID) /* fid[4] getlock */
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Lock = *l
	fc.Lock.Flags = 0
	pgetlock(l, pint32(fid, p))
	return nil
}

// Create a Rgetlock message in the specified Fcall: the lock that would
// prevent the one Tgetlock asked about, or that lock with type LTUNLCK if
// none would. The lock's Flags are not sent.
func PackRgetlock(fc *Fcall, l *Lock) error {
	p, err := packCommon(fc, getlockSize(l), Rgetlock, l.ClientID)
	if err != nil {
		return err
	}

	fc.Lock = *l
	fc.Lock.Flags = 0
	pgetlock(l, p)
	return nil
}

func getlockSize(l *Lock) int {
	return 1 + 8 + 8 + 4 + 2 + len(l.ClientID) /* type[1] start[8] length[8] proc_id[4] client_id[s] */
}

func pgetlock(l *Lock, p []byte) []byte {
	p = pint8(l.Type, p)
	p = pint64(l.Start, p)
	p = pint64(l.Length, p)
	p = pint32(l.ProcID, p)
	return pstr(l.ClientID, p)
}

// Create a Tlink message in the specified Fcall: make name in the
// directory dfid a hard link to the file fid.
func PackTlink(fc *Fcall, dfid, fid uint32, name string) error {
	size := 4 + 4 + 2 + len(name) /* dfid[4] fid[4] name[s] */
	p, err := packCommon(fc, size, Tlink, name)
	if err != nil {
		return err
	}

	fc.Dfid = dfid
	fc.Fid = fid
	fc.Name = name
	p = pint32(dfid, p)
	p = pint32(fid, p)
	pstr(name, p)
	return nil
}

// Create a Rlink message in the specified Fcall.
func PackRlink(fc *Fcall) error {
	_, err := packCommon(fc, 0, Rlink)
	return err
}

// Create a Tmkdir message in the specified Fcall: make the directory
// name in the directory fid, with the Linux mode (in fc.Perm) and the
// group gid (in fc.Ngid).
func PackTmkdir(fc *Fcall, fid uint32, name string, mode, gid uint32) error {
	size := 4 + 2 + len(name) + 4 + 4 /* dfid[4] name[s] mode[4] gid[4] */
	p, err := packCommon(fc, size, Tmkdir, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Name = name
	fc.Perm = mode
	fc.Ngid = gid
	p = pint32(fid, p)
	p = pstr(name, p)
	p = pint32(mode, p)
	pint32(gid, p)
	return nil
}

// Create a Rmkdir message in the specified Fcall.
func PackRmkdir(fc *Fcall, qid *Qid) error {
	return packQid(fc, Rmkdir, qid)
}

// Create a Trenameat message in the specified Fcall: move oldname in the
// directory olddirfid (fc.Fid, fc.Oldname) to newname in the directory
// newdirfid (fc.Dfid, fc.Name).
func PackTrenameat(fc *Fcall, olddirfid uint32, oldname string, newdirfid uint32, newname string) error {
	size := 4 + 2 + len(oldname) + 4 + 2 + len(newname) /* olddirfid[4] oldname[s] newdirfid[4] newname[s] */
	p, err := packCommon(fc, size, Trenameat, oldname, newname)
	if err != nil {
		return err
	}

	fc.Fid = olddirfid
	fc.Oldname = oldname
	fc.Dfid = newdirfid
	fc.Name = newname
	p = pint32(olddirfid, p)
	p = pstr(oldname, p)
	p = pint32(newdirfid, p)
	pstr(newname, p)
	return nil
}

// Create a Rrenameat message in the specified Fcall.
func PackRrenameat(fc *Fcall) error {
	_, err := packCommon(fc, 0, Rrenameat)
	return err
}

// Create a Tunlinkat message in the specified Fcall: remove name from the
// directory fid. Flags is ATREMOVEDIR to remove a directory, else 0.
func PackTunlinkat(fc *Fcall, fid uint32, name string, flags uint32) error {
	size := 4 + 2 + len(name) + 4 /* dirfd[4] name[s] flags[4] */
	p, err := packCommon(fc, size, Tunlinkat, name)
	if err != nil {
		return err
	}

	fc.Fid = fid
	fc.Name = name
	fc.Flags = flags
	p = pint32(fid, p)
	p = pstr(name, p)
	pint32(flags, p)
	return nil
}

// Create a Runlinkat message in the specified Fcall.
func PackRunlinkat(fc *Fcall) error {
	_, err := packCommon(fc, 0, Runlinkat)
	return err
}

// PackDirent writes the directory entry d to the start of buf, as Rreaddir
// carries it, and returns the number of bytes written: 0 if buf is too
// small to hold it. It returns an error if d's name is longer than
// MAXSTR bytes, which no buffer can hold: a listing leaves such an entry
// out, since no message can name it.
func PackDirent(buf []byte, d *Dirent) (int, error) {
	if len(d.Name) > MAXSTR {
		return 0, errLongString
	}
	n := 13 + 8 + 1 + 2 + len(d.Name) /* qid[13] offset[8] type[1] name[s] */
	if n > len(buf) {
		return 0, nil
	}

	p := pqid(&d.Qid, buf)
	p = pint64(d.Offset, p)
	p = pint8(d.Type, p)
	pstr(d.Name, p)
	return n, nil
}

// UnpackDirent reads the directory entry at the start of buf, as Rreaddir
// carries it, and returns it with the rest of buf.
func UnpackDirent(buf []byte) (*Dirent, []byte, error) {
	dec := decoder{buf: buf}
	d := new(Dirent)
	dec.qid(&d.Qid)
	d.Offset = dec.u64()
	d.Type = dec.u8()
	d.Name = dec.str()
	if dec.failed {
		s := fmt.Sprintf("short buffer: %d bytes do not hold a directory entry", len(buf))
		return nil, nil, &Error{s, EINVAL}
	}

	return d, dec.buf, nil
}

func packQid(fc *Fcall, typ uint8, qid *Qid) error {
	p, err := packCommon(fc, 13, typ) /* qid[13] */
	if err != nil {
		return err
	}

	fc.Qid = *qid
	pqid(qid, p)
	return nil
}

func packQidIounit(fc *Fcall, typ uint8, qid *Qid, iounit uint32) error {
	p, err := packCommon(fc, 13+4, typ) /* qid[13] iounit[4] */
	if err != nil {
		return err
	}

	fc.Qid = *qid
	fc.Iounit = iounit
	p = pqid(qid, p)
	pint32(iounit, p)
	return nil
}

func ptimespec(ts *Timespec, buf []byte) []byte {
	buf = pint64(ts.Sec, buf)
	return pint64(ts.Nsec, buf)
}
