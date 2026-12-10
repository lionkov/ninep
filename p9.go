// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The p9 package provides the definitions and functions used to implement
// the 9P2000 protocol and its 9P2000.u and 9P2000.L dialects.
package ninep

import (
	"encoding/binary"
	"fmt"
)

// 9P2000 message types
const (
	Tversion = 100 + iota
	Rversion
	Tauth
	Rauth
	Tattach
	Rattach
	Terror
	Rerror
	Tflush
	Rflush
	Twalk
	Rwalk
	Topen
	Ropen
	Tcreate
	Rcreate
	Tread
	Rread
	Twrite
	Rwrite
	Tclunk
	Rclunk
	Tremove
	Rremove
	Tstat
	Rstat
	Twstat
	Rwstat
	Tlast
)

// 9P2000.L message types. A failed 9P2000.L request is answered with
// Rlerror; Tlerror is never sent.
const (
	Tlerror      = 6
	Rlerror      = 7
	Tstatfs      = 8
	Rstatfs      = 9
	Tlopen       = 12
	Rlopen       = 13
	Tlcreate     = 14
	Rlcreate     = 15
	Tsymlink     = 16
	Rsymlink     = 17
	Tmknod       = 18
	Rmknod       = 19
	Trename      = 20
	Rrename      = 21
	Treadlink    = 22
	Rreadlink    = 23
	Tgetattr     = 24
	Rgetattr     = 25
	Tsetattr     = 26
	Rsetattr     = 27
	Txattrwalk   = 30
	Rxattrwalk   = 31
	Txattrcreate = 32
	Rxattrcreate = 33
	Treaddir     = 40
	Rreaddir     = 41
	Tfsync       = 50
	Rfsync       = 51
	Tlock        = 52
	Rlock        = 53
	Tgetlock     = 54
	Rgetlock     = 55
	Tlink        = 70
	Rlink        = 71
	Tmkdir       = 72
	Rmkdir       = 73
	Trenameat    = 74
	Rrenameat    = 75
	Tunlinkat    = 76
	Runlinkat    = 77
)

// Flags in Tlopen and Tlcreate (9P2000.L). They are Linux's open flags
// with their generic values, whatever the architecture of either side.
const (
	LORDONLY    = 00000000
	LOWRONLY    = 00000001
	LORDWR      = 00000002
	LONOACCESS  = 00000003
	LOACCMODE   = 00000003 // mask for the access mode
	LOCREATE    = 00000100
	LOEXCL      = 00000200
	LONOCTTY    = 00000400
	LOTRUNC     = 00001000
	LOAPPEND    = 00002000
	LONONBLOCK  = 00004000
	LODSYNC     = 00010000
	LOFASYNC    = 00020000
	LODIRECT    = 00040000
	LOLARGEFILE = 00100000
	LODIRECTORY = 00200000
	LONOFOLLOW  = 00400000
	LONOATIME   = 01000000
	LOCLOEXEC   = 02000000
	LOSYNC      = 04000000
)

// Flags in Tunlinkat (9P2000.L)
const (
	ATREMOVEDIR = 0x200 // remove a directory, as rmdir does
)

// Flags in Txattrcreate (9P2000.L)
const (
	XATTRCREATE  = 1 // fail if the attribute exists
	XATTRREPLACE = 2 // fail if the attribute does not exist
)

// Attributes requested in Tgetattr and returned as valid in Rgetattr
// (9P2000.L)
const (
	GAMODE        = 0x00000001
	GANLINK       = 0x00000002
	GAUID         = 0x00000004
	GAGID         = 0x00000008
	GARDEV        = 0x00000010
	GAATIME       = 0x00000020
	GAMTIME       = 0x00000040
	GACTIME       = 0x00000080
	GAINO         = 0x00000100
	GASIZE        = 0x00000200
	GABLOCKS      = 0x00000400
	GABTIME       = 0x00000800
	GAGEN         = 0x00001000
	GADATAVERSION = 0x00002000
	GABASIC       = 0x000007ff // mode through blocks
	GAALL         = 0x00003fff
)

