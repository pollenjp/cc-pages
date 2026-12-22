package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pollenjp/cc-pages/internal/store"
)

// 会話のトップページを開いたタブが、変わったら読み直すための口。
//
// GET /_/events/{session} は Server-Sent Events で会話の版を送る。つないだ直後に今の版を
// 1 回送り、索引を作り直して版が変わるたびに新しい版を送る (index.Subscribe)。タブ
// (live.js) は、描いたときの版と違う版を受けたら読み直す。serve を上げ直したときも、
// EventSource がつなぎ直して今の版を受けるので、その間の変わり目を取りこぼさない。
//
// GET /_/version/{session} は今の版を 1 行の字で返す。EventSource の使えないブラウザの
// ための口 (live.js が数秒ごとに引く)。

// eventsPing は、つないだままの間に送る空の知らせの間隔。間に入るもの (proxy など) に
// 黙った接続を切られないようにする。
const eventsPing = 25 * time.Second

// streams は開いている SSE の接続を、serve を止めるときに閉じるための印。
type streams struct {
	once sync.Once
	done chan struct{}
}

// CloseStreams は開いている SSE の接続を閉じる。http.Server の RegisterOnShutdown に渡す。
//
// Shutdown は開いている接続が終わるのを待つが、SSE の接続は自分からは終わらない。
// 閉じないと、serve を止めるたびに Shutdown の待ちの上限 (5 秒) まで待たされる。
func (s *Server) CloseStreams() {
	s.streams.once.Do(func() { close(s.streams.done) })
}

// sessionDirParam は {session} (会話のディレクトリ名) を確かめて返す。
// handleTouchSession と同じく、session id と同じ字の規則で弾く。
func sessionDirParam(r *http.Request) (string, bool) {
	dir := r.PathValue("session")
	if dir == "" || store.ValidateSessionID(dir) != nil {
		return "", false
	}
	return dir, true
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	dir, ok := sessionDirParam(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	// 頼みを先に置いてから今の版を読む。逆にすると、読んだ後・頼む前の変わり目を
	// 取りこぼす。
	ch, cancel := s.ix.Subscribe(dir)
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	// retry: つなぎ直すまでの間 (ms)。serve の上げ直しを数秒で拾う。
	if !writeEvent(w, flusher, "retry: 3000\n"+versionEvent(s.ix.Version(dir))) {
		return
	}

	ping := time.NewTicker(eventsPing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.streams.done:
			return
		case v := <-ch:
			if !writeEvent(w, flusher, versionEvent(v)) {
				return
			}
		case <-ping.C:
			if !writeEvent(w, flusher, ": ping\n\n") {
				return
			}
		}
	}
}

// versionEvent は版を 1 つの知らせ (event: version) にする。版は改行を含まない字。
func versionEvent(v string) string {
	return "event: version\ndata: " + strings.ReplaceAll(v, "\n", "") + "\n\n"
}

func writeEvent(w http.ResponseWriter, f http.Flusher, s string) bool {
	if _, err := fmt.Fprint(w, s); err != nil {
		return false
	}
	f.Flush()
	return true
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	dir, ok := sessionDirParam(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintln(w, s.ix.Version(dir))
}

// handlePanelMedia は panel の図 (会話のディレクトリの panel-media/) を配る。
//
// 名前は cc-pages panel が作る形 (字・数字・-・_・. と図の拡張子) だけを通す。
// ディレクトリの外は os.OpenRoot が開かせない (handleAsset と同じ)。
func (s *Server) handlePanelMedia(w http.ResponseWriter, r *http.Request) {
	v, ok := s.ix.Session(r.PathValue("session"))
	name := r.PathValue("name")
	if !ok || !store.ValidPanelMediaName(name) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(filepath.Join(v.DirPath, store.PanelMediaDir))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = root.Close() }()
	// 名前は中身の指紋を含み、同じ名前の中身は変わらない。
	w.Header().Set("Cache-Control", "max-age=86400, immutable")
	http.ServeFileFS(w, r, root.FS(), name)
}
