package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pollenjp/cc-pages/internal/config"
	"github.com/pollenjp/cc-pages/internal/index"
	"github.com/pollenjp/cc-pages/internal/store"
)

// samplePanel は panel.json の見本 (herdr-app の pjp-hub-panel の書き方の例と同じ形)。
const samplePanel = `{
  "version": 1,
  "title": "ハブ: 見本の作業",
  "updated": "12/18 15:20",
  "questions": [
    {"id": "merge-12", "short": "#12", "title": "demo-repo #12 を merge してよいか",
     "body": "子 E の [demo-repo#12](https://github.com/example/demo-repo/pull/12)。**CI は通った**",
     "options": [
       {"label": "merge する", "recommended": true, "answer": "#12 -> merge する"},
       {"label": "まだしない", "desc": "差分を見てから決める", "answer": "#12 -> まだ merge しない"}]}
  ],
  "sections": [
    {"type": "qa", "id": "qa", "title": "Q&A", "items": [
      {"id": "qa-1", "q": "子 E は何を直している?", "at": "12/18 15:15", "a": "- **直しているもの**\n  - ツールの ` + "`--dry-run`" + `", "open": true},
      {"id": "qa-2", "q": "前の問い", "a": "- 前の答え"}]},
    {"type": "work", "id": "work", "title": "チケット・進み具合・PR", "rows": [
      {"id": "TKT-1", "title": "見本の作業", "who": "ハブ", "url": "https://example.com/t/1", "status": "In Progress", "children": [
        {"id": "TKT-2", "title": "ツールを直す", "who": "子 E · host/t13", "status": "In Review",
         "steps": [{"label": "PR", "state": "done"}, {"label": "Windows で確かめ", "state": "active", "answer": "子 E -> 確かめた"}, {"label": "merge", "state": "todo"}],
         "children": [{"kind": "pr", "id": "demo-repo#12", "title": "ツールを直す", "url": "https://github.com/example/demo-repo/pull/12", "state": "open", "ci": "pass", "note": "merge を聞いている"}]},
        {"id": "TKT-3", "title": "済んだ子", "status": "Done", "children": [
          {"kind": "pr", "id": "demo-repo#10", "title": "前の直し", "state": "merged"},
          {"kind": "pr", "id": "demo-repo#11", "title": "やめた直し", "state": "closed"}]},
        {"kind": "issue", "source": "GitHub Issue", "id": "demo-repo#42", "title": "外部の課題", "status": "wontfix"}]},
      {"kind": "pr", "id": "other#5", "title": "関連の PR", "state": "draft", "related": true}]},
    {"type": "memo", "id": "memo", "title": "メモ", "items": [
      {"id": "memo-1", "label": "保存先", "value": "C:\\Users\\example\\a.png"},
      {"id": "memo-2", "label": "確認用の URL", "value": "https://example.com/dash", "detail": "- 補足"}]},
    {"type": "markdown", "id": "now", "title": "いま", "text": "- **待っていること**\n  - 子 E の <b>#12</b>\n\n[だめなリンク](javascript:alert(1))"},
    {"type": "image", "id": "r1", "title": "図", "src": "panel-media/0a1b2c3d4e5f-r1.svg", "width": 460, "height": 300, "caption": "説明",
     "marks": [{"kind": "pulse", "x": 1, "y": 2, "w": 3, "h": 4, "period": 1.6, "color": "#e5c07b"}, {"kind": "flow", "x1": 0, "y1": 0, "x2": 40, "y2": 0, "color": "bad<color"}, {"kind": "label", "x": 5, "y": 5, "text": "<①>"}]},
    {"type": "image", "id": "gone", "title": "無い図", "src": "nope.svg"},
    {"type": "flow", "id": "kids", "title": "子の進み具合", "rows": [{"label": "子 E", "sub": "demo-repo #12", "steps": [{"label": "PR", "state": "done"}]}]},
    {"type": "prs", "id": "prs", "title": "PR", "rows": [{"id": "demo-repo#12", "title": "見本", "url": "https://github.com/example/demo-repo/pull/12", "state": "open", "ci": "pending"}]},
    {"type": "tickets", "id": "tickets", "title": "チケット", "rows": [{"id": "TKT-9", "title": "見本", "status": "Canceled"}]},
    {"type": "future-thing", "id": "fx", "title": "知らない節", "foo": ["<script>x</script>"]},
    {"type": "markdown", "id": "old", "title": "前の話", "text": "- 済んだ", "done": true, "collapsed": true},
    "壊れた節",
    {"type": "work", "id": "w2", "rows": "壊れた行"}
  ]
}`