// Attributes to change in Tsetattr (9P2000.L). SAATIME and SAMTIME
// without SAATIMESET and SAMTIMESET set the time to the server's present
// time; with them, to the time the request carries.
const (
	SAMODE     = 0x00000001
	SAUID      = 0x00000002
	SAGID      = 0x00000004
	SASIZE     = 0x00000008
	SAATIME    = 0x00000010
	SAMTIME    = 0x00000020
	SACTIME    = 0x00000040
	SAATIMESET = 0x00000080
	SAMTIMESET = 0x00000100
)

// Lock types in Tlock, Tgetlock and Rgetlock (9P2000.L)
const (
	LTRDLCK = 0
	LTWRLCK = 1
	LTUNLCK = 2
)

// Lock flags in Tlock (9P2000.L)
const (
	LFBLOCK   = 1 // the client will wait for the lock
	LFRECLAIM = 2
)

// Lock status in Rlock (9P2000.L)
const (
	LSSUCCESS = 0
	LSBLOCKED = 1 // the lock is held by someone else; the client may retry
	LSERROR   = 2
	LSGRACE   = 3
)

// Directory entry types in Rreaddir (9P2000.L): Linux's DT_* values
const (
	DTUNKNOWN = 0
	DTFIFO    = 1
	DTCHR     = 2
	DTDIR     = 4
	DTBLK     = 6
	DTREG     = 8
	DTLNK     = 10
	DTSOCK    = 12
)

const (
	MSIZE   = 1048576 + IOHDRSZ // default message size (1048576+IOHdrSz)
	IOHDRSZ = 24                // the non-data size of the Twrite messages
	PORT    = 564               // default port for 9P file servers
	MAXSTR  = 1<<16 - 1         // the longest string a message carries: its length is a 2-byte count
)

// Qid types
const (
	QTDIR     = 0x80 // directories
	QTAPPEND  = 0x40 // append only files
	QTEXCL    = 0x20 // exclusive use files
	QTMOUNT   = 0x10 // mounted channel
	QTAUTH    = 0x08 // authentication file
	QTTMP     = 0x04 // non-backed-up file
	QTSYMLINK = 0x02 // symbolic link (Unix, 9P2000.u)
	QTLINK    = 0x01 // hard link (Unix, 9P2000.u)
	QTFILE    = 0x00
)

// Flags for the mode field in Topen and Tcreate messages
const (
	OREAD   = 0x0    // open read-only
	OWRITE  = 0x1    // open write-only
	ORDWR   = 0x2    // open read-write
	OEXEC   = 0x3    // execute (== read but check execute permission)
	OTRUNC  = 0x10   // or'ed in (except for exec), truncate file first
	OCEXEC  = 0x20   // or'ed in, close on exec
	ORCLOSE = 0x40   // or'ed in, remove on close
	OAPPEND = 0x80   // or'ed in, append only
	OEXCL   = 0x1000 // or'ed in, exclusive client use
)

// File modes
const (
	DMDIR       = 0x80000000 // mode bit for directories
	DMAPPEND    = 0x40000000 // mode bit for append only files
	DMEXCL      = 0x20000000 // mode bit for exclusive use files
	DMMOUNT     = 0x10000000 // mode bit for mounted channel
	DMAUTH      = 0x08000000 // mode bit for authentication file
	DMTMP       = 0x04000000 // mode bit for non-backed-up file
	DMSYMLINK   = 0x02000000 // mode bit for symbolic link (Unix, 9P2000.u)
	DMLINK      = 0x01000000 // mode bit for hard link (Unix, 9P2000.u)
	DMDEVICE    = 0x00800000 // mode bit for device file (Unix, 9P2000.u)
	DMNAMEDPIPE = 0x00200000 // mode bit for named pipe (Unix, 9P2000.u)
	DMSOCKET    = 0x00100000 // mode bit for socket (Unix, 9P2000.u)
	DMSETUID    = 0x00080000 // mode bit for setuid (Unix, 9P2000.u)
	DMSETGID    = 0x00040000 // mode bit for setgid (Unix, 9P2000.u)
	DMREAD      = 0x4        // mode bit for read permission
	DMWRITE     = 0x2        // mode bit for write permission
	DMEXEC      = 0x1        // mode bit for execute permission
)

