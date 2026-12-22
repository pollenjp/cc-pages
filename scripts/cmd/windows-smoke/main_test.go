package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pollenjp/cc-pages/scripts/internal/releaseutil"
)

func TestLocalURL(t *testing.T) {
	if got := localURL("http://localhost:7788/p/abc/"); got != "http://127.0.0.1:7788/p/abc/" {
		t.Errorf("localURL() = %q", got)
	}
	if got := localURL("http://127.0.0.1:7788/p/abc/"); got != "http://127.0.0.1:7788/p/abc/" {
		t.Errorf("localURL() = %q", got)
	}
	if got := localURL("https://example.com/a"); got != "https://example.com/a" {
		t.Errorf("localURL() = %q", got)
	}
}

func TestOutputLines(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"cc-pages v0.1.0\n", []string{"cc-pages v0.1.0"}},
		{"cc-pages v0.1.0\r\n", []string{"cc-pages v0.1.0"}},
		{"line1\r\nline2\r\n", []string{"line1", "line2"}},
		{"", nil},
		{"\n", nil},
	}
	for _, tc := range cases {
		got := outputLines(tc.in)
		if len(got) != len(tc.want) {
			t.Errorf("outputLines(%q) = %q, want %q", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("outputLines(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestRunFlagValidation(t *testing.T) {
	cases := [][]string{
		nil,
		{"--zip", "a.zip"},
		{"--version", "v0.1.0"},
		{"--zip", "a.zip", "--version", "v0.1.0", "--port", "0"},
		{"--zip", "a.zip", "--version", "v0.1.0", "--port", "70000"},
		{"--zip", "a.zip", "--version", "v0.1.0", "extra"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if err := run(args, &stdout, &stderr); err == nil {
			t.Errorf("run(%q) error = nil, want error", args)
		}
	}
}

func createTestZip(t *testing.T, zipPath string, files map[string][]byte) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeValidSHA(t *testing.T, zipPath string) {
	t.Helper()
	digest, err := releaseutil.FileSHA256(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	line := releaseutil.FormatSHA256Line(digest, filepath.Base(zipPath))
	if err := os.WriteFile(zipPath+".sha256", []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVerifySHA256AndZipStructureErrors(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "cc-pages-windows-amd64.zip")
	createTestZip(t, zipPath, map[string][]byte{releaseutil.ExeName: []byte("dummy")})

	// .sha256 が無い
	if err := verifySHA256(zipPath, filepath.Base(zipPath)); err == nil {
		t.Fatal("missing .sha256 should fail")
	}

	// 書式不正
	if err := os.WriteFile(zipPath+".sha256", []byte("not a sha line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifySHA256(zipPath, filepath.Base(zipPath)); err == nil || !strings.Contains(err.Error(), "1 行でない") {
		t.Fatalf("bad format err = %v", err)
	}

	// ファイル名不一致
	digest, err := releaseutil.FileSHA256(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath+".sha256", []byte(releaseutil.FormatSHA256Line(digest, "other.zip")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifySHA256(zipPath, filepath.Base(zipPath)); err == nil || !strings.Contains(err.Error(), "名前が") {
		t.Fatalf("name mismatch err = %v", err)
	}

	// ハッシュ不一致
	wrongHash := strings.Repeat("0", 64)
	if wrongHash == digest {
		wrongHash = strings.Repeat("1", 64)
	}
	if err := os.WriteFile(zipPath+".sha256", []byte(releaseutil.FormatSHA256Line(wrongHash, filepath.Base(zipPath))), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifySHA256(zipPath, filepath.Base(zipPath)); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("hash mismatch err = %v", err)
	}

	// 正常な .sha256
	writeValidSHA(t, zipPath)
	if err := verifySHA256(zipPath, filepath.Base(zipPath)); err != nil {
		t.Fatalf("valid .sha256 error = %v", err)
	}
	if err := verifyZipStructure(zipPath, filepath.Base(zipPath)); err != nil {
		t.Fatalf("valid zip structure error = %v", err)
	}

	// 余分なファイル入りの zip
	extraZip := filepath.Join(tmp, "extra.zip")
	createTestZip(t, extraZip, map[string][]byte{
		releaseutil.ExeName: []byte("a"),
		"README.md":         []byte("b"),
	})
	if err := verifyZipStructure(extraZip, "extra.zip"); err == nil {
		t.Fatal("extra entry zip should fail")
	}

	// サブディレクトリ入りの zip
	nestedZip := filepath.Join(tmp, "nested.zip")
	createTestZip(t, nestedZip, map[string][]byte{
		"bin/" + releaseutil.ExeName: []byte("a"),
	})
	if err := verifyZipStructure(nestedZip, "nested.zip"); err == nil {
		t.Fatal("nested entry zip should fail")
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestRunEndToEndWithNativeBinaryZip(t *testing.T) {
	root, err := releaseutil.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	const ver = "v0.99.0-smoke"
	builtBin := filepath.Join(tmp, "cc-pages-native")
	buildCmd := exec.Command("go", "build", "-ldflags", "-X main.version="+ver, "-o", builtBin, ".")
	buildCmd.Dir = root
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	zipPath := filepath.Join(tmp, "cc-pages-test.zip")
	zipFile, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zipFile)
	w, err := zw.Create(releaseutil.ExeName)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(builtBin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(w, src); err != nil {
		t.Fatal(err)
	}
	_ = src.Close()
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipFile.Close(); err != nil {
		t.Fatal(err)
	}
	writeValidSHA(t, zipPath)

	port := freeTCPPort(t)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"--zip", zipPath, "--version", ver, "--port", strconv.Itoa(port)}, &stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v\nstderr:\n%s", err, stderr.String())
	}
	wantOut := "ok: cc-pages-test.zip (" + ver + ")\n"
	if stdout.String() != wantOut {
		t.Errorf("stdout = %q, want %q", stdout.String(), wantOut)
	}

	// 版不一致ではエラーになる
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"--zip", zipPath, "--version", "v0.0.0-wrong", "--port", strconv.Itoa(port)}, &stdout, &stderr); err == nil {
		t.Fatal("version mismatch should fail")
	}
}
