// windows-dist は Windows の cc-pages.exe を cross build し、Release に載せる zip と .sha256 を作る。
//
//	go tool windows-dist <版> <出す先のディレクトリ>
//
// 出すもの。dotfiles の Windows の runner などが名前と形に頼るので変えない:
//
//	cc-pages-windows-amd64.zip         直下に cc-pages.exe だけ
//	cc-pages-windows-amd64.zip.sha256  `<sha256 の 16 進>  <zip の名前>` の 1 行 (sha256sum の形)
//	cc-pages-windows-arm64.zip         同じ
//	cc-pages-windows-arm64.zip.sha256  同じ
package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pollenjp/cc-pages/scripts/internal/releaseutil"
)

const usageText = "usage: windows-dist <版> <出す先のディレクトリ>"

var (
	// -ldflags に空白や引用符を混ぜない (tag の v0.1.0・v0.1.0-rc.1 と、dev-<commit> が通る)
	versionRe   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]*$`)
	targetArchs = []string{"amd64", "arm64"}
)

func main() {
	if err := run(os.Args[1:], "", os.Stdout, os.Stderr); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "windows-dist: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, repoRoot string, stdout, stderr io.Writer) error {
	if len(args) != 2 || args[0] == "" || args[1] == "" {
		return errors.New(usageText)
	}
	version, distDir := args[0], args[1]

	if !versionRe.MatchString(version) {
		return fmt.Errorf("版に使えない文字がある: %s", version)
	}

	if repoRoot == "" {
		var err error
		repoRoot, err = releaseutil.FindRepoRoot("")
		if err != nil {
			return err
		}
	}

	absDist, err := filepath.Abs(distDir)
	if err != nil {
		return fmt.Errorf("出力先ディレクトリの解決に失敗: %w", err)
	}

	epoch, err := resolveEpoch(repoRoot, os.Getenv("SOURCE_DATE_EPOCH"))
	if err != nil {
		return err
	}

	workDir, err := os.MkdirTemp("", "windows-dist-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	// 先に両方の exe を build してから zip を出す。出す先が作業ツリーの中 (release.yml の dist) だと、
	// 先に出した zip が git の追跡の外のファイルになり、後の build の build 情報に
	// vcs.modified=true (版に +dirty) が残るため。
	builtExes := make(map[string]string, len(targetArchs))
	for _, arch := range targetArchs {
		archDir := filepath.Join(workDir, arch)
		if err := os.MkdirAll(archDir, 0o755); err != nil {
			return err
		}
		exePath := filepath.Join(archDir, releaseutil.ExeName)
		if err := buildWindowsExe(repoRoot, version, arch, exePath, stderr); err != nil {
			return err
		}
		builtExes[arch] = exePath
	}

	if err := os.MkdirAll(absDist, 0o755); err != nil {
		return err
	}

	modTime := time.Unix(epoch, 0).UTC()
	for _, arch := range targetArchs {
		name := fmt.Sprintf("cc-pages-windows-%s.zip", arch)
		zipPath := filepath.Join(absDist, name)
		if err := writeDeterministicZip(zipPath, builtExes[arch], releaseutil.ExeName, modTime); err != nil {
			return err
		}

		digest, err := releaseutil.FileSHA256(zipPath)
		if err != nil {
			return err
		}
		shaPath := zipPath + ".sha256"
		if err := os.WriteFile(shaPath, []byte(releaseutil.FormatSHA256Line(digest, name)), 0o644); err != nil {
			return err
		}
	}

	return listDir(absDist, stdout)
}

func resolveEpoch(repoRoot, envVal string) (int64, error) {
	if envVal != "" {
		v, err := strconv.ParseInt(strings.TrimSpace(envVal), 10, 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("SOURCE_DATE_EPOCH が不正: %q", envVal)
		}
		return v, nil
	}
	cmd := exec.Command("git", "-C", repoRoot, "log", "-1", "--format=%ct")
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("git log から commit 時刻を取得できない: %w", err)
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("commit 時刻の解釈に失敗: %q", strings.TrimSpace(string(out)))
	}
	return v, nil
}

func buildWindowsExe(repoRoot, version, arch, outPath string, stderr io.Writer) error {
	cmd := exec.Command(
		"go", "build",
		"-trimpath",
		"-ldflags", fmt.Sprintf("-s -w -X main.version=%s", version),
		"-o", outPath,
		".",
	)
	cmd.Dir = repoRoot
	cmd.Env = releaseutil.ReplaceEnv(os.Environ(), nil, map[string]string{
		"CGO_ENABLED": "0",
		"GOOS":        "windows",
		"GOARCH":      arch,
	})
	cmd.Stdout = stderr
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("windows/%s の build に失敗: %w", arch, err)
	}
	return nil
}

func writeDeterministicZip(zipPath, srcPath, entryName string, modTime time.Time) (retErr error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	dst, err := os.OpenFile(zipPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := dst.Close(); cerr != nil && retErr == nil {
			retErr = cerr
		}
	}()

	zw := zip.NewWriter(dst)
	defer func() {
		if cerr := zw.Close(); cerr != nil && retErr == nil {
			retErr = cerr
		}
	}()

	fh := &zip.FileHeader{
		Name:     entryName,
		Method:   zip.Deflate,
		Modified: modTime.UTC(),
	}
	// OS 差異による属性の揺れを無くし、再現性を保つ。
	fh.SetMode(0o755)

	w, err := zw.CreateHeader(fh)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, src)
	return err
}

func listDir(dir string, out io.Writer) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(out, "%s %10d %s\n", fi.Mode(), fi.Size(), e.Name()); err != nil {
			return err
		}
	}
	return nil
}