const (
	NOTAG uint16 = 0xFFFF     // no tag specified
	NOFID uint32 = 0xFFFFFFFF // no fid specified
	NOUID uint32 = 0xFFFFFFFF // no uid specified
)

// Error values: Linux's errnos, which 9P2000.u and 9P2000.L carry
const (
	EPERM      = 1
	ENOENT     = 2
	EIO        = 5
	E2BIG      = 7
	EACCES     = 13
	EEXIST     = 17
	EXDEV      = 18
	ENOTDIR    = 20
	EISDIR     = 21
	EINVAL     = 22
	ENOLCK     = 37
	ENOSYS     = 38
	ENOTEMPTY  = 39
	EOPNOTSUPP = 95
)

// Error represents a 9P2000 (and 9P2000.u) error
type Error struct {
	Err      string // textual representation of the error
	Errornum uint32 // numeric representation of the error (9P2000.u)
}

// File identifier
type Qid struct {
	Type    uint8  // type of the file (high 8 bits of the mode)
	Version uint32 // version number for the path
	Path    uint64 // server's unique identification of the file
}

// Dir describes a file
type Dir struct {
	Size   uint16 // size-2 of the Dir on the wire
	Type   uint16
	Dev    uint32
	Qid           // file's Qid
	Mode   uint32 // permissions and flags
	Atime  uint32 // last access time in seconds
	Mtime  uint32 // last modified time in seconds
	Length uint64 // file length in bytes
	Name   string // file name
	Uid    string // owner name
	Gid    string // group name
	Muid   string // name of the last user that modified the file

	/* 9P2000.u extension */
	Ext     string // special file's descriptor
	Uidnum  uint32 // owner ID
	Gidnum  uint32 // group ID
	Muidnum uint32 // ID of the last user that modified the file
}

