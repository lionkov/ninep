# Known bugs

Defects known in ninep and not yet fixed. Remove an entry in the commit
that fixes it.

## Protocol (package ninep)

### A malformed message makes the decoder panic

`Unpack` (`unpack.go`) and `gstat` (`p9.go`) read fields with `gint*`
and `gstr`, which do not check the buffer's length. A Twalk that
declares two names and carries one, or an Rwalk that declares three qids
and carries none, panics with a slice-bounds error. The server calls
`Unpack` in `Conn.recv` with no recover, so one packet from a client
stops the server process; a server can stop a client the same way.

### A truncated Twstat is accepted

`Unpack` discards the error `gstat` returns for Twstat, and accepts a stat
whose strings run past its end. The fields that follow keep their zero
values instead of the "no change" values (all ones): a 9P2000.u Twstat
whose muid overruns arrives with `Uidnum` and `Gidnum` 0, which
`srv/ufs` passes to chown.

## Server (package srv)

### Tversion is required once per server, not once per connection

`Srv.Versioned` is shared by all connections, and `Req.Process` checks
it. Once any connection has sent Tversion, every other connection can
send requests without one.

### Tversion answers any version string with "9P2000"

`Srv.version` replies "9P2000" to every string it does not recognise. A
version string that does not begin with "9P2000" should get "unknown".

### Tattach with an unknown afid continues after its error

`Srv.attach` responds with `Eunknownfid` when the afid does not exist,
then goes on to call `AuthCheck` and the server's `Attach` with a nil
`Afid`.

### A flushed request is still processed

`Req.process` responds to a request that was flushed before it started,
then calls `Process` on it anyway. The operation runs and its side
effects happen, although the client was told the request was cancelled.

### Wrapped errnos are reported as EIO

`Req.RespondError` takes the errno from a `*ninep.Error` only. Any other
error becomes EIO, even one that wraps a `syscall.Errno`, such as the
`*os.PathError` that the `os` package returns.

## File tree server (srv.Fsrv)

### Walk never checks execute permission on directories

`Fsrv.Walk` tests `wqids[i].Type` before it sets `wqids[i]`, so the test
always sees a zero type and the `DMEXEC` check is skipped.

### Clunk can respond twice

When the file's `FClunkOp` fails, `Fsrv.Clunk` responds with the error
and then calls `RespondRclunk`. The second call is not sent, but it
packs `req.Rc` again while the connection's sender may be writing it.

## Unix file server (srv/ufs)

### Clients can reach files outside Root

`Ufs.Attach` joins `aname` to `Root` with `path.Join`, which resolves
`..` upwards, and `Ufs.Walk` appends names without rejecting `..` at the
root or names that contain `/`. Symlinks also lead out of the tree;
containing them needs `os.Root`, whose `Rename`, `Symlink`, `Link`,
`Readlink` and `Chmod` arrived in Go 1.25.

### Every client acts with the server's identity

ufs performs every operation as the server process, whatever user
attached. Files a client creates belong to the server's user, and the
host's permission checks are the server's, not the client's.

### 9P2000.u stat panics on a file whose owner is unknown

`Dir.dotu` calls `Name` on the result of `Upool.Uid2User`, which is nil
when the uid has no account (as `ninep.OsUsers` returns for any uid
without a passwd entry). Stat or a directory read that reaches such a
file panics.

### Creating special files is broken

In `Ufs.Create`, the `DMNAMEDPIPE` case has an empty body (Go cases do
not fall through), so creating a named pipe fails with ENOENT from the
later open. The `DMLINK` case declares a new `e` that shadows the outer
one, so its errors are lost. For devices, `Dir.dotu` splits `Rdev` as
`major<<24 | minor`, which is Darwin's layout, not Linux's.

## Tests and tooling

### go vet fails

`go vet ./...` reports `ninep.Error` literals with unkeyed fields
throughout the code, and `Fatalf` called from goroutines other than the
test's in `clnt/clnt_test.go`; such a failure does not stop the test.
