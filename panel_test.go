package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pollenjp/cc-pages/internal/config"
	"github.com/pollenjp/cc-pages/internal/store"
)

// runPanel は cmdPanel を stdin を渡して打ち、stdout と stderr を返す。
func runPanel(t *testing.T, cfg config.Config, stdin string, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := cmdPanel(cfg, args, strings.NewReader(stdin), &out, &errOut)
	return out.String(), errOut.String(), err
}

// lastLine は出力の最後の行を返す。
func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestPanelFileWritesAndPrintsURL(t *testing.T) {
	cfg := statusCfg(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "r1.svg"), []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	pj := filepath.Join(dir, "panel.json")
	if err := os.WriteFile(pj, []byte(`{"title": "見本", "sections": [{"type": "image", "src": "r1.svg"}, {"type": "image", "src": "nope.svg"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runPanel(t, cfg, "", "--session", "409bfd08-aaaa", "--file", pj)
	if err != nil {
		t.Fatalf("cmdPanel() error = %v (stderr: %s)", err, errOut)
	}
	if want := cfg.BaseURL() + "/s/409bfd08-aaaa/"; lastLine(out) != want {
		t.Errorf("stdout の最後の行 = %q, want %q", lastLine(out), want)
	}
	if !strings.Contains(errOut, "nope.svg") {
		t.Errorf("写せない図を stderr に出していない: %q", errOut)
	}
	sessionPath := filepath.Join(cfg.Root, "sessions", onlySessionDir(t, cfg.Root))
	p, err := store.ReadPanel(sessionPath)
	if err != nil || p["title"] != "見本" {
		t.Fatalf("panel.json = %v, %v", p, err)
	}
	src := p["sections"].([]any)[0].(map[string]any)["src"].(string)
	if !strings.HasPrefix(src, "panel-media/") {
		t.Errorf("図を panel.json のディレクトリから写していない: %q", src)
	}
}

func TestPanelStdinUsesBaseDir(t *testing.T) {
	cfg := statusCfg(t)
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "a.svg"), []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := `{"sections": [{"type": "image", "src": "a.svg"}]}`
	_, errOut, err := runPanel(t, cfg, in, "--session", "409bfd08-aaaa", "--stdin", "--base-dir", base)
	if err != nil || errOut != "" {
		t.Fatalf("cmdPanel() error = %v (stderr: %s)", err, errOut)
	}
	// --base-dir が無ければ cwd が基準
	t.Chdir(base)
	if _, errOut, err := runPanel(t, cfg, in, "--session", "409bfd08-aaaa", "--stdin"); err != nil || errOut != "" {
		t.Fatalf("cwd を基準にしていない: err = %v (stderr: %s)", err, errOut)
	}
}

func TestPanelBadJSONFailsWithoutOutput(t *testing.T) {
	cfg := statusCfg(t)
	out, _, err := runPanel(t, cfg, `{"title": `, "--session", "409bfd08-aaaa", "--stdin")
	if err == nil {
		t.Fatal("読めない JSON が通った")
	}
	if out != "" {
		t.Errorf("失敗したのに stdout に出した: %q", out)
	}
	if _, err := os.Stat(filepath.Join(cfg.Root, "sessions")); !os.IsNotExist(err) {
		t.Errorf("読めない JSON でディスクに触った: %v", err)
	}
}

func TestPanelClear(t *testing.T) {
	cfg := statusCfg(t)
	if _, _, err := runPanel(t, cfg, `{"title": "x"}`, "--session", "409bfd08-aaaa", "--stdin"); err != nil {
		t.Fatal(err)
	}
	out, _, err := runPanel(t, cfg, "", "--session", "409bfd08-aaaa", "--clear")
	if err != nil {
		t.Fatal(err)
	}
	if want := cfg.BaseURL() + "/s/409bfd08-aaaa/"; lastLine(out) != want {
		t.Errorf("stdout = %q", out)
	}
	if _, err := os.Stat(filepath.Join(cfg.Root, "sessions", onlySessionDir(t, cfg.Root), store.PanelFileName)); !os.IsNotExist(err) {
		t.Errorf("panel.json が残っている: %v", err)
	}
}

func TestPanelFlagErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"session 無し":       {"--stdin"},
		"悪い session":       {"--session", "../x", "--stdin"},
		"入力無し":             {"--session", "409bfd08-aaaa"},
		"file と stdin":     {"--session", "409bfd08-aaaa", "--stdin", "--file", "x.json"},
		"clear と stdin":    {"--session", "409bfd08-aaaa", "--stdin", "--clear"},
		"clear と base-dir": {"--session", "409bfd08-aaaa", "--clear", "--base-dir", "."},
		"余分な引数":            {"--session", "409bfd08-aaaa", "--stdin", "x"},
		"無いファイル":           {"--session", "409bfd08-aaaa", "--file", "no-such-panel.json"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := statusCfg(t)
			out, _, err := runPanel(t, cfg, "{}", args...)
			if err == nil {
				t.Error("通った")
			}
			if out != "" {
				t.Errorf("stdout = %q", out)
			}
		})
	}
}

func TestPanelNotifiesServe(t *testing.T) {
	got := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	cfg := config.Config{Addr: srv.Listener.Addr().String(), Root: t.TempDir()}
	if _, errOut, err := runPanel(t, cfg, `{"title": "x"}`, "--session", "409bfd08-aaaa", "--stdin"); err != nil {
		t.Fatalf("cmdPanel() error = %v (stderr: %s)", err, errOut)
	}
	select {
	case v := <-got:
		if want := "POST /_/touch/" + onlySessionDir(t, cfg.Root); v != want {
			t.Errorf("知らせ = %q, want %q", v, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve に知らせていない")
	}
}

func TestPanelFlagsFillInput(t *testing.T) {
	var a panelArgs
	err := panelFlags(&a).Parse([]string{"--session", "s", "--file", "f", "--stdin", "--base-dir", "b", "--clear"})
	if err != nil {
		t.Fatal(err)
	}
	if a != (panelArgs{SessionID: "s", File: "f", Stdin: true, BaseDir: "b", Clear: true}) {
		t.Errorf("a = %+v", a)
	}
}
