//go:build windows

package store

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// renameRetryTimeout は renameFile が rename を試し直す上限。
const renameRetryTimeout = 2 * time.Second

// errorSharingViolation は ERROR_SHARING_VIOLATION。syscall に定数が無いので置く。
const errorSharingViolation syscall.Errno = 32

// renameFile は os.Rename と同じく oldpath を newpath に移し、newpath があれば置き換える。
//
// Windows の os.Rename (MoveFileEx) は、置き換え先をほかの誰かが開いている間は
// ERROR_ACCESS_DENIED などで断る。Go の os.Open は FILE_SHARE_DELETE を付けずに開くので、
// serve の走査が links.json や session.json を読んでいる一瞬に当たると、cc-pages link や
// new の書き込みが落ちる。ウイルス対策が書いたばかりのファイルを覗いている間も同じ。
// どれもすぐ閉じるので、少しずつ間を空けて renameRetryTimeout まで試し直す。
// 試し直すエラーは Go の cmd/internal/robustio の rename と同じ。
func renameFile(oldpath, newpath string) error {
	deadline := time.Now().Add(renameRetryTimeout)
	wait := time.Millisecond
	for {
		err := os.Rename(oldpath, newpath)
		if err == nil || !renameMayRetry(err) || time.Now().Add(wait).After(deadline) {
			return err
		}
		time.Sleep(wait)
		if wait < 100*time.Millisecond {
			wait *= 2
		}
	}
}

// renameMayRetry は、待てば通りうる rename のエラーかを返す。
func renameMayRetry(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	switch errno {
	case syscall.ERROR_ACCESS_DENIED, syscall.ERROR_FILE_NOT_FOUND, errorSharingViolation:
		return true
	}
	return false
}
