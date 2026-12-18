package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const panelSession = "5e55a0ff-bbbb-cccc"

var panelNow = time.Date(2026, 12, 18, 15, 20, 0, 0, time.UTC)

// writeMedia は dir/name に中身 body のファイルを書き、そのパスを返す。
func writeMedia(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func collectWarn() (func(string), *[]string) {
	var got []string
	return func(s string) { got = append(got, s) }, &got
}

func TestParsePanelRejects(t *testing.T) {
	for _, in := range []string{``, `{bad`, `[1, 2]`, `"text"`, `{} {}`, `{"a": 1} x`} {
		if _, err := ParsePanel([]byte(in)); err == nil {
			t.Errorf("ParsePanel(%q) が通った", in)
		}
	}
	m, err := ParsePanel([]byte(`{"version": 1, "sections": [], "x": 1.50}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["sections"].([]any); !ok {
		t.Errorf("sections = %#v", m["sections"])
	}
}

func TestWritePanelBadJSONTouchesNothing(t *testing.T) {
	root := t.TempDir()
	warn, _ := collectWarn()
	_, err := WritePanel(root, "http://localhost:7777", panelNow, PanelInput{SessionID: panelSession, Data: []byte(`{"title": `)}, warn)
	if err == nil {
		t.Fatal("読めない JSON が通った")
	}
	if _, err := os.Stat(filepath.Join(root, "sessions")); !os.IsNotExist(err) {
		t.Errorf("読めない JSON でディスクに触った: %v", err)
	}
}

func TestWritePanelKeepsPreviousOnBadJSON(t *testing.T) {
	root := t.TempDir()
	warn, _ := collectWarn()
	if _, err := WritePanel(root, "", panelNow, PanelInput{SessionID: panelSession, Data: []byte(`{"title": "前"}`)}, warn); err != nil {
		t.Fatal(err)
	}
	if _, err := WritePanel(root, "", panelNow, PanelInput{SessionID: panelSession, Data: []byte(`{"title": `)}, warn); err == nil {
		t.Fatal("読めない JSON が通った")
	}
	dir, _ := FindSessionDir(filepath.Join(root, "sessions"), panelSession)
	p, err := ReadPanel(filepath.Join(root, "sessions", dir))
	if err != nil || p["title"] != "前" {
		t.Errorf("前の panel が残っていない: %v %v", p, err)
	}
}

func TestWritePanelCopiesMediaAndRewrites(t *testing.T) {
	root := t.TempDir()
	base := t.TempDir()
	writeMedia(t, base, "fig/r1.svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	writeMedia(t, base, "mini-flow.svg", `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`)
	abs := writeMedia(t, t.TempDir(), "abs pic.png", "png")
	absJSON := strings.ReplaceAll(abs, `\`, `\\`)

	in := `{
  "version": 1,
  "title": "見本",
  "sections": [
    {"type": "image", "id": "r1", "src": "fig/r1.svg", "width": 460, "height": 300},
    {"type": "image", "id": "r2", "src": "` + absJSON + `"},
    {"type": "image", "id": "r3", "src": "nope.svg"},
    {"type": "image", "id": "r4", "src": "https://example.com/x.svg"},
    {"type": "markdown", "id": "now", "text": "- **a**\n  - b\n  ![前と後](mini-flow.svg)\n` + "```" + `\n![コードの中](mini-flow.svg)\n` + "```" + `"},
    {"type": "qa", "id": "qa", "items": [{"id": "qa-1", "a": "![絵](mini-flow.svg)"}]},
    {"type": "memo", "id": "memo", "items": [{"id": "memo-1", "label": "x", "detail": "  ![絵](fig/r1.svg)"}]},
    {"type": "future", "id": "fx", "src": "fig/r1.svg"}
  ]
}`
	warn, warns := collectWarn()
	res, err := WritePanel(root, "http://localhost:7777", panelNow, PanelInput{SessionID: panelSession, Data: []byte(in), BaseDir: base}, warn)
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != "http://localhost:7777/s/"+panelSession+"/" {
		t.Errorf("URL = %q", res.URL)
	}
	if res.Media != 3 || res.Missing != 1 || !res.Changed {
		t.Errorf("res = %+v, want Media 3・Missing 1・Changed", res)
	}
	if len(*warns) != 1 || !strings.Contains((*warns)[0], "nope.svg") {
		t.Errorf("warn = %q", *warns)
	}

	sessionPath := filepath.Join(root, "sessions", res.Dir)
	p, err := ReadPanel(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	secs := p["sections"].([]any)
	src := func(i int) string { return secs[i].(map[string]any)["src"].(string) }
	for _, i := range []int{0, 1} {
		name, ok := strings.CutPrefix(src(i), PanelMediaDir+"/")
		if !ok || !ValidPanelMediaName(name) {
			t.Errorf("sections[%d].src = %q, want panel-media/<名前>", i, src(i))
			continue
		}
		if _, err := os.Stat(filepath.Join(sessionPath, PanelMediaDir, name)); err != nil {
			t.Errorf("写した図が無い: %v", err)
		}
	}
	if !strings.HasSuffix(src(1), "-abs_pic.png") {
		t.Errorf("絶対パスの図の名前 = %q", src(1))
	}
	if src(2) != "nope.svg" || src(3) != "https://example.com/x.svg" {
		t.Errorf("写さない図のパスを書き換えた: %q %q", src(2), src(3))
	}
	if src(7) != "fig/r1.svg" {
		t.Errorf("知らない type の節を書き換えた: %q", src(7))
	}
	text := secs[4].(map[string]any)["text"].(string)
	if !strings.Contains(text, "  ![前と後](panel-media/") || !strings.Contains(text, "![コードの中](mini-flow.svg)") {
		t.Errorf("markdown のミニ絵の書き換えが違う:\n%s", text)
	}
	a := secs[5].(map[string]any)["items"].([]any)[0].(map[string]any)["a"].(string)
	d := secs[6].(map[string]any)["items"].([]any)[0].(map[string]any)["detail"].(string)
	if !strings.HasPrefix(a, "![絵](panel-media/") || !strings.HasPrefix(d, "  ![絵](panel-media/") {
		t.Errorf("Q&A・メモのミニ絵を書き換えていない: %q %q", a, d)
	}
	// 数の桁を変えない
	if secs[0].(map[string]any)["width"].(interface{ String() string }).String() != "460" {
		t.Errorf("width = %v", secs[0].(map[string]any)["width"])
	}
}

func TestWritePanelPrunesOldMedia(t *testing.T) {
	root := t.TempDir()
	base := t.TempDir()
	writeMedia(t, base, "a.svg", "<svg>a</svg>")
	writeMedia(t, base, "b.svg", "<svg>b</svg>")
	warn, _ := collectWarn()
	write := func(src string) PanelResult {
		t.Helper()
		res, err := WritePanel(root, "", panelNow, PanelInput{
			SessionID: panelSession, BaseDir: base,
			Data: []byte(`{"sections": [{"type": "image", "src": "` + src + `"}]}`),
		}, warn)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := write("a.svg")
	media := filepath.Join(root, "sessions", res.Dir, PanelMediaDir)
	write("b.svg")
	ents, _ := os.ReadDir(media)
	if len(ents) != 1 || !strings.HasSuffix(ents[0].Name(), "-b.svg") {
		t.Errorf("panel-media = %v, want b の図だけ", ents)
	}
	// 同じ名前で中身を書き換えた図は、別の名前になる
	writeMedia(t, base, "b.svg", "<svg>b2</svg>")
	write("b.svg")
	ents2, _ := os.ReadDir(media)
	if len(ents2) != 1 || ents2[0].Name() == ents[0].Name() {
		t.Errorf("中身を変えた図の名前が変わらない: %v → %v", ents, ents2)
	}
}

func TestWritePanelRejectsNonImage(t *testing.T) {
	root := t.TempDir()
	base := t.TempDir()
	writeMedia(t, base, "secret.txt", "x")
	warn, warns := collectWarn()
	res, err := WritePanel(root, "", panelNow, PanelInput{
		SessionID: panelSession, BaseDir: base,
		Data: []byte(`{"sections": [{"type": "image", "src": "secret.txt"}]}`),
	}, warn)
	if err != nil {
		t.Fatal(err)
	}
	if res.Missing != 1 || len(*warns) != 1 || !strings.Contains((*warns)[0], "拡張子") {
		t.Errorf("図でないファイルを写した: %+v %q", res, *warns)
	}
	if _, err := os.Stat(filepath.Join(root, "sessions", res.Dir, PanelMediaDir)); !os.IsNotExist(err) {
		t.Errorf("panel-media を作った: %v", err)
	}
}

func TestWritePanelRejectsBadSession(t *testing.T) {
	warn, _ := collectWarn()
	for _, id := range []string{"", "../x", "a/b"} {
		if _, err := WritePanel(t.TempDir(), "", panelNow, PanelInput{SessionID: id, Data: []byte(`{}`)}, warn); err == nil {
			t.Errorf("session id %q が通った", id)
		}
	}
}

func TestClearPanel(t *testing.T) {
	root := t.TempDir()
	// 会話が無ければ何もしない
	res, err := ClearPanel(root, "http://localhost:7777", panelNow, panelSession)
	if err != nil || res.Changed || res.URL != "http://localhost:7777/s/"+panelSession+"/" {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	base := t.TempDir()
	writeMedia(t, base, "a.svg", "<svg/>")
	warn, _ := collectWarn()
	w, err := WritePanel(root, "", panelNow, PanelInput{SessionID: panelSession, BaseDir: base,
		Data: []byte(`{"sections": [{"type": "image", "src": "a.svg"}]}`)}, warn)
	if err != nil {
		t.Fatal(err)
	}
	res, err = ClearPanel(root, "", panelNow, panelSession)
	if err != nil || !res.Changed || res.Dir != w.Dir {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	for _, name := range []string{PanelFileName, PanelMediaDir} {
		if _, err := os.Stat(filepath.Join(root, "sessions", w.Dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s が残っている", name)
		}
	}
	// 2 回目は何も変えない
	if res, err := ClearPanel(root, "", panelNow, panelSession); err != nil || res.Changed {
		t.Errorf("2 回目: res = %+v, err = %v", res, err)
	}
}

func TestScanReadsPanel(t *testing.T) {
	root := t.TempDir()
	warn, _ := collectWarn()
	res, err := WritePanel(root, "", panelNow, PanelInput{SessionID: panelSession, Data: []byte(`{"title": "見本"}`)}, warn)
	if err != nil {
		t.Fatal(err)
	}
	sessions := filepath.Join(root, "sessions")
	got, err := Scan(sessions, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := got[res.Dir]
	if e.Panel["title"] != "見本" || e.PanelModTime.IsZero() {
		t.Fatalf("panel を読んでいない: %+v", e)
	}
	if len(e.Pages) != 0 {
		t.Errorf("panel-media などをページと見なした: %+v", e.Pages)
	}
	// panel.json の上書きを、差分の走査が拾う
	old := e.PanelModTime
	time.Sleep(20 * time.Millisecond)
	if _, err := WritePanel(root, "", panelNow, PanelInput{SessionID: panelSession, Data: []byte(`{"title": "次"}`)}, warn); err != nil {
		t.Fatal(err)
	}
	pf := filepath.Join(sessions, res.Dir, PanelFileName)
	// 時刻の細かさの粗いファイルシステムでも違う時刻になるようにする
	if err := os.Chtimes(pf, old.Add(time.Second), old.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got2, err := Scan(sessions, got)
	if err != nil {
		t.Fatal(err)
	}
	if got2[res.Dir].Panel["title"] != "次" {
		t.Errorf("上書きを拾っていない: %v", got2[res.Dir].Panel)
	}
}

func TestValidPanelMediaName(t *testing.T) {
	for name, want := range map[string]bool{
		"0a1b2c3d4e5f-r1.svg": true, "x.PNG": true, "a.txt": false, "": false,
		".hidden.svg": false, "../a.svg": false, "a/b.svg": false, `a\b.svg`: false, "日本.svg": false,
	} {
		if got := ValidPanelMediaName(name); got != want {
			t.Errorf("ValidPanelMediaName(%q) = %v, want %v", name, got, want)
		}
	}
}
