//go:build windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestUnlockFileExReleases は、LockFileEx が握られた範囲を ERROR_LOCK_VIOLATION で断ることと、
// 閉じる前に UnlockFileEx で外せることを確かめる。
//
// lockFile は ERROR_LOCK_VIOLATION のときだけ試し直す。lockFile が返す関数は unlockFileEx の
// 誤りを捨てて閉じ、閉じれば OS も外すので、lockFile のテストだけでは unlockFileEx が効いて
// いるかが分からない。
func TestUnlockFileExReleases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	open := func() syscall.Handle {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return syscall.Handle(f.Fd())
	}
	a, b := open(), open()
	const flags = lockfileExclusiveLock | lockfileFailImmediately

	if err := lockFileEx(a, flags); err != nil {
		t.Fatalf("lockFileEx(a) error = %v", err)
	}
	if err := lockFileEx(b, flags); !errors.Is(err, errorLockViolation) {
		t.Fatalf("a が握っている間の lockFileEx(b) error = %v, want ERROR_LOCK_VIOLATION", err)
	}
	if err := unlockFileEx(a); err != nil {
		t.Fatalf("unlockFileEx(a) error = %v", err)
	}
	// a を閉じる前でも、外したので b が取れる
	if err := lockFileEx(b, flags); err != nil {
		t.Fatalf("a を外した後の lockFileEx(b) error = %v", err)
	}
	if err := unlockFileEx(b); err != nil {
		t.Fatalf("unlockFileEx(b) error = %v", err)
	}
}
