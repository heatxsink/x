//go:build darwin || freebsd || linux || netbsd || openbsd

package unixsock

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// socketPath returns a path in a new short directory. t.TempDir can exceed
// the socket path limit.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "usock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "app", "daemon.sock")
}

func mustListen(t *testing.T, path string) net.Listener {
	t.Helper()
	ln, err := Listen(t.Context(), path)
	if err != nil {
		t.Fatalf("Listen = %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func TestListenServesPrivately(t *testing.T) {
	path := socketPath(t)
	ln := mustListen(t, path)
	for p, want := range map[string]fs.FileMode{filepath.Dir(path): 0o700, path: 0o600, path + lockSuffix: 0o600} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("mode of %s = %#o, want %#o", filepath.Base(p), got, want)
		}
	}

	accepted := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			err = conn.Close()
		}
		accepted <- err
	}()
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "unix", path)
	if err != nil {
		t.Fatalf("dial = %v", err)
	}
	_ = conn.Close()
	if err := <-accepted; err != nil {
		t.Errorf("accept = %v", err)
	}
}

func TestListenRefusesSecondInstance(t *testing.T) {
	path := socketPath(t)
	first := mustListen(t, path)

	_, err := Listen(t.Context(), path)
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("second Listen = %v, want ErrAlreadyRunning", err)
	}
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Path != path {
		t.Errorf("second Listen = %v, want a *fs.PathError naming the socket", err)
	}

	// The lock holds even if the socket file is gone.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(t.Context(), path); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("Listen while locked = %v, want ErrAlreadyRunning", err)
	}
	_ = first.Close()
	mustListen(t, path)
}

// A server that does not take the lock is still detected by dialing it.
func TestListenRefusesLiveSocketWithoutLock(t *testing.T) {
	path := socketPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var lc net.ListenConfig
	other, err := lc.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	if _, err := Listen(t.Context(), path); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("Listen = %v, want ErrAlreadyRunning", err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("live socket was removed: %v", err)
	}
}

func TestListenRemovesStaleSocket(t *testing.T) {
	path := socketPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var lc net.ListenConfig
	old, err := lc.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ul, ok := old.(*net.UnixListener)
	if !ok {
		t.Fatalf("listener is %T", old)
	}
	ul.SetUnlinkOnClose(false)
	if err := ul.Close(); err != nil {
		t.Fatal(err)
	}
	mustListen(t, path)
}

func TestCloseIsIdempotentAndCleansUp(t *testing.T) {
	path := socketPath(t)
	ln := mustListen(t, path)
	for range 2 {
		if err := ln.Close(); err != nil {
			t.Errorf("Close = %v, want nil", err)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("socket after Close: %v, want not exist", err)
	}
}

func TestListenOneWinner(t *testing.T) {
	path := socketPath(t)
	const n = 16
	lns, errs := make([]net.Listener, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { lns[i], errs[i] = Listen(context.Background(), path) })
	}
	wg.Wait()
	winners := 0
	for i := range n {
		if errs[i] == nil {
			winners++
			t.Cleanup(func() { _ = lns[i].Close() })
		} else if !errors.Is(errs[i], ErrAlreadyRunning) {
			t.Errorf("loser got %v, want ErrAlreadyRunning", errs[i])
		}
	}
	if winners != 1 {
		t.Errorf("%d listeners won, want 1", winners)
	}
}

func TestListenRefuses(t *testing.T) {
	t.Run("regular file", func(t *testing.T) {
		path := socketPath(t)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("keep me"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Listen(t.Context(), path); !errors.Is(err, ErrNotSocket) {
			t.Errorf("Listen = %v, want ErrNotSocket", err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != "keep me" {
			t.Errorf("file was touched: %q, %v", b, err)
		}
		// The failed attempt must not keep the lock.
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		mustListen(t, path)
	})
	t.Run("long path", func(t *testing.T) {
		dir := filepath.Dir(filepath.Dir(socketPath(t)))
		path := filepath.Join(dir, strings.Repeat("a", MaxPath()-len(dir)))
		if _, err := Listen(t.Context(), path); !errors.Is(err, ErrPathTooLong) {
			t.Errorf("Listen(%d bytes) = %v, want ErrPathTooLong", len(path), err)
		}
		mustListen(t, path[:MaxPath()])
	})
	t.Run("shared directory", func(t *testing.T) {
		path := socketPath(t)
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o750); err != nil { //nolint:gosec // G302: deliberately group-accessible.
			t.Fatal(err)
		}
		if _, err := Listen(t.Context(), path); !errors.Is(err, ErrDirAccessible) {
			t.Errorf("Listen = %v, want ErrDirAccessible", err)
		}
	})
}
