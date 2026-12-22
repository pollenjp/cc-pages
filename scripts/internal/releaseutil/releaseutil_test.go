package releaseutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindRepoRoot(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(tmp, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := FindRepoRoot(nested)
	if err != nil {
		t.Fatalf("FindRepoRoot() error = %v", err)
	}
	if got != tmp {
		t.Errorf("FindRepoRoot() = %q, want %q", got, tmp)
	}
}

func TestSHA256FormatAndParse(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "sample.bin")
	if err := os.WriteFile(p, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	digest, err := FileSHA256(p)
	if err != nil {
		t.Fatalf("FileSHA256() error = %v", err)
	}
	const wantDigest = "a948904f2f0f479b8f8197694b30184b0d2ed1c1cd2a1ec0fb85d299a192a447"
	if digest != wantDigest {
		t.Fatalf("FileSHA256() = %q, want %q", digest, wantDigest)
	}

	line := FormatSHA256Line(digest, "cc-pages-windows-amd64.zip")
	gotDigest, gotName, ok := ParseSHA256Line(line)
	if !ok {
		t.Fatalf("ParseSHA256Line(%q) ok = false", line)
	}
	if gotDigest != wantDigest || gotName != "cc-pages-windows-amd64.zip" {
		t.Errorf("ParseSHA256Line() = (%q, %q), want (%q, %q)", gotDigest, gotName, wantDigest, "cc-pages-windows-amd64.zip")
	}
}

func TestParseSHA256LineRejectsInvalid(t *testing.T) {
	validHex := strings.Repeat("a", 64)
	cases := []struct {
		name string
		in   string
	}{
		{"空", ""},
		{"末尾改行なし", validHex + "  file.zip"},
		{"CRLF", validHex + "  file.zip\r\n"},
		{"大文字 hex", strings.Repeat("A", 64) + "  file.zip\n"},
		{"スペース 1 つ", validHex + " file.zip\n"},
		{"2 行", validHex + "  a.zip\n" + validHex + "  b.zip\n"},
		{"hex が短い", strings.Repeat("a", 63) + "  file.zip\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, ok := ParseSHA256Line(tc.in); ok {
				t.Errorf("ParseSHA256Line(%q) = ok, want false", tc.in)
			}
		})
	}
}

func TestReplaceEnvCaseInsensitive(t *testing.T) {
	base := []string{"PATH=/usr/bin", "UserProfile=/old", "CC_PAGES_ADDR=127.0.0.1:9999", "KEEP=1"}
	got := ReplaceEnv(base, []string{"CC_PAGES_ADDR", "CC_PAGES_ROOT"}, map[string]string{
		"USERPROFILE": "/new",
		"HOME":        "/new",
	})

	kv := make(map[string]string)
	for _, e := range got {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			t.Fatalf("unexpected env entry: %q", e)
		}
		if _, dup := kv[strings.ToUpper(k)]; dup {
			t.Errorf("duplicate env key: %q", k)
		}
		kv[strings.ToUpper(k)] = v
	}
	if kv["USERPROFILE"] != "/new" || kv["HOME"] != "/new" || kv["KEEP"] != "1" {
		t.Errorf("unexpected env map: %v", kv)
	}
	if _, exists := kv["CC_PAGES_ADDR"]; exists {
		t.Errorf("CC_PAGES_ADDR should be dropped: %v", kv)
	}
}