// Fcall represents a 9P2000 message
type Fcall struct {
	Size    uint32   // size of the message
	Type    uint8    // message type
	Fid     uint32   // file identifier
	Tag     uint16   // message tag
	Msize   uint32   // maximum message size (used by Tversion, Rversion)
	Version string   // protocol version (used by Tversion, Rversion)
	Oldtag  uint16   // tag of the message to flush (used by Tflush)
	Error   string   // error (used by Rerror)
	Qid              // file Qid (used by Rauth, Rattach, Ropen, Rcreate)
	Iounit  uint32   // maximum bytes read without breaking in multiple messages (used by Ropen, Rcreate)
	Afid    uint32   // authentication fid (used by Tauth, Tattach)
	Uname   string   // user name (used by Tauth, Tattach)
	Aname   string   // attach name (used by Tauth, Tattach)
	Perm    uint32   // file permission (mode) (used by Tcreate)
	Name    string   // file name (used by Tcreate)
	Mode    uint8    // open mode (used by Topen, Tcreate)
	Newfid  uint32   // the fid that represents the file walked to (used by Twalk)
	Wname   []string // list of names to walk (used by Twalk)
	Wqid    []Qid    // list of Qids for the walked files (used by Rwalk)
	Offset  uint64   // offset in the file to read/write from/to (used by Tread, Twrite)
	Count   uint32   // number of bytes read/written (used by Tread, Rread, Twrite, Rwrite)
	Data    []uint8  // data read/to-write (used by Rread, Twrite)
	Dir              // file description (used by Rstat, Twstat)

	/* 9P2000.u extensions */
	Errornum uint32 // error code, 9P2000.u only (used by Rerror)
	Ext      string // special file description, 9P2000.u only (used by Tcreate)
	Unamenum uint32 // user ID, 9P2000.u only (used by Tauth, Tattach)

	/* 9P2000.L extensions. Errornum carries Rlerror's errno; Perm carries
	   the Linux mode of Tlcreate, Tmknod and Tmkdir; Fid names the
	   directory in Tlcreate, Tsymlink, Tmknod, Tmkdir and Tunlinkat. */
	Flags      uint32  // LO* open flags (Tlopen, Tlcreate), XATTR* (Txattrcreate), ATREMOVEDIR (Tunlinkat)
	Ngid       uint32  // group of the new file (Tlcreate, Tsymlink, Tmknod, Tmkdir)
	Major      uint32  // device major number (Tmknod)
	Minor      uint32  // device minor number (Tmknod)
	Target     string  // symlink target (Tsymlink, Rreadlink)
	Dfid       uint32  // directory that receives the new name (Trename, Tlink, Trenameat)
	Oldname    string  // name to rename (Trenameat); Name is the new one
	Mask       uint64  // GA* attributes requested (Tgetattr)
	Attr       Attr    // file attributes (Rgetattr)
	SetAttr    SetAttr // attributes to change (Tsetattr)
	Statfs     Statfs  // file system status (Rstatfs)
	AttrSize   uint64  // size of the extended attribute value (Rxattrwalk, Txattrcreate)
	Lock       Lock    // byte-range lock (Tlock, Tgetlock, Rgetlock)
	LockStatus uint8   // LS* outcome of a lock request (Rlock)
	Datasync   uint32  // non-zero to sync only the data (Tfsync)

	Pkt []uint8 // raw packet data
	Buf []uint8 // buffer to put the raw data in
}

// Timespec is a time in seconds and nanoseconds since the Unix epoch.
type Timespec struct {
	Sec  uint64
	Nsec uint64
}

// Attr holds a file's attributes as Rgetattr carries them (9P2000.L).
// Valid holds the GA* bits of the fields the server filled in.
type Attr struct {
	Valid       uint64
	Qid         Qid
	Mode        uint32 // Unix mode: file type and permission bits
	Uid         uint32
	Gid         uint32
	Nlink       uint64
	Rdev        uint64
	Size        uint64
	Blksize     uint64
	Blocks      uint64
	Atime       Timespec
	Mtime       Timespec
	Ctime       Timespec
	Btime       Timespec
	Gen         uint64
	DataVersion uint64
}

// SetAttr holds the attributes Tsetattr changes (9P2000.L). Valid holds
// the SA* bits of the fields to change; the others are ignored.
type SetAttr struct {
	Valid uint32
	Mode  uint32 // permission bits
	Uid   uint32
	Gid   uint32
	Size  uint64
	Atime Timespec
	Mtime Timespec
}

// Statfs describes a file system as Rstatfs carries it (9P2000.L), in the
// terms of Linux's statfs(2).
type Statfs struct {
	Type    uint32
	Bsize   uint32
	Blocks  uint64
	Bfree   uint64
	Bavail  uint64
	Files   uint64
	Ffree   uint64
	Fsid    uint64
	Namelen uint32
}

// Lock describes a byte-range lock in Tlock, Tgetlock and Rgetlock
// (9P2000.L). Flags is carried only by Tlock.
type Lock struct {
	Type     uint8  // LT*
	Flags    uint32 // LF*
	Start    uint64
	Length   uint64 // 0 means to the end of the file
	ProcID   uint32
	ClientID string
}

// Dirent is a directory entry as Rreaddir carries it (9P2000.L). Offset
// is the server's position after the entry: a Treaddir from it continues
// with the next one.
type Dirent struct {
	Qid    Qid
	Offset uint64
	Type   uint8 // DT*
	Name   string
}

