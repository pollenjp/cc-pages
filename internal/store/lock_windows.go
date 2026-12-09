//go:build windows

package store

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
	"unsafe"
)

// LockFileEx・UnlockFileEx は標準の syscall に無いので、kernel32.dll から引く。
// kernel32.dll は syscall が system DLL として登録している名前なので、NewLazyDLL でも
// System32 からだけ読む (syscall.LoadDLL)。
var (
	modkernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modkernel32.NewProc("LockFileEx")
	procUnlockFileEx = modkernel32.NewProc("UnlockFileEx")
)

const (
	// LockFileEx の flags。syscall に定数が無いので置く。
	lockfileFailImmediately = 0x00000001 // LOCKFILE_FAIL_IMMEDIATELY: 取れなければ待たずに返る
	lockfileExclusiveLock   = 0x00000002 // LOCKFILE_EXCLUSIVE_LOCK

	// errorLockViolation は ERROR_LOCK_VIOLATION。ほかの handle が握っていて取れなかった。
	errorLockViolation syscall.Errno = 33

	// lockBytes は lock する範囲の長さ (下位と上位の 32 bit)。Go の cmd/go の lockedfile と
	// 同じく、先頭から取れる長さの全部を lock する。lock と unlock は同じ範囲を渡す。
	lockBytes = ^uint32(0)
)

// lockFile は path を LockFileEx で排他に lock し、外す関数を返す。
//
// 形は flock 版 (lock_flock.go) と同じ。待ち方はすぐ失敗する lock
// (LOCKFILE_FAIL_IMMEDIATELY) を短い間隔で試し直す形にして、timeout で諦める。握った
// process が落ちれば OS が外す。
//
// Windows の lock は handle ごとに効く。同じ process の中でも、別に開いた handle どうしは
// 互いを締め出す (flock と同じ)。lock は強制で、握っている間はほかの handle から範囲を
// 読み書きできないが、lock のファイルは空のまま誰も読み書きしない。links.json・
// session.json には lock を掛けないので、serve の走査はいつでも読める (その読み手と
// 書き込みがぶつかったときのために、rename の試し直し (rename_windows.go) は残す)。
func lockFile(path string, timeout time.Duration) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	h := syscall.Handle(f.Fd())
	deadline := time.Now().Add(timeout)
	for {
		err := lockFileEx(h, lockfileExclusiveLock|lockfileFailImmediately)
		if err == nil {
			return func() {
				// 閉じれば OS が外すが、外れるまでに間が空きうる (LockFileEx の文書)
				// ので、先に外す。
				_ = unlockFileEx(h)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, errorLockViolation) {
			_ = f.Close()
			return nil, fmt.Errorf("%s を lock できない: %w", path, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("%s の lock が %v のあいだ取れない", path, timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// lockFileEx は h の lockBytes の範囲を LockFileEx で lock する。
//
// h は同期の handle (os.OpenFile は FILE_FLAG_OVERLAPPED を付けずに開く) なので、
// LockFileEx は取れたか断られたかが決まってから返る。Overlapped は範囲の始まり (0) を
// 渡すためだけに使う。
func lockFileEx(h syscall.Handle, flags uint32) error {
	if err := procLockFileEx.Find(); err != nil {
		return err
	}
	ol := new(syscall.Overlapped)
	r1, _, e1 := syscall.SyscallN(procLockFileEx.Addr(),
		uintptr(h), uintptr(flags), 0, uintptr(lockBytes), uintptr(lockBytes), uintptr(unsafe.Pointer(ol)))
	if r1 == 0 {
		return lastError(e1)
	}
	return nil
}

// unlockFileEx は lockFileEx で lock した範囲を外す。
func unlockFileEx(h syscall.Handle) error {
	if err := procUnlockFileEx.Find(); err != nil {
		return err
	}
	ol := new(syscall.Overlapped)
	r1, _, e1 := syscall.SyscallN(procUnlockFileEx.Addr(),
		uintptr(h), 0, uintptr(lockBytes), uintptr(lockBytes), uintptr(unsafe.Pointer(ol)))
	if r1 == 0 {
		return lastError(e1)
	}
	return nil
}

// lastError は失敗した呼び出しの GetLastError を error にする。0 は EINVAL にする
// (golang.org/x/sys/windows の生成コードと同じ)。
func lastError(e syscall.Errno) error {
	if e == 0 {
		return syscall.EINVAL
	}
	return e
}
