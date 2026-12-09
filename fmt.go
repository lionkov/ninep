// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import "fmt"

func permToString(perm uint32) string {
	ret := ""

	if perm&DMDIR != 0 {
		ret += "d"
	}

	if perm&DMAPPEND != 0 {
		ret += "a"
	}

	if perm&DMAUTH != 0 {
		ret += "A"
	}

	if perm&DMEXCL != 0 {
		ret += "l"
	}

	if perm&DMTMP != 0 {
		ret += "t"
	}

	if perm&DMDEVICE != 0 {
		ret += "D"
	}

	if perm&DMSOCKET != 0 {
		ret += "S"
	}

	if perm&DMNAMEDPIPE != 0 {
		ret += "P"
	}

	if perm&DMSYMLINK != 0 {
		ret += "L"
	}

	ret += fmt.Sprintf("%o", perm&0777)
	return ret
}

func (qid *Qid) String() string {
	b := ""
	if qid.Type&QTDIR != 0 {
		b += "d"
	}
	if qid.Type&QTAPPEND != 0 {
		b += "a"
	}
	if qid.Type&QTAUTH != 0 {
		b += "A"
	}
	if qid.Type&QTEXCL != 0 {
		b += "l"
	}
	if qid.Type&QTTMP != 0 {
		b += "t"
	}
	if qid.Type&QTSYMLINK != 0 {
		b += "L"
	}

	return fmt.Sprintf("(%x %x '%s')", qid.Path, qid.Version, b)
}

func (d *Dir) String() string {
	ret := fmt.Sprintf("'%s' '%s' '%s' '%s' q ", d.Name, d.Uid, d.Gid, d.Muid)
	ret += d.Qid.String() + " m " + permToString(d.Mode)
	ret += fmt.Sprintf(" at %d mt %d l %d t %d d %d", d.Atime, d.Mtime,
		d.Length, d.Type, d.Dev)

	/* dotu ? */
	ret += " ext " + d.Ext

	return ret
}

