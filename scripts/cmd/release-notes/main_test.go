package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleChangelog = `# 変更履歴

## 0.2.0 — 2026-12-18

- **機能 A。** 説明 A。

- **機能 B。** 説明 B。


## 0.1.1 — 2026-12-09
   	
## 0.1.0 — 2026-12-09

- **最初の版。**
`

func TestBuildNotes(t *testing.T) {
	t.Run("tag 省略で先頭の節を出す", func(t *testing.T) {
		got, err := buildNotes(sampleChangelog, "")
		if err != nil {
			t.Fatalf("buildNotes() error = %v", err)
		}
		want := "## 変わったこと\n\n- **機能 A。** 説明 A。\n\n- **機能 B。** 説明 B。\n\n" + assetSection
		if got != want {
			t.Errorf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("通常 tag", func(t *testing.T) {
		got, err := buildNotes(sampleChangelog, "v0.1.0")
		if err != nil {
			t.Fatalf("buildNotes() error = %v", err)
		}
		want := "## 変わったこと\n\n- **最初の版。**\n\n" + assetSection
		if got != want {
			t.Errorf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("pre-release tag でも本体の節を出す", func(t *testing.T) {
		got, err := buildNotes(sampleChangelog, "v0.2.0-rc.1")
		if err != nil {
			t.Fatalf("buildNotes() error = %v", err)
		}
		if !strings.Contains(got, "機能 A。") {
			t.Errorf("got = %q, want 機能 A。", got)
		}
	})

	t.Run("CRLF でも LF と同じ出力になる", func(t *testing.T) {
		crlf := strings.ReplaceAll(sampleChangelog, "\n", "\r\n")
		gotLF, err := buildNotes(sampleChangelog, "v0.2.0")
		if err != nil {
			t.Fatal(err)
		}
		gotCRLF, err := buildNotes(crlf, "v0.2.0")
		if err != nil {
			t.Fatal(err)
		}
		if gotCRLF != gotLF {
			t.Errorf("CRLF 出力が一致しない:\ngot:  %q\nwant: %q", gotCRLF, gotLF)
		}
	})
}

func TestBuildNotesErrors(t *testing.T) {
	cases := []struct {
		name      string
		changelog string
		tag       string
		wantSub   string
	}{
		{"v 無し tag", sampleChangelog, "0.2.0", "形でない"},
		{"桁不足 tag", sampleChangelog, "v0.2", "形でない"},
		{"空白入り tag", sampleChangelog, "v0.2.0 bad", "形でない"},
		{"存在しない版", sampleChangelog, "v9.9.9", "節が無いか、空"},
		{"空の節", sampleChangelog, "v0.1.1", "節が無いか、空"},
		{"先頭見出しが版でない", "# log\n\n## Unreleased\n\n- x\n", "", "いちばん上の節の見出し"},
		{"見出しが無い", "# log\n\nno headings\n", "", "版: ''"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := buildNotes(tc.changelog, tc.tag)
			if err == nil {
				t.Fatalf("error = nil, want error (got %q)", got)
			}
			if got != "" {
				t.Errorf("エラー時に本文が返った: %q", got)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestRunWithChangelogFlagAndErrorWritesNoStdout(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "CHANGELOG.md")
	if err := os.WriteFile(p, []byte(sampleChangelog), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"--changelog", p, "v0.1.0"}, &stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if !strings.Contains(stdout.String(), "最初の版。") || !strings.Contains(stdout.String(), "## asset") {
		t.Errorf("stdout = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"--changelog", p, "bad-tag"}, &stdout, &stderr); err == nil {
		t.Fatal("run(bad-tag) error = nil, want error")
	}
	if stdout.Len() != 0 {
		t.Errorf("エラー時に stdout へ書かれた: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"--changelog", p, "v0.1.0", "extra"}, &stdout, &stderr); err == nil {
		t.Fatal("run(extra) error = nil, want error")
	}
}

func TestRunAgainstRepoChangelog(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run(nil, &stdout, &stderr); err != nil {
		t.Fatalf("run(nil) error = %v", err)
	}
	if !strings.HasPrefix(stdout.String(), "## 変わったこと\n\n") {
		t.Errorf("stdout header mismatch: %q", stdout.String())
	}
	if !strings.HasSuffix(stdout.String(), assetSection) {
		t.Errorf("stdout asset section mismatch: %q", stdout.String())
	}
}
