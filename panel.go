package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/pollenjp/cc-pages/internal/config"
	"github.com/pollenjp/cc-pages/internal/store"
)

// panelArgs は cc-pages panel の flag。
type panelArgs struct {
	SessionID string
	File      string
	Stdin     bool
	BaseDir   string
	Clear     bool
}

// panelFlags は panel の FlagSet を作り、各 flag を a のフィールドに結びつける。
// cmdPanel から出してある理由は newFlags と同じ (skill_test.go が同じ定義で確かめる)。
func panelFlags(a *panelArgs) *flag.FlagSet {
	fs := flag.NewFlagSet("panel", flag.ContinueOnError)
	fs.StringVar(&a.SessionID, "session", "", "セッション ID (CLAUDE_CODE_SESSION_ID)")
	fs.StringVar(&a.File, "file", "", "panel.json のパス")
	fs.BoolVar(&a.Stdin, "stdin", false, "panel.json を標準入力から読む")
	fs.StringVar(&a.BaseDir, "base-dir", "", "図のパスの基準のディレクトリ (既定は --file のディレクトリ、--stdin では cwd)")
	fs.BoolVar(&a.Clear, "clear", false, "panel を消す")
	return fs
}

// cmdPanel は会話の panel を全置換で書き (--clear なら消し)、会話のトップの URL
// (/s/<session_id>/) を stdout の最後の行に出す。
//
// panel.json の形は herdr-app の mod pjp-hub-panel と同じ。cc-pages は読むだけで、
// 会話のトップページの頭に描く。JSON が読めなければ何も書かずに失敗にする (前の
// panel を残す)。写せない図は理由を stderr に出し、panel は書く (終了コード 0)。
// 書いたら serve に知らせ、その会話だけを読み直させる (開いたタブが読み直す)。
func cmdPanel(cfg config.Config, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var a panelArgs
	fs := panelFlags(&a)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("余分な引数がある: %q", fs.Args())
	}
	if a.SessionID == "" {
		return errors.New("--session が要る")
	}
	if err := store.ValidateSessionID(a.SessionID); err != nil {
		return err
	}
	n := 0
	for _, on := range []bool{a.File != "", a.Stdin, a.Clear} {
		if on {
			n++
		}
	}
	if n != 1 {
		return errors.New("--file・--stdin・--clear のどれか 1 つが要る")
	}
	if a.Clear && a.BaseDir != "" {
		return errors.New("--base-dir は --file か --stdin と一緒に使う")
	}

	now := time.Now()
	warn := func(s string) { _, _ = fmt.Fprintln(stderr, "cc-pages panel:", s) }
	var res store.PanelResult
	if a.Clear {
		var err error
		if res, err = store.ClearPanel(cfg.Root, cfg.BaseURL(), now, a.SessionID); err != nil {
			return err
		}
	} else {
		data, base, err := readPanelInput(a, stdin)
		if err != nil {
			return err
		}
		res, err = store.WritePanel(cfg.Root, cfg.BaseURL(), now, store.PanelInput{
			SessionID: a.SessionID, Data: data, BaseDir: base,
		}, warn)
		if err != nil {
			return err
		}
	}
	if res.Changed {
		store.NotifySession(cfg.BaseURL(), res.Dir)
	}
	_, err := fmt.Fprintln(stdout, res.URL)
	return err
}

// readPanelInput は panel.json の中身と、図のパスの基準のディレクトリを返す。
func readPanelInput(a panelArgs, stdin io.Reader) ([]byte, string, error) {
	var (
		data []byte
		base = a.BaseDir
		err  error
	)
	if a.Stdin {
		data, err = io.ReadAll(io.LimitReader(stdin, store.MaxPanelBytes+1))
		if err != nil {
			return nil, "", err
		}
		if base == "" {
			if base, err = os.Getwd(); err != nil {
				return nil, "", err
			}
		}
	} else {
		fi, err := os.Stat(a.File)
		if err != nil {
			return nil, "", fmt.Errorf("panel.json を読めない: %w", err)
		}
		if fi.Size() > store.MaxPanelBytes {
			return nil, "", fmt.Errorf("panel の JSON が大きすぎる (%d バイトまで)", store.MaxPanelBytes)
		}
		if data, err = os.ReadFile(a.File); err != nil {
			return nil, "", fmt.Errorf("panel.json を読めない: %w", err)
		}
		if base == "" {
			base = filepath.Dir(a.File)
		}
	}
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	return data, base, nil
}