func (fc *Fcall) String() string {
	ret := ""

	switch fc.Type {
	default:
		ret = fmt.Sprintf("invalid call: %d", fc.Type)
	case Tversion:
		ret = fmt.Sprintf("Tversion tag %d msize %d version '%s'", fc.Tag, fc.Msize, fc.Version)
	case Rversion:
		ret = fmt.Sprintf("Rversion tag %d msize %d version '%s'", fc.Tag, fc.Msize, fc.Version)
	case Tauth:
		ret = fmt.Sprintf("Tauth tag %d afid %d uname '%s' nuname %d aname '%s'",
			fc.Tag, fc.Afid, fc.Uname, fc.Unamenum, fc.Aname)
	case Rauth:
		ret = fmt.Sprintf("Rauth tag %d aqid %v", fc.Tag, &fc.Qid)
	case Rattach:
		ret = fmt.Sprintf("Rattach tag %d aqid %v", fc.Tag, &fc.Qid)
	case Tattach:
		ret = fmt.Sprintf("Tattach tag %d fid %d afid %d uname '%s' nuname %d aname '%s'",
			fc.Tag, fc.Fid, fc.Afid, fc.Uname, fc.Unamenum, fc.Aname)
	case Tflush:
		ret = fmt.Sprintf("Tflush tag %d oldtag %d", fc.Tag, fc.Oldtag)
	case Rerror:
		ret = fmt.Sprintf("Rerror tag %d ename '%s' ecode %d", fc.Tag, fc.Error, fc.Errornum)
	case Twalk:
		ret = fmt.Sprintf("Twalk tag %d fid %d newfid %d ", fc.Tag, fc.Fid, fc.Newfid)
		for i := 0; i < len(fc.Wname); i++ {
			ret += fmt.Sprintf("%d:'%s' ", i, fc.Wname[i])
		}
	case Rwalk:
		ret = fmt.Sprintf("Rwalk tag %d ", fc.Tag)
		for i := 0; i < len(fc.Wqid); i++ {
			ret += fmt.Sprintf("%v ", &fc.Wqid[i])
		}
	case Topen:
		ret = fmt.Sprintf("Topen tag %d fid %d mode %x", fc.Tag, fc.Fid, fc.Mode)
	case Ropen:
		ret = fmt.Sprintf("Ropen tag %d qid %v iounit %d", fc.Tag, &fc.Qid, fc.Iounit)
	case Rcreate:
		ret = fmt.Sprintf("Rcreate tag %d qid %v iounit %d", fc.Tag, &fc.Qid, fc.Iounit)
	case Tcreate:
		ret = fmt.Sprintf("Tcreate tag %d fid %d name '%s' perm ", fc.Tag, fc.Fid, fc.Name)
		ret += permToString(fc.Perm)
		ret += fmt.Sprintf(" mode %x ", fc.Mode)
	case Tread:
		ret = fmt.Sprintf("Tread tag %d fid %d offset %d count %d", fc.Tag, fc.Fid, fc.Offset, fc.Count)
	case Rread:
		ret = fmt.Sprintf("Rread tag %d count %d", fc.Tag, fc.Count)
	case Twrite:
		ret = fmt.Sprintf("Twrite tag %d fid %d offset %d count %d", fc.Tag, fc.Fid, fc.Offset, fc.Count)
	case Rwrite:
		ret = fmt.Sprintf("Rwrite tag %d count %d", fc.Tag, fc.Count)
	case Tclunk:
		ret = fmt.Sprintf("Tclunk tag %d fid %d", fc.Tag, fc.Fid)
	case Rclunk:
		ret = fmt.Sprintf("Rclunk tag %d", fc.Tag)
	case Tremove:
		ret = fmt.Sprintf("Tremove tag %d fid %d", fc.Tag, fc.Fid)
	case Tstat:
		ret = fmt.Sprintf("Tstat tag %d fid %d", fc.Tag, fc.Fid)
	case Rstat:
		ret = fmt.Sprintf("Rstat tag %d st (%v)", fc.Tag, &fc.Dir)
	case Twstat:
		ret = fmt.Sprintf("Twstat tag %d fid %d st (%v)", fc.Tag, fc.Fid, &fc.Dir)
	case Rflush:
		ret = fmt.Sprintf("Rflush tag %d", fc.Tag)
	case Rremove:
		ret = fmt.Sprintf("Rremove tag %d", fc.Tag)
	case Rwstat:
		ret = fmt.Sprintf("Rwstat tag %d", fc.Tag)

	/* 9P2000.L */
	case Rlerror:
		ret = fmt.Sprintf("Rlerror tag %d ecode %d", fc.Tag, fc.Errornum)
	case Tstatfs:
		ret = fmt.Sprintf("Tstatfs tag %d fid %d", fc.Tag, fc.Fid)
	case Rstatfs:
		st := &fc.Statfs
		ret = fmt.Sprintf("Rstatfs tag %d type %#x bsize %d blocks %d bfree %d bavail %d files %d ffree %d fsid %#x namelen %d",
			fc.Tag, st.Type, st.Bsize, st.Blocks, st.Bfree, st.Bavail, st.Files, st.Ffree, st.Fsid, st.Namelen)
	case Tlopen:
		ret = fmt.Sprintf("Tlopen tag %d fid %d flags %#o", fc.Tag, fc.Fid, fc.Flags)
	case Rlopen:
		ret = fmt.Sprintf("Rlopen tag %d qid %v iounit %d", fc.Tag, &fc.Qid, fc.Iounit)
	case Tlcreate:
		ret = fmt.Sprintf("Tlcreate tag %d fid %d name '%s' flags %#o mode %#o gid %d",
			fc.Tag, fc.Fid, fc.Name, fc.Flags, fc.Perm, fc.Ngid)
	case Rlcreate:
		ret = fmt.Sprintf("Rlcreate tag %d qid %v iounit %d", fc.Tag, &fc.Qid, fc.Iounit)
	case Tsymlink:
		ret = fmt.Sprintf("Tsymlink tag %d fid %d name '%s' target '%s' gid %d",
			fc.Tag, fc.Fid, fc.Name, fc.Target, fc.Ngid)
	case Rsymlink:
		ret = fmt.Sprintf("Rsymlink tag %d qid %v", fc.Tag, &fc.Qid)
	case Tmknod:
		ret = fmt.Sprintf("Tmknod tag %d fid %d name '%s' mode %#o major %d minor %d gid %d",
			fc.Tag, fc.Fid, fc.Name, fc.Perm, fc.Major, fc.Minor, fc.Ngid)
	case Rmknod:
		ret = fmt.Sprintf("Rmknod tag %d qid %v", fc.Tag, &fc.Qid)
	case Trename:
		ret = fmt.Sprintf("Trename tag %d fid %d dfid %d name '%s'", fc.Tag, fc.Fid, fc.Dfid, fc.Name)
	case Rrename:
		ret = fmt.Sprintf("Rrename tag %d", fc.Tag)
	case Treadlink:
		ret = fmt.Sprintf("Treadlink tag %d fid %d", fc.Tag, fc.Fid)
	case Rreadlink:
		ret = fmt.Sprintf("Rreadlink tag %d target '%s'", fc.Tag, fc.Target)
	case Tgetattr:
		ret = fmt.Sprintf("Tgetattr tag %d fid %d mask %#x", fc.Tag, fc.Fid, fc.Mask)
	case Rgetattr:
		a := &fc.Attr
		ret = fmt.Sprintf("Rgetattr tag %d valid %#x qid %v mode %#o uid %d gid %d nlink %d rdev %d size %d blksize %d blocks %d atime %d.%09d mtime %d.%09d ctime %d.%09d btime %d.%09d gen %d dataversion %d",
			fc.Tag, a.Valid, &a.Qid, a.Mode, a.Uid, a.Gid, a.Nlink, a.Rdev, a.Size, a.Blksize, a.Blocks,
			a.Atime.Sec, a.Atime.Nsec, a.Mtime.Sec, a.Mtime.Nsec, a.Ctime.Sec, a.Ctime.Nsec,
			a.Btime.Sec, a.Btime.Nsec, a.Gen, a.DataVersion)
	case Tsetattr:
		a := &fc.SetAttr
		ret = fmt.Sprintf("Tsetattr tag %d fid %d valid %#x mode %#o uid %d gid %d size %d atime %d.%09d mtime %d.%09d",
			fc.Tag, fc.Fid, a.Valid, a.Mode, a.Uid, a.Gid, a.Size,
			a.Atime.Sec, a.Atime.Nsec, a.Mtime.Sec, a.Mtime.Nsec)
	case Rsetattr:
		ret = fmt.Sprintf("Rsetattr tag %d", fc.Tag)
	case Txattrwalk:
		ret = fmt.Sprintf("Txattrwalk tag %d fid %d newfid %d name '%s'", fc.Tag, fc.Fid, fc.Newfid, fc.Name)
	case Rxattrwalk:
		ret = fmt.Sprintf("Rxattrwalk tag %d size %d", fc.Tag, fc.AttrSize)
	case Txattrcreate:
		ret = fmt.Sprintf("Txattrcreate tag %d fid %d name '%s' size %d flags %d",
			fc.Tag, fc.Fid, fc.Name, fc.AttrSize, fc.Flags)
	case Rxattrcreate:
		ret = fmt.Sprintf("Rxattrcreate tag %d", fc.Tag)
	case Treaddir:
		ret = fmt.Sprintf("Treaddir tag %d fid %d offset %d count %d", fc.Tag, fc.Fid, fc.Offset, fc.Count)
	case Rreaddir:
		ret = fmt.Sprintf("Rreaddir tag %d count %d", fc.Tag, fc.Count)
	case Tfsync:
		ret = fmt.Sprintf("Tfsync tag %d fid %d datasync %d", fc.Tag, fc.Fid, fc.Datasync)
	case Rfsync:
		ret = fmt.Sprintf("Rfsync tag %d", fc.Tag)
	case Tlock:
		l := &fc.Lock
		ret = fmt.Sprintf("Tlock tag %d fid %d type %d flags %d start %d length %d procid %d clientid '%s'",
			fc.Tag, fc.Fid, l.Type, l.Flags, l.Start, l.Length, l.ProcID, l.ClientID)
	case Rlock:
		ret = fmt.Sprintf("Rlock tag %d status %d", fc.Tag, fc.LockStatus)
	case Tgetlock:
		l := &fc.Lock
		ret = fmt.Sprintf("Tgetlock tag %d fid %d type %d start %d length %d procid %d clientid '%s'",
			fc.Tag, fc.Fid, l.Type, l.Start, l.Length, l.ProcID, l.ClientID)
	case Rgetlock:
		l := &fc.Lock
		ret = fmt.Sprintf("Rgetlock tag %d type %d start %d length %d procid %d clientid '%s'",
			fc.Tag, l.Type, l.Start, l.Length, l.ProcID, l.ClientID)
	case Tlink:
		ret = fmt.Sprintf("Tlink tag %d dfid %d fid %d name '%s'", fc.Tag, fc.Dfid, fc.Fid, fc.Name)
	case Rlink:
		ret = fmt.Sprintf("Rlink tag %d", fc.Tag)
	case Tmkdir:
		ret = fmt.Sprintf("Tmkdir tag %d fid %d name '%s' mode %#o gid %d", fc.Tag, fc.Fid, fc.Name, fc.Perm, fc.Ngid)
	case Rmkdir:
		ret = fmt.Sprintf("Rmkdir tag %d qid %v", fc.Tag, &fc.Qid)
	case Trenameat:
		ret = fmt.Sprintf("Trenameat tag %d olddirfid %d oldname '%s' newdirfid %d newname '%s'",
			fc.Tag, fc.Fid, fc.Oldname, fc.Dfid, fc.Name)
	case Rrenameat:
		ret = fmt.Sprintf("Rrenameat tag %d", fc.Tag)
	case Tunlinkat:
		ret = fmt.Sprintf("Tunlinkat tag %d fid %d name '%s' flags %#x", fc.Tag, fc.Fid, fc.Name, fc.Flags)
	case Runlinkat:
		ret = fmt.Sprintf("Runlinkat tag %d", fc.Tag)
	}

	return ret
}
