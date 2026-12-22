package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pollenjp/cc-pages/scripts/internal/releaseutil"
)

func TestVersionValidation(t *testing.T) {
	valid := []string{"v0.1.0", "v0.1.0-rc.1", "dev-0123456789abcdef", "v1.2.3+build.4"}
	for _, v := range valid {
		if !versionRe.MatchString(v) {
			t.Errorf("version %q should be valid", v)
		}
	}

	invalid := []string{"", "-v0.1.0", "v0.1.0 bad", `v0.1.0"x`, "v0.1.0;rm", "v0.1.0/1"}
	for _, v := range invalid {
		if versionRe.MatchString(v) {
			t.Errorf("version %q should be invalid", v)
		}
	}
}

func TestRunArgumentErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"引数なし", nil},
		{"引数 1 つ", []string{"v0.1.0"}},
		{"引数 3 つ", []string{"v0.1.0", "dist", "extra"}},
		{"版が空", []string{"", "dist"}},
		{"版に空白", []string{"v0.1.0 bad", "dist"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := run(tc.args, "", &stdout, &stderr); err == nil {
				t.Fatalf("run(%q) error = nil, want error", tc.args)
			}
		})
	}
}

func TestResolveEpoch(t *testing.T) {
	got, err := resolveEpoch("", "1700000000")
	if err != nil || got != 1700000000 {
		t.Fatalf("resolveEpoch(env) = (%d, %v), want (1700000000, nil)", got, err)
	}
	if _, err := resolveEpoch("", "not-a-number"); err == nil {
		t.Fatal("resolveEpoch(invalid) = nil, want error")
	}
	if _, err := resolveEpoch("", "-1"); err == nil {
		t.Fatal("resolveEpoch(negative) = nil, want error")
	}

	root, err := releaseutil.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	commitEpoch, err := resolveEpoch(root, "")
	if err != nil || commitEpoch <= 0 {
		t.Fatalf("resolveEpoch(git) = (%d, %v), want > 0", commitEpoch, err)
	}
}

func TestWriteDeterministicZip(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "cc-pages.exe")
	payload := []byte("fake windows binary content for deterministic zip test")
	if err := os.WriteFile(src, payload, 0o755); err != nil {
		t.Fatal(err)
	}

	fixedTime := time.Unix(1766000000, 0).UTC()
	zip1 := filepath.Join(tmp, "a.zip")
	zip2 := filepath.Join(tmp, "b.zip")
	if err := writeDeterministicZip(zip1, src, releaseutil.ExeName, fixedTime); err != nil {
		t.Fatal(err)
	}
	if err := writeDeterministicZip(zip2, src, releaseutil.ExeName, fixedTime); err != nil {
		t.Fatal(err)
	}

	b1, err := os.ReadFile(zip1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(zip2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("同じ入力から作った 2 つの zip が一致しない")
	}

	zr, err := zip.OpenReader(zip1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != 1 || zr.File[0].Name != releaseutil.ExeName {
		t.Fatalf("entries = %d (%v), want single %s", len(zr.File), zr.File, releaseutil.ExeName)
	}
	if !zr.File[0].Modified.Equal(fixedTime) {
		t.Errorf("Modified = %v, want %v", zr.File[0].Modified, fixedTime)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	gotPayload, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Errorf("payload mismatch")
	}
}

func TestRunProducesReproducibleDist(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1766000000")

	dist1 := filepath.Join(t.TempDir(), "dist1")
	dist2 := filepath.Join(t.TempDir(), "dist2")

	var out1, err1 bytes.Buffer
	if err := run([]string{"v0.99.0-test", dist1}, "", &out1, &err1); err != nil {
		t.Fatalf("1st run() error = %v\nstderr:\n%s", err, err1.String())
	}

	var out2, err2 bytes.Buffer
	if err := run([]string{"v0.99.0-test", dist2}, "", &out2, &err2); err != nil {
		t.Fatalf("2nd run() error = %v\nstderr:\n%s", err, err2.String())
	}

	wantFiles := []string{
		"cc-pages-windows-amd64.zip",
		"cc-pages-windows-amd64.zip.sha256",
		"cc-pages-windows-arm64.zip",
		"cc-pages-windows-arm64.zip.sha256",
	}
	entries, err := os.ReadDir(dist1)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(wantFiles) {
		t.Fatalf("got %d files, want %d", len(entries), len(wantFiles))
	}

	for _, name := range wantFiles {
		b1, err := os.ReadFile(filepath.Join(dist1, name))
		if err != nil {
			t.Fatal(err)
		}
		b2, err := os.ReadFile(filepath.Join(dist2, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b1, b2) {
			t.Errorf("%s が 2 回の実行で一致しない (再現性が壊れている)", name)
		}
		if strings.HasSuffix(name, ".zip") {
			shaBytes, err := os.ReadFile(filepath.Join(dist1, name+".sha256"))
			if err != nil {
				t.Fatal(err)
			}
			wantHash, gotName, ok := releaseutil.ParseSHA256Line(string(shaBytes))
			if !ok || gotName != name {
				t.Fatalf("invalid .sha256 for %s: %q", name, string(shaBytes))
			}
			actualHash, err := releaseutil.FileSHA256(filepath.Join(dist1, name))
			if err != nil {
				t.Fatal(err)
			}
			if actualHash != wantHash {
				t.Errorf("%s hash mismatch: got %s, want %s", name, actualHash, wantHash)
			}

			zr, err := zip.OpenReader(filepath.Join(dist1, name))
			if err != nil {
				t.Fatal(err)
			}
			if len(zr.File) != 1 || zr.File[0].Name != releaseutil.ExeName {
				_ = zr.Close()
				t.Fatalf("%s zip entries unexpected", name)
			}
			_ = zr.Close()
		}
	}
}
