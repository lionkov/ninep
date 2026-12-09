// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ninep

import (
	"fmt"
)

// Creates a Fcall value from the on-the-wire representation. If
// dotu is true, reads 9P2000.u messages. Returns the unpacked message,
// error and how many bytes from the buffer were used by the message.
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
	if fc.Type < Tversion || fc.Type >= Tlast {
		return nil, &Error{"invalid id", EINVAL}, 0
	}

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

	case Rauth, Rattach:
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

	case Ropen, Rcreate:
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

	case Tread:
		fc.Fid = d.u32()
		fc.Offset = d.u64()
		fc.Count = d.u32()

	case Rread:
		fc.Count = d.u32()
		fc.Data = d.next(int(fc.Count))

	case Twrite:
		fc.Fid = d.u32()
		fc.Offset = d.u64()
		fc.Count = d.u32()
		fc.Data = d.next(int(fc.Count))

	case Rwrite:
		fc.Count = d.u32()

	case Tclunk, Tremove, Tstat:
		fc.Fid = d.u32()

	case Rstat:
		d.u16() // the stat's own size field follows
		d.stat(&fc.Dir, dotu)

	case Twstat:
		fc.Fid = d.u32()
		d.u16()
		d.stat(&fc.Dir, dotu)

	case Rflush, Rclunk, Rremove, Rwstat:
	}

	if d.failed || len(d.buf) > 0 {
		return nil, &Error{"invalid size", EINVAL}, 0
	}

	return
}
