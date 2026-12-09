package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// unixPerms は、テストを流している OS のファイルが Unix の権限ビットを持つか。
//
// Windows には Unix の権限ビットが無く、Go は書けるファイルを 0o666、ディレクトリを 0o777 と
// 返す (映るのは読み取り専用の属性だけ)。0o600・0o700 で作ったかは、そこでは確かめられない。
var unixPerms = runtime.GOOS != "windows"

// checkPerm は path の権限ビットが want かを確かめる。Windows では確かめない (unixPerms)。
func checkPerm(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !unixPerms {
		return
	}
	if got := fi.Mode().Perm(); got != want {
		t.Errorf("%s のパーミッション = %o, want %o", filepath.Base(path), got, want)
	}
}
