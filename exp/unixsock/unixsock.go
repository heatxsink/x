//go:build darwin || freebsd || linux || netbsd || openbsd

// Package unixsock listens on a Unix socket that only the current user can
// reach and that only one process can own at a time. It is meant for a
// per-user daemon that a command-line client talks to.
package unixsock

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

var (
	// ErrAlreadyRunning means another process owns the socket.
	ErrAlreadyRunning = errors.New("already running")
	// ErrPathTooLong means the path does not fit in a socket address.
	ErrPathTooLong = errors.New("socket path too long")
	// ErrNotSocket means something other than a socket is at the path. It
	// is left untouched.
	ErrNotSocket = errors.New("exists and is not a socket")
	// ErrDirAccessible means other users can access the socket's directory.
	ErrDirAccessible = errors.New("socket directory is accessible by other users")
)

const (
	lockSuffix  = ".lock"
	dialTimeout = time.Second
)

// MaxPath returns the longest socket path this platform accepts, in bytes.
// The kernel reports a longer one only as "invalid argument".
func MaxPath() int {
	if runtime.GOOS == "linux" {
		return 107 // sun_path is 108 bytes including the terminating NUL.
	}
	return 103 // 104 on macOS and the BSDs.
}

// Listen listens on the Unix socket at path. It creates the socket's
// directory with mode 0700, refuses a directory other users can access, and
// sets the socket to 0600. A socket file left behind by a dead process is
// removed.
//
// Listen holds an exclusive lock on path+".lock" until the listener is
// closed. The kernel releases it if the process dies, so a crash never
// leaves it held. If another process holds the lock, or the socket still
// accepts connections, the error matches ErrAlreadyRunning. Every error
// about the path is a *fs.PathError.
//
// http.Server.Shutdown closes its listeners first, which releases the lock
// while handlers are still draining. A daemon that owns some other exclusive
// resource must release that before closing the listener.
func Listen(ctx context.Context, path string) (net.Listener, error) {
	if len(path) > MaxPath() {
		return nil, pathError(path, ErrPathTooLong)
	}
	if err := prepareDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	// The lock makes check, remove and listen atomic across processes.
	// Without it, two starting together could both judge the socket stale,
	// and the loser would unlink the winner's live socket.
	lock, err := lockFile(path)
	if err != nil {
		return nil, err
	}
	ln, err := listen(ctx, path)
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	return &listener{Listener: ln, lock: lock}, nil
}

// listener releases the lock only after the socket has been closed and
// removed, so the next process never races the teardown.
type listener struct {
	net.Listener
	lock *os.File
	once sync.Once
	err  error
}

// Close closes and removes the socket, then releases the lock. Later calls
// return the first call's result.
func (l *listener) Close() error {
	l.once.Do(func() { l.err = errors.Join(l.Listener.Close(), l.lock.Close()) })
	return l.err
}

func pathError(path string, err error) error {
	return &fs.PathError{Op: "listen", Path: path, Err: err}
}

func prepareDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("unixsock: creating socket directory: %w", err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("unixsock: checking socket directory: %w", err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return pathError(dir, ErrDirAccessible)
	}
	return nil
}

func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path+lockSuffix, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // G304: the caller chooses the socket path.
	if err != nil {
		return nil, fmt.Errorf("unixsock: opening lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // G115: a file descriptor fits in int.
		if errors.Is(err, syscall.EWOULDBLOCK) {
			err = ErrAlreadyRunning
		}
		return nil, errors.Join(pathError(path, err), f.Close())
	}
	return f, nil
}

func listen(ctx context.Context, path string) (net.Listener, error) {
	if err := removeStale(ctx, path); err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("unixsock: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("unixsock: restricting socket: %w", err), ln.Close())
	}
	return ln, nil
}

// removeStale removes the socket at path if nothing is listening on it.
func removeStale(ctx context.Context, path string) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("unixsock: checking existing socket: %w", err)
	}
	if fi.Mode().Type() != fs.ModeSocket {
		return pathError(path, ErrNotSocket)
	}
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "unix", path)
	if err == nil {
		return errors.Join(pathError(path, ErrAlreadyRunning), conn.Close())
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("unixsock: checking existing socket: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("unixsock: removing stale socket: %w", err)
	}
	return nil
}
