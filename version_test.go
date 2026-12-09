package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/pollenjp/cc-pages/internal/config"
)

// TestResolveVersion は版の決め方の順を確かめる: ldflags で埋めた版 → Go が build に
// 残した main module の版 → dev。
func TestResolveVersion(t *testing.T) {
	info := func(v string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Path: "github.com/pollenjp/cc-pages", Version: v}}, true
		}
	}
	noInfo := func() (*debug.BuildInfo, bool) { return nil, false }
	cases := []struct {
		name      string
		stamped   string
		buildInfo func() (*debug.BuildInfo, bool)
		want      string
	}{
		{"ldflags で埋めた tag が勝つ", "v0.1.0", info("v0.0.0-20261209083000-0123456789ab"), "v0.1.0"},
		{"go install で入れた版", "", info("v0.2.0"), "v0.2.0"},
		{"git の clone で build した版", "", info("v0.1.1-0.20261209083000-0123456789ab+dirty"), "v0.1.1-0.20261209083000-0123456789ab+dirty"},
		{"版の無い build", "", info("(devel)"), "dev"},
		{"空の版", "", info(""), "dev"},
		{"build の記録が無い", "", noInfo, "dev"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveVersion(c.stamped, c.buildInfo); got != c.want {
				t.Errorf("resolveVersion(%q) = %q, want %q", c.stamped, got, c.want)
			}
		})
	}
}

// TestCmdVersion は cc-pages version の出力の形を固定する。
//
// 入れた exe の版を確かめる側 (dotfiles の Windows の runner など) がこの 1 行を読むので、
// "cc-pages <版>" の形から変えない。
func TestCmdVersion(t *testing.T) {
	var out bytes.Buffer
	if err := cmdVersion(nil, &out); err != nil {
		t.Fatalf("cmdVersion() error = %v", err)
	}
	if want := "cc-pages " + versionString() + "\n"; out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}

	out.Reset()
	if err := cmdVersion([]string{"extra"}, &out); err == nil {
		t.Error("余分な引数が通った")
	}
	if out.Len() != 0 {
		t.Errorf("失敗したのに stdout に出力がある: %q", out.String())
	}
}

// TestRunVersionSkipsConfig は、設定ファイルが崩れていても版を出せることを確かめる。
// 版は何が入っているかを確かめる入口なので、設定の誤りで塞がない。
func TestRunVersionSkipsConfig(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	path := config.DefaultConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("addr = \"閉じていない文字列\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 前提の確かめ: 崩れた設定では、ほかのサブコマンドは設定を読む所で落ちる
	if err := run([]string{"no-such-subcommand"}); err == nil || strings.Contains(err.Error(), "不明なサブコマンド") {
		t.Fatalf("崩れた設定が読まれていない: %v", err)
	}

	for _, arg := range []string{"version", "--version", "-version"} {
		t.Run(arg, func(t *testing.T) {
			out, err := captureStdout(t, func() error { return run([]string{arg}) })
			if err != nil {
				t.Fatalf("run(%q) error = %v", arg, err)
			}
			if want := "cc-pages " + versionString() + "\n"; out != want {
				t.Errorf("stdout = %q, want %q", out, want)
			}
		})
	}
}

func TestRunListsVersionSubcommand(t *testing.T) {
	err := run(nil)
	if err == nil || !strings.Contains(err.Error(), "version") {
		t.Errorf("サブコマンド無しのエラーに version が載っていない: %v", err)
	}
}

// captureStdout は f の間だけ os.Stdout を pipe に向け、書かれたものを返す。
//
// run は書く先を引数に取らず os.Stdout に書くので、run を通す確かめにだけ使う。
func captureStdout(t *testing.T, f func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(r)
		read <- b
	}()
	orig := os.Stdout
	os.Stdout = w
	ferr := f()
	os.Stdout = orig
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	b := <-read
	_ = r.Close()
	return string(b), ferr
}
