// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clnt

import "github.com/lionkov/ninep"

// Clunks a fid. Returns nil if successful. The fid is gone either way.
func (clnt *Clnt) Clunk(fid *Fid) (err error) {
	if fid.walked {
		tc := clnt.NewFcall()
		if err = ninep.PackTclunk(tc, fid.Fid); err != nil {
			return err
		}

		_, err = clnt.Rpc(tc)
	}

	clnt.fidpool.putId(fid.Fid)
	fid.walked = false
	fid.Fid = ninep.NOFID
	return err
}

// Closes a file. Returns nil if successful.
func (file *File) Close() error {
	// Should we cancel all pending requests for the File
	clnt := file.fid.Clnt
	err := clnt.Clunk(file.fid)
	if file.dirfid != nil {
		clnt.Clunk(file.dirfid)
	}
	return err
}