// Interface for accessing users and groups
type Users interface {
	Uid2User(uid int) User
	Uname2User(uname string) User
	Gid2Group(gid int) Group
	Gname2Group(gname string) Group
}

// Represents a user
type User interface {
	Name() string          // user name
	Id() int               // user id
	Groups() []Group       // groups the user belongs to (can return nil)
	IsMember(g Group) bool // returns true if the user is member of the specified group
}

// Represents a group of users
type Group interface {
	Name() string    // group name
	Id() int         // group id
	Members() []User // list of members that belong to the group (can return nil)
}

// Gint32 decodes the little-endian 32-bit integer at the start of buf,
// which must hold at least four bytes, and returns it with the rest of
// buf.
func Gint32(buf []byte) (uint32, []byte) {
	return binary.LittleEndian.Uint32(buf), buf[4:]
}

// A decoder reads the fields of a 9P message in order. A read that would
// run past the end of buf marks the decoder failed and returns a zero
// value, and so does every read after it, so a caller reads all of a
// message's fields and checks failed once, at the end.
type decoder struct {
	buf    []byte
	failed bool
}

// next returns the next n bytes of the message, or nil if fewer remain.
func (d *decoder) next(n int) []byte {
	if d.failed || n < 0 || n > len(d.buf) {
		d.fail()
		return nil
	}

	b := d.buf[:n]
	d.buf = d.buf[n:]
	return b
}

func (d *decoder) fail() {
	d.failed = true
	d.buf = nil
}

func (d *decoder) u8() uint8 {
	if b := d.next(1); b != nil {
		return b[0]
	}
	return 0
}

