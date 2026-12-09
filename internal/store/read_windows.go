//go:build windows

package store

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// readFile は os.ReadFile と同じく path を読む。
//
// Windows では、ほかの誰かがこのファイルを rename で置き換えている一瞬に当たると、開くのを
// ERROR_SHARING_VIOLATION や ERROR_ACCESS_DENIED で断られることがある (Go の
// cmd/internal/robustio の ReadFile と同じ見立て)。置き換えはすぐ終わるので、rename と
// 同じく renameRetryTimeout まで、少しずつ間を空けて試し直す。
func readFile(path string) ([]byte, error) {
	deadline := time.Now().Add(renameRetryTimeout)
	wait := time.Millisecond
	for {
		b, err := os.ReadFile(path)
		if err == nil || !readMayRetry(err) || time.Now().Add(wait).After(deadline) {
			return b, err
		}
		time.Sleep(wait)
		if wait < 100*time.Millisecond {
			wait *= 2
		}
	}
}

// readMayRetry は、待てば通りうる読みのエラーかを返す。
//
// rename (renameMayRetry) と違い、ERROR_FILE_NOT_FOUND は試し直さない。本当に無いことも
// あり、待つぶん遅くなるため (robustio の ReadFile と同じ)。
func readMayRetry(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	return errno == syscall.ERROR_ACCESS_DENIED || errno == errorSharingViolation
}
