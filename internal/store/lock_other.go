//go:build !linux && !darwin && !windows

package store

import "time"

// lockFile は linux・darwin・windows 以外では lock しない。
//
// cc-pages を使うのは linux (WSL を含む)・macOS・Windows で、ほかの OS では build が
// 通ることだけを保つ。この OS で同じ会話に cc-pages link が同時に来ると、片方の書き込みが
// 消えうる。
func lockFile(path string, timeout time.Duration) (func(), error) {
	return func() {}, nil
}
