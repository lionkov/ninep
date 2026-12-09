# Known bugs

Defects known in ninep and not yet fixed. Remove an entry in the commit
that fixes it.

## Protocol (package ninep)

### A string longer than 65535 bytes makes a corrupt message

`pstr` writes the string's length as `uint16(len(s))` and then copies
every byte, and the Pack functions size the message for every byte. A
longer string gets a length prefix that disagrees with its contents, and
the receiver misreads the rest of the message. The Pack functions should
refuse such a string.

## Server (package srv)

### Tversion does not free the connection's fids

A Tversion starts a new session: the protocol requires the server to
abort the requests in progress and free every fid. `Srv.version` marks
the requests flushed but leaves `Conn.Fidpool` as it was, so the old
session's fids stay valid in the new one.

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

### Every connection allocates eight times the server's msize

`Conn.recv` allocates a buffer of `8 * Msize` before the client has
negotiated anything; at the default msize that is 8 MiB per connection,
whatever msize the client then asks for. A client can hold that much
server memory per connection it opens, and short connections are slow:
`TestAttach` in `clnt`, which mounts 1024 times, takes about 80 seconds.
`Clnt.recv` sizes its buffer the same way.

## File tree server (srv.Fsrv)

### Walk never checks execute permission on directories

`Fsrv.Walk` tests `wqids[i].Type` before it sets `wqids[i]`, so the test
always sees a zero type and the `DMEXEC` check is skipped.

### Clunk can respond twice

When the file's `FClunkOp` fails, `Fsrv.Clunk` responds with the error
and then calls `RespondRclunk`. The second call is not sent, but it
packs `req.Rc` again while the connection's sender may be writing it.

## Unix file server (srv/ufs)

### Symlinks lead out of the tree

ufs resolves paths with the host's system calls, which follow symlinks:
a symlink in the tree whose target lies outside it gives clients the
target. Attach names, walks and renames cannot climb above the attached
tree, but containing symlinks needs `os.Root`, whose `Rename`,
`Symlink`, `Link`, `Readlink` and `Chmod` arrived in Go 1.25.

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
