//go:build !windows

package store

import "os"

// renameFile は os.Rename と同じく oldpath を newpath に移し、newpath があれば置き換える。
//
// Windows 以外の rename は、置き換え先を誰かが開いていても通る (開いていた側は前の
// ファイルを読み続ける)。試し直すのは Windows だけ (rename_windows.go)。
func renameFile(oldpath, newpath string) error {
	return os.Rename(oldpath, newpath)
}
