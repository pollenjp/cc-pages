//go:build !windows

package store

import "os"

// readFile は os.ReadFile と同じく path を読む。
//
// Windows 以外では、置き換え (rename) の最中に読んでも、前のファイルか新しいファイルの
// どちらかを読める。試し直すのは Windows だけ (read_windows.go)。
func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