func (d *decoder) u16() uint16 {
	if b := d.next(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (d *decoder) u32() uint32 {
	if b := d.next(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (d *decoder) u64() uint64 {
	if b := d.next(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (d *decoder) str() string {
	return string(d.next(int(d.u16())))
}

// count reads a two-byte element count for elements of at least min bytes
// each. A count the rest of the message cannot hold fails the decoder and
// reads as zero, so nothing is allocated for it.
func (d *decoder) count(min int) int {
	n := int(d.u16())
	if n*min > len(d.buf) {
		d.fail()
		return 0
	}
	return n
}

func (d *decoder) timespec(ts *Timespec) {
	ts.Sec = d.u64()
	ts.Nsec = d.u64()
}

func (d *decoder) qid(qid *Qid) {
	qid.Type = d.u8()
	qid.Version = d.u32()
	qid.Path = d.u64()
}

func (d *decoder) stat(st *Dir, dotu bool) {
	st.Size = d.u16()
	st.Type = d.u16()
	st.Dev = d.u32()
	d.qid(&st.Qid)
	st.Mode = d.u32()
	st.Atime = d.u32()
	st.Mtime = d.u32()
	st.Length = d.u64()
	st.Name = d.str()
	st.Uid = d.str()
	st.Gid = d.str()
	st.Muid = d.str()
	if dotu {
		st.Ext = d.str()
		st.Uidnum = d.u32()
		st.Gidnum = d.u32()
		st.Muidnum = d.u32()
	} else {
		st.Uidnum = NOUID
		st.Gidnum = NOUID
		st.Muidnum = NOUID
	}
}

func pint8(val uint8, buf []byte) []byte {
	buf[0] = val
	return buf[1:]
}

func pint16(val uint16, buf []byte) []byte {
	buf[0] = uint8(val)
	buf[1] = uint8(val >> 8)
	return buf[2:]
}

func pint32(val uint32, buf []byte) []byte {
	buf[0] = uint8(val)
	buf[1] = uint8(val >> 8)
	buf[2] = uint8(val >> 16)
	buf[3] = uint8(val >> 24)
	return buf[4:]
}

func pint64(val uint64, buf []byte) []byte {
	buf[0] = uint8(val)
	buf[1] = uint8(val >> 8)
	buf[2] = uint8(val >> 16)
	buf[3] = uint8(val >> 24)
	buf[4] = uint8(val >> 32)
	buf[5] = uint8(val >> 40)
	buf[6] = uint8(val >> 48)
	buf[7] = uint8(val >> 56)
	return buf[8:]
}

// pstr writes val, which is at most MAXSTR bytes long: packCommon refuses
// a message with a longer string.
func pstr(val string, buf []byte) []byte {
	n := uint16(len(val))
	buf = pint16(n, buf)
	b := []byte(val)
	copy(buf, b)
	return buf[n:]
}

func pqid(val *Qid, buf []byte) []byte {
	buf = pint8(val.Type, buf)
	buf = pint32(val.Version, buf)
	buf = pint64(val.Path, buf)

	return buf
}

// errLongString refuses a message that would carry a string longer than
// MAXSTR bytes, or a stat longer than MAXSTR bytes in all.
var errLongString = &Error{"string longer than 65535 bytes", EINVAL}

// checkStat returns errLongString if d packed as a stat is longer than
// MAXSTR bytes: the stat's size and the stat[n] of an Rstat or a Twstat
// that carries it are 2-byte counts.
func checkStat(d *Dir, dotu bool) error {
	if statsz(d, dotu) > MAXSTR {
		return errLongString
	}
	return nil
}

func statsz(d *Dir, dotu bool) int {
	sz := 2 + 2 + 4 + 13 + 4 + 4 + 4 + 8 + 2 + 2 + 2 + 2 + len(d.Name) + len(d.Uid) + len(d.Gid) + len(d.Muid)
	if dotu {
		sz += 2 + 4 + 4 + 4 + len(d.Ext)
	}
	return sz
}

func pstat(d *Dir, buf []byte, dotu bool) []byte {
	sz := statsz(d, dotu)
	buf = pint16(uint16(sz-2), buf)
	buf = pint16(d.Type, buf)
	buf = pint32(d.Dev, buf)
	buf = pqid(&d.Qid, buf)
	buf = pint32(d.Mode, buf)
	buf = pint32(d.Atime, buf)
	buf = pint32(d.Mtime, buf)
	buf = pint64(d.Length, buf)
	buf = pstr(d.Name, buf)
	buf = pstr(d.Uid, buf)
	buf = pstr(d.Gid, buf)
	buf = pstr(d.Muid, buf)
	if dotu {
		buf = pstr(d.Ext, buf)
		buf = pint32(d.Uidnum, buf)
		buf = pint32(d.Gidnum, buf)
		buf = pint32(d.Muidnum, buf)
	}

	return buf
}

// PackDir returns d as a stat, as a directory's Rread carries it, in
// 9P2000.u form if dotu is true; or nil if d is longer than a stat can
// be, MAXSTR bytes. A listing leaves such a file out, since no message
// can carry its stat.
func PackDir(d *Dir, dotu bool) []byte {
	if checkStat(d, dotu) != nil {
		return nil
	}
	sz := statsz(d, dotu)
	buf := make([]byte, sz)
	pstat(d, buf, dotu)
	return buf
}

// Converts the on-the-wire representation of a stat to Stat value.
// Returns an error if the conversion is impossible, otherwise
// a pointer to a Stat value.
func UnpackDir(buf []byte, dotu bool) (d *Dir, b []byte, amt int, err error) {
	dec := decoder{buf: buf}
	d = new(Dir)
	dec.stat(d, dotu)
	if dec.failed {
		s := fmt.Sprintf("short buffer: %d bytes do not hold a stat", len(buf))
		return nil, nil, 0, &Error{s, EINVAL}
	}

	return d, dec.buf, len(buf) - len(dec.buf), nil
}

// ChangeMode returns true if Dir contains a mode change value. This should be used in
// conjunction with Twstat and Rwstat.
func (d *Dir) ChangeMode() bool {
	return d.Mode != ^uint32(0)
}

// ChangeTime returns true if Dir contains an mtime change value. This should be used in
// conjunction with Twstat and Rwstat.
func (d *Dir) ChangeMtime() bool {
	return d.Mtime != ^uint32(0)
}

// ChangeLength returns true if Dir contains a length change value. This should be used in
// conjunction with Twstat and Rwstat.
func (d *Dir) ChangeLength() bool {
	return d.Length != ^uint64(0)
}

// ChangeName returns true if Dir contains a name change value. This should be used in
// conjunction with Twstat and Rwstat to implement rename.
func (d *Dir) ChangeName() bool {
	return d.Name != ""
}

// ChangeGID returns true if Dir contains a gid change value. This should be used in
// conjunction with Twstat and Rwstat.
func (d *Dir) ChangeGID() bool {
	return d.Gid != ""
}

// ChangeIllegalFields returns true if Dir contains values that would request illegal fields to be
// changed; these are type, dev, and qid.  The size field is ignored because it's not kept in tact.
// Any 9p server should return error to a Wstat request when this method returns true.
func (d *Dir) ChangeIllegalFields() bool {
	return d.Type != ^uint16(0) || d.Dev != ^uint32(0) || d.Qid.Type != ^uint8(0) || d.Qid.Version != ^uint32(0) || d.Qid.Path != ^uint64(0) || d.Atime != ^uint32(0) || d.Uid != "" || d.Muid != ""
}

// Allocates a new Fcall.
func NewFcall(sz uint32) *Fcall {
	fc := new(Fcall)
	fc.Buf = make([]byte, sz)

	return fc
}

// Sets the tag of a Fcall.
func SetTag(fc *Fcall, tag uint16) {
	fc.Tag = tag
	pint16(tag, fc.Pkt[5:])
}

// packCommon starts in fc a message of type id whose body takes size
// bytes, and returns the buffer the body goes in. It refuses the message
// if a string in strs, those the body carries, is longer than MAXSTR
// bytes, or if fc's buffer cannot hold it.
func packCommon(fc *Fcall, size int, id uint8, strs ...string) ([]byte, error) {
	for _, s := range strs {
		if len(s) > MAXSTR {
			return nil, errLongString
		}
	}

	size += 4 + 1 + 2 /* size[4] id[1] tag[2] */
	if len(fc.Buf) < int(size) {
		return nil, &Error{"buffer too small", EINVAL}
	}

	fc.Size = uint32(size)
	fc.Type = id
	fc.Tag = NOTAG
	p := fc.Buf
	p = pint32(uint32(size), p)
	p = pint8(id, p)
	p = pint16(NOTAG, p)
	fc.Pkt = fc.Buf[0:size]

	return p, nil
}

func (err *Error) Error() string {
	if err != nil {
		return fmt.Sprintf("%s: %d", err.Err, err.Errornum)
	}

	return ""
}

// NewWstatDir creates a dir struct with all
// entries set to 'off', i.e. the server Wstat
// operation will be a no op unless you change
// something. It will be correct for both 9p2000
// and 9p2000.u
func NewWstatDir() *Dir {
	// Ignore Size, and 9p servers should too,
	// because this field isn't kept in tact: a
	// maximal value is truncated.
	return &Dir{
		Type:    ^uint16(0),
		Dev:     ^uint32(0),
		Qid:     Qid{Type: ^uint8(0), Version: ^uint32(0), Path: ^uint64(0)},
		Mode:    ^uint32(0),
		Length:  ^uint64(0),
		Atime:   ^uint32(0),
		Mtime:   ^uint32(0),
		Name:    "",
		Uid:     "",
		Gid:     "",
		Muid:    "",
		Uidnum:  ^uint32(0),
		Gidnum:  ^uint32(0),
		Muidnum: ^uint32(0),
	}
}
