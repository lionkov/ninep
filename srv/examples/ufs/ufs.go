// Copyright 2009 The Ninep Authors.  All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"flag"
	"log"

	"github.com/lionkov/ninep/srv/ufs"
)

var (
	debug       = flag.Int("d", 0, "print debug messages")
	addr        = flag.String("addr", ":5640", "network address")
	user        = flag.String("user", "", "user name")
	dotl        = flag.Bool("dotl", true, "serve 9P2000.L to clients that ask for it")
	passthrough = flag.Bool("passthrough", false, "keep owners and modes in the host's files, not in extended attributes")
)

func main() {
	flag.Parse()
	ufs := ufs.New()
	ufs.Dotu = true
	ufs.Dotl = *dotl
	ufs.Passthrough = *passthrough
	ufs.Id = "ufs"
	ufs.Debuglevel = *debug
	ufs.Start(ufs)
	if *user != "" {
		u := ufs.Upool.Uname2User(*user)
		if u == nil {
			log.Printf("Warning: Adding %v failed", *user)
		}
	}

	err := ufs.StartNetListener("tcp", *addr)
	if err != nil {
		log.Println(err)
	}
}