// panelFixture は panel のある会話 1 つの索引と、そのハンドラを返す。会話のディレクトリは
// t.TempDir の下に作り、panel-media/ に図を 1 つ置く。
func panelFixture(t *testing.T, panel string) (*index.Index, http.Handler, store.SessionEntry) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "sessions", "20261218-5e55a0ff")
	if err := os.MkdirAll(filepath.Join(dir, store.PanelMediaDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, store.PanelMediaDir, "0a1b2c3d4e5f-r1.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	e := mkEntry("20261218-5e55a0ff", "5e55a0ff-bbbb", "見本", "0001-a", 9)
	e.DirPath = dir
	if panel != "" {
		p, err := store.ParsePanel([]byte(panel))
		if err != nil {
			t.Fatal(err)
		}
		e.Panel = p
		e.PanelModTime = at(9)
	}
	ix := index.New()
	ix.Replace(map[string]store.SessionEntry{e.DirName: e}, nil)
	h := New(config.Config{Addr: "127.0.0.1:7777", Root: root}, ix, func() {}, nil)
	t.Cleanup(h.CloseStreams)
	return ix, h.Handler(), e
}

func TestSessionPageShowsPanel(t *testing.T) {
	_, h, _ := panelFixture(t, samplePanel)
	rec := get(t, h, "/p/20261218-5e55a0ff/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<section class="panel"`, "ハブ: 見本の作業", "更新 12/18 15:20",
		// 問い (押せない)
		"問い (1)", "demo-repo #12 を merge してよいか", `<span class="chip accent">推奨</span>`, "差分を見てから決める",
		`<a href="https://github.com/example/demo-repo/pull/12" target="_blank" rel="noopener noreferrer">demo-repo#12</a>`,
		// Q&A
		"Q&amp;A (2)", "Q. 子 E は何を直している?", "<code>--dry-run</code>", `data-key="s:qa/qa-1" open`,
		// 木
		`<span class="chip working">In Progress</span>`, `<span class="chip accent">In Review</span>`,
		`<span class="chip ok">open</span>`, `<span class="chip ci ok">CI ✓</span>`,
		`class="step s-active mine" title="子 E -&gt; 確かめた"`, "merge を聞いている",
		"PR 1 本 merged・1 本 closed", `<span class="chip dim">wontfix</span>`, "GitHub Issue",
		`<div class="related-label">関連</div>`, `<span class="chip muted">draft</span>`,
		// メモ
		"メモ (2)", `<code>C:\Users\example\a.png</code>`, `data-copy="https://example.com/dash"`,
		// markdown は escape し、http(s) でないリンクはリンクにしない
		"&lt;b&gt;#12&lt;/b&gt;", "だめなリンク",
		// 図と marks
		`<img src="/p/20261218-5e55a0ff/panel-media/0a1b2c3d4e5f-r1.svg"`, `<svg class="marks" viewBox="0 0 460 300"`,
		`dur="0.1s"`, "&lt;①&gt;", "図を出せない: 図を写せなかった (nope.svg)",
		// 前の形の節
		"子の進み具合", `<span class="chip ci working">CI …</span>`, `<span class="chip dim">Canceled</span>`,
		// 知らない節は畳んで生の JSON
		`class="psec t-unknown"`, "&lt;script&gt;x&lt;/script&gt;",
		// 済んだ節は畳む
		`class="psec t-markdown done" data-key="s:old">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("出力に %q が無い", want)
		}
	}
	for _, bad := range []string{"javascript:", "<b>#12</b>", "<script>x", "bad<color", "状況はまだ書かれていません"} {
		if strings.Contains(body, bad) {
			t.Errorf("出力に %q がある", bad)
		}
	}
	// panel は状況板・ページ一覧より前
	if i, j := strings.Index(body, `<section class="panel"`), strings.Index(body, "<h2>ページ</h2>"); i < 0 || i >= j {
		t.Errorf("panel がページ一覧より前に無い: panel=%d ページ=%d", i, j)
	}
	// 読み直しの口
	for _, want := range []string{`data-live="20261218-5e55a0ff"`, `data-version="`, `<script src="/_/live.js" defer></script>`} {
		if !strings.Contains(body, want) {
			t.Errorf("出力に %q が無い", want)
		}
	}
}

func TestSessionPageWithoutPanel(t *testing.T) {
	_, h, _ := panelFixture(t, "")
	body := get(t, h, "/p/20261218-5e55a0ff/").Body.String()
	if strings.Contains(body, `<section class="panel"`) {
		t.Error("panel が無いのに panel の節が出た")
	}
	if !strings.Contains(body, "状況はまだ書かれていません") {
		t.Error("panel も状況も無いのに、状況の 1 行が無い")
	}
}

func TestPanelMediaServed(t *testing.T) {
	_, h, _ := panelFixture(t, samplePanel)
	rec := get(t, h, "/p/20261218-5e55a0ff/panel-media/0a1b2c3d4e5f-r1.svg")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "svg") {
		t.Errorf("図: status = %d, type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, p := range []string{
		"/p/20261218-5e55a0ff/panel-media/nope.svg",
		"/p/20261218-5e55a0ff/panel-media/..%2fsession.json",
		"/p/20261218-5e55a0ff/panel-media/session.json",
		"/p/no-such/panel-media/0a1b2c3d4e5f-r1.svg",
	} {
		if rec := get(t, h, p); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", p, rec.Code)
		}
	}
}

