// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import (
	"fmt"
)

// Creates a Fcall value from the on-the-wire representation. If
// dotu is true, reads 9P2000.u messages; a 9P2000.L connection reads
// with dotu true too, since its Tauth and Tattach carry n_uname. The
// 9P2000.L messages read the same in every dialect. Returns the unpacked
// message, error and how many bytes from the buffer were used by the
// message.
//
// A message whose fields do not fill its size exactly, short or long,
// is an error.
func Unpack(buf []byte, dotu bool) (fc *Fcall, err error, fcsz int) {
	if len(buf) < 7 {
		return nil, &Error{"buffer too short", EINVAL}, 0
	}

	fc = new(Fcall)
	fc.Fid = NOFID
	fc.Afid = NOFID
	fc.Newfid = NOFID
	fc.Dfid = NOFID

	d := decoder{buf: buf}
	fc.Size = d.u32()
	fc.Type = d.u8()
	fc.Tag = d.u16()

	if int(fc.Size) > len(buf) || fc.Size < 7 {
		return nil, &Error{fmt.Sprintf("buffer too short: %d expected %d",
				len(buf), fc.Size),
				EINVAL},
			0
	}

	d.buf = buf[7:fc.Size]
	fc.Pkt = buf[0:fc.Size]
	fcsz = int(fc.Size)
	switch fc.Type {
	default:
		return nil, &Error{"invalid message id", EINVAL}, 0

	case Tversion, Rversion:
		fc.Msize = d.u32()
		fc.Version = d.str()

	case Tauth:
		fc.Afid = d.u32()
		fc.Uname = d.str()
		fc.Aname = d.str()
		fc.Unamenum = NOUID
		if dotu && len(d.buf) > 0 {
			fc.Unamenum = d.u32()
		}

	case Rauth, Rattach, Rsymlink, Rmknod, Rmkdir:
		d.qid(&fc.Qid)

	case Tflush:
		fc.Oldtag = d.u16()

	case Tattach:
		fc.Fid = d.u32()
		fc.Afid = d.u32()
		fc.Uname = d.str()
		fc.Aname = d.str()
		fc.Unamenum = NOUID
		if dotu && len(d.buf) > 0 {
			fc.Unamenum = d.u32()
		}

	case Rerror:
		fc.Error = d.str()
		if dotu {
			fc.Errornum = d.u32()
		}

	case Twalk:
		fc.Fid = d.u32()
		fc.Newfid = d.u32()
		fc.Wname = make([]string, d.count(2))
		for i := range fc.Wname {
			fc.Wname[i] = d.str()
		}

	case Rwalk:
		fc.Wqid = make([]Qid, d.count(13))
		for i := range fc.Wqid {
			d.qid(&fc.Wqid[i])
		}

	case Topen:
		fc.Fid = d.u32()
		fc.Mode = d.u8()

	case Ropen, Rcreate, Rlopen, Rlcreate:
		d.qid(&fc.Qid)
		fc.Iounit = d.u32()

	case Tcreate:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.Perm = d.u32()
		fc.Mode = d.u8()
		if dotu {
			fc.Ext = d.str()
		}

	case Tread, Treaddir:
		fc.Fid = d.u32()
		fc.Offset = d.u64()
		fc.Count = d.u32()

	case Rread, Rreaddir:
		fc.Count = d.u32()
		fc.Data = d.next(int(fc.Count))

	case Twrite:
		fc.Fid = d.u32()
		fc.Offset = d.u64()
		fc.Count = d.u32()
		fc.Data = d.next(int(fc.Count))

	case Rwrite:
		fc.Count = d.u32()

	case Tclunk, Tremove, Tstat, Tstatfs, Treadlink:
		fc.Fid = d.u32()

	case Rstat:
		d.u16() // the stat's own size field follows
		d.stat(&fc.Dir, dotu)

	case Twstat:
		fc.Fid = d.u32()
		d.u16()
		d.stat(&fc.Dir, dotu)

	case Rlerror:
		fc.Errornum = d.u32()

	case Rstatfs:
		st := &fc.Statfs
		st.Type = d.u32()
		st.Bsize = d.u32()
		st.Blocks = d.u64()
		st.Bfree = d.u64()
		st.Bavail = d.u64()
		st.Files = d.u64()
		st.Ffree = d.u64()
		st.Fsid = d.u64()
		st.Namelen = d.u32()

	case Tlopen:
		fc.Fid = d.u32()
		fc.Flags = d.u32()

	case Tlcreate:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.Flags = d.u32()
		fc.Perm = d.u32()
		fc.Ngid = d.u32()

	case Tsymlink:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.Target = d.str()
		fc.Ngid = d.u32()

	case Tmknod:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.Perm = d.u32()
		fc.Major = d.u32()
		fc.Minor = d.u32()
		fc.Ngid = d.u32()

	case Trename:
		fc.Fid = d.u32()
		fc.Dfid = d.u32()
		fc.Name = d.str()

	case Rreadlink:
		fc.Target = d.str()

	case Tgetattr:
		fc.Fid = d.u32()
		fc.Mask = d.u64()

	case Rgetattr:
		a := &fc.Attr
		a.Valid = d.u64()
		d.qid(&a.Qid)
		a.Mode = d.u32()
		a.Uid = d.u32()
		a.Gid = d.u32()
		a.Nlink = d.u64()
		a.Rdev = d.u64()
		a.Size = d.u64()
		a.Blksize = d.u64()
		a.Blocks = d.u64()
		d.timespec(&a.Atime)
		d.timespec(&a.Mtime)
		d.timespec(&a.Ctime)
		d.timespec(&a.Btime)
		a.Gen = d.u64()
		a.DataVersion = d.u64()

	case Tsetattr:
		fc.Fid = d.u32()
		a := &fc.SetAttr
		a.Valid = d.u32()
		a.Mode = d.u32()
		a.Uid = d.u32()
		a.Gid = d.u32()
		a.Size = d.u64()
		d.timespec(&a.Atime)
		d.timespec(&a.Mtime)

	case Txattrwalk:
		fc.Fid = d.u32()
		fc.Newfid = d.u32()
		fc.Name = d.str()

	case Rxattrwalk:
		fc.AttrSize = d.u64()

	case Txattrcreate:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.AttrSize = d.u64()
		fc.Flags = d.u32()

	case Tfsync:
		fc.Fid = d.u32()
		// The Linux client sends datasync; older clients, npfs's
		// among them, do not.
		if len(d.buf) > 0 {
			fc.Datasync = d.u32()
		}

	case Tlock:
		fc.Fid = d.u32()
		l := &fc.Lock
		l.Type = d.u8()
		l.Flags = d.u32()
		l.Start = d.u64()
		l.Length = d.u64()
		l.ProcID = d.u32()
		l.ClientID = d.str()

	case Rlock:
		fc.LockStatus = d.u8()

	case Tgetlock, Rgetlock:
		if fc.Type == Tgetlock {
			fc.Fid = d.u32()
		}
		l := &fc.Lock
		l.Type = d.u8()
		l.Start = d.u64()
		l.Length = d.u64()
		l.ProcID = d.u32()
		l.ClientID = d.str()

	case Tlink:
		fc.Dfid = d.u32()
		fc.Fid = d.u32()
		fc.Name = d.str()

	case Tmkdir:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.Perm = d.u32()
		fc.Ngid = d.u32()

	case Trenameat:
		fc.Fid = d.u32()
		fc.Oldname = d.str()
		fc.Dfid = d.u32()
		fc.Name = d.str()

	case Tunlinkat:
		fc.Fid = d.u32()
		fc.Name = d.str()
		fc.Flags = d.u32()

	case Rflush, Rclunk, Rremove, Rwstat, Rrename, Rsetattr, Rxattrcreate,
		Rfsync, Rlink, Rrenameat, Runlinkat:
	}

	if d.failed || len(d.buf) > 0 {
		return nil, &Error{"invalid size", EINVAL}, 0
	}

	return
}