func TestVersionEndpoint(t *testing.T) {
	ix, h, _ := panelFixture(t, samplePanel)
	rec := get(t, h, "/_/version/20261218-5e55a0ff")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != ix.Version("20261218-5e55a0ff") {
		t.Errorf("version: %d %q", rec.Code, rec.Body.String())
	}
	if rec := get(t, h, "/_/version/..%2f"); rec.Code != http.StatusNotFound {
		t.Errorf("悪い名前: status = %d", rec.Code)
	}
}

// TestEventsSendVersionOnChange は、SSE がつないだ直後に今の版を送り、panel が変わって
// 索引を作り直したら新しい版を送ることを確かめる。
func TestEventsSendVersionOnChange(t *testing.T) {
	ix, h, e := panelFixture(t, samplePanel)
	srv := httptest.NewServer(h)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/_/events/"+e.DirName, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	nextVersion := func() string {
		t.Helper()
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return v
			}
		}
		t.Fatalf("版が届かない: %v", sc.Err())
		return ""
	}
	first := ix.Version(e.DirName)
	if v := nextVersion(); v != first {
		t.Errorf("つないだ直後の版 = %q, want %q", v, first)
	}

	e.PanelModTime = at(10)
	ix.Replace(map[string]store.SessionEntry{e.DirName: e}, nil)
	if v := nextVersion(); v == first || v != ix.Version(e.DirName) {
		t.Errorf("変わった後の版 = %q (前 %q, 今 %q)", v, first, ix.Version(e.DirName))
	}
}

func TestEventsEndOnCloseStreams(t *testing.T) {
	root := t.TempDir()
	ix := index.New()
	s := New(config.Config{Addr: "127.0.0.1:7777", Root: root}, ix, func() {}, nil)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/_/events/20261218-5e55a0ff")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	done := make(chan struct{})
	go func() {
		_, _ = bufio.NewReader(resp.Body).ReadString(0) // 閉じるまで読む
		close(done)
	}()
	s.CloseStreams()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("CloseStreams で SSE の接続が閉じない")
	}
}

func TestNotFoundSessionRefreshes(t *testing.T) {
	_, h, _ := panelFixture(t, "")
	rec := get(t, h, "/s/no-such-session/")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `<meta http-equiv="refresh" content="5">`) {
		t.Errorf("status = %d, 読み直しの meta が無い", rec.Code)
	}
	// ほかのページは読み直さない
	if strings.Contains(get(t, h, "/").Body.String(), `http-equiv="refresh"`) {
		t.Error("一覧に読み直しの meta がある")
	}
}

func TestLiveJSServed(t *testing.T) {
	_, h, _ := panelFixture(t, "")
	rec := get(t, h, "/_/live.js")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "EventSource") {
		t.Errorf("live.js: status = %d", rec.Code)
	}
}
