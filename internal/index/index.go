// Package index はディスクの走査結果をメモリ上の索引にして、一覧と検索を提供する。
//
// データベースは持たない。タイトル・要約・タグ・元プロンプトだけなら数千ページでも
// メモリで足りる。本文全文検索が要るときは、その時にファイルを舐める二段目を足す。
package index

import (
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pollenjp/cc-pages/internal/store"
	"github.com/pollenjp/cc-pages/internal/transcript"
)

// PageView は一覧・ページ表示に必要な 1 ページ分。
type PageView struct {
	DirName   string
	ID        string
	Title     string
	Summary   string
	Prompt    string
	Tags      []string
	CreatedAt time.Time
	Mode      string
	DirPath   string
}

// StatusView はセッションの「現在の状況」(status.json 由来)。
type StatusView struct {
	Now       []string
	Next      []string
	UpdatedAt time.Time
}

// LinkView は会話に残したリンク 1 件 (links.json 由来)。
type LinkView struct {
	URL       string
	Label     string // 空なら URL を出す
	Group     string // 空なら「その他」
	Sources   []string
	FirstSeen time.Time
	LastSeen  time.Time
}

// SessionView は一覧に出す 1 セッション分。
type SessionView struct {
	DirName   string
	SessionID string
	Title     string
	Cwd       string
	GitBranch string
	PageCount int
	LinkCount int
	Bytes     int64
	LastSeen  time.Time
	// Started は会話の始まり。session.json の FirstSeen・ページの CreatedAt・リンクの
	// FirstSeen のうち最も早いもの。「リンク」の節で、始まりと違う日の時刻に日付を
	// 付けるのに使う。
	Started time.Time
	Pages   []PageView
	Links   []LinkView  // links.json の並び (足した順)
	Status  *StatusView // 無ければ nil
	// Panel は panel.json (cc-pages panel) の中身。無ければ nil。形は確かめていない
	// (描く側が知らない形でも落ちずに出す)。
	Panel map[string]any
	// DirPath は会話のディレクトリの絶対パス (panel の図を配るのに使う)。
	DirPath string
	// Version は会話のトップページに出るもの (ページ・状況・リンク・panel) の版。
	// どれかのファイルが変わると変わる。開いたタブが読み直すかを決めるのに使う。
	Version string
}

// Index はメモリ上の索引。Replace と読み出しは並行に呼ばれる。
type Index struct {
	mu        sync.RWMutex
	sessions  []SessionView          // LastSeen の降順
	byDir     map[string]SessionView // DirName で引く
	bySession map[string]string      // session id → DirName。/s/<session_id>/ が引く
	haystack  map[string]string      // DirName → 検索対象を連結した小文字の文字列

	// subs は会話ごとの、版が変わったら知らせる先 (開いたタブの SSE)。
	subMu sync.Mutex
	subs  map[string]map[chan string]struct{}
}

// Subscribe は会話 dirName の版が変わったら、新しい版を ch に送るよう頼む。
//
// ch は 1 つ分の buffer を持ち、受け手が遅れたら古い知らせを捨てて新しい版に替える
// (受け手が知りたいのは最新の版だけ)。cancel で頼みを外す。
func (ix *Index) Subscribe(dirName string) (ch <-chan string, cancel func()) {
	c := make(chan string, 1)
	ix.subMu.Lock()
	if ix.subs == nil {
		ix.subs = map[string]map[chan string]struct{}{}
	}
	if ix.subs[dirName] == nil {
		ix.subs[dirName] = map[chan string]struct{}{}
	}
	ix.subs[dirName][c] = struct{}{}
	ix.subMu.Unlock()
	return c, func() {
		ix.subMu.Lock()
		defer ix.subMu.Unlock()
		delete(ix.subs[dirName], c)
		if len(ix.subs[dirName]) == 0 {
			delete(ix.subs, dirName)
		}
	}
}

// notify は版の変わった会話の受け手に新しい版を送る。待たない。
func (ix *Index) notify(changed map[string]string) {
	if len(changed) == 0 {
		return
	}
	ix.subMu.Lock()
	defer ix.subMu.Unlock()
	for dir, v := range changed {
		for c := range ix.subs[dir] {
			select {
			case c <- v:
			default:
				// 受け手が前の知らせをまだ読んでいない。捨てて新しい版に替える。
				select {
				case <-c:
				default:
				}
				select {
				case c <- v:
				default:
				}
			}
		}
	}
}

// sessionVersion は会話のトップページに出るファイルの mtime と数から版を作る。
//
// 中身を読み比べず mtime で決めるのは、索引を作るたびに全部の会話の中身を指紋に
// するのが重いため。走査が mtime で読み直すかを決めているのと同じ考え。
func sessionVersion(e store.SessionEntry) string {
	ts := []time.Time{e.ModTime, e.PageModTime, e.StatusModTime, e.LinksModTime, e.PanelModTime}
	var b strings.Builder
	for _, t := range ts {
		b.WriteString(strconv.FormatInt(t.UnixNano(), 36))
		b.WriteByte('.')
	}
	b.WriteString(strconv.Itoa(len(e.Pages)))
	return b.String()
}

// New は空の索引を作る。
func New() *Index {
	return &Index{byDir: map[string]SessionView{}, bySession: map[string]string{}, haystack: map[string]string{}}
}

// Replace は索引を丸ごと入れ替える。
//
// meta は session id をキーにした jsonl 由来のメタ。nil でもよい。
func (ix *Index) Replace(entries map[string]store.SessionEntry, meta map[string]transcript.Meta) {
	views := make([]SessionView, 0, len(entries))
	byDir := make(map[string]SessionView, len(entries))
	hay := make(map[string]string, len(entries))

	for _, e := range entries {
		v := buildView(e, meta[e.Session.SessionID])
		views = append(views, v)
		byDir[v.DirName] = v
		hay[v.DirName] = buildHaystack(v)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].LastSeen.After(views[j].LastSeen) })

	// 同じ session id のディレクトリが割れていたら (手で動かしたときなど)、新しい方を
	// 引く。views は新しい順なので、最初に見たものを残す。
	bySession := make(map[string]string, len(views))
	for _, v := range views {
		if _, dup := bySession[v.SessionID]; v.SessionID != "" && !dup {
			bySession[v.SessionID] = v.DirName
		}
	}

	ix.mu.Lock()
	changed := map[string]string{}
	for dir, v := range byDir {
		if old, ok := ix.byDir[dir]; !ok || old.Version != v.Version {
			changed[dir] = v.Version
		}
	}
	for dir := range ix.byDir {
		if _, ok := byDir[dir]; !ok {
			changed[dir] = "" // 消えた会話
		}
	}
	ix.sessions, ix.byDir, ix.bySession, ix.haystack = views, byDir, bySession, hay
	ix.mu.Unlock()
	ix.notify(changed)
}

// Version は会話 dirName の今の版を返す。無ければ空。
func (ix *Index) Version(dirName string) string {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.byDir[dirName].Version
}

// buildView は 1 セッション分のビューを組み立てる。
//
// 表示に出る時刻はここでローカルタイムに揃える。素材の由来がばらばらだからで、
// page.json の created_at は time.Now() 由来なので現地のオフセット (+09:00 など)
// を持つ一方、jsonl の timestamp は RFC3339 の "...Z" なので UTC になる。
// time.Format は値が持つロケーションのまま出すので、揃えないと同じ瞬間が
// セッションのヘッダとその直下のページ行とで 9 時間ずれて表示される。
// テンプレート側に .Local を撒くのではなく、索引を作るこの 1 箇所で正規化する。
func buildView(e store.SessionEntry, m transcript.Meta) SessionView {
	v := SessionView{
		DirName:   e.DirName,
		SessionID: e.Session.SessionID,
		Cwd:       e.Session.Cwd,
		GitBranch: e.Session.GitBranch,
		PageCount: len(e.Pages),
		LinkCount: len(e.Links),
		Bytes:     e.Bytes,
		LastSeen:  e.Session.LastSeen.Local(),
		Panel:     e.Panel,
		DirPath:   e.DirPath,
		Version:   sessionVersion(e),
	}
	v.Started = earliest(v.Started, e.Session.FirstSeen)
	for _, p := range e.Pages {
		v.Pages = append(v.Pages, PageView{
			DirName: p.DirName, ID: p.Page.ID, Title: p.Page.Title,
			Summary: p.Page.Summary, Prompt: p.Page.Prompt, Tags: p.Page.Tags,
			CreatedAt: p.Page.CreatedAt.Local(), Mode: p.Page.Mode, DirPath: p.DirPath,
		})
		v.Started = earliest(v.Started, p.Page.CreatedAt)
	}
	for _, l := range e.Links {
		v.Links = append(v.Links, LinkView{
			URL: l.URL, Label: l.Label, Group: l.Group, Sources: l.Sources,
			FirstSeen: l.FirstSeen.Local(), LastSeen: l.LastSeen.Local(),
		})
		v.Started = earliest(v.Started, l.FirstSeen)
	}
	// 状況。Scan が空のものを nil にしているが、テストなどで直接組んだ entry の
	// ために Empty も見る。時刻はここでローカルに揃える (LastSeen と同じ理由)。
	if s := e.Status; s != nil && !s.Empty() {
		v.Status = &StatusView{Now: s.Now, Next: s.Next, UpdatedAt: s.UpdatedAt.Local()}
	}
	// jsonl 由来のメタが取れていればそちらを優先する。
	if m.AITitle != "" {
		v.Title = m.AITitle
	}
	if m.Cwd != "" {
		v.Cwd = m.Cwd
	}
	if m.GitBranch != "" {
		v.GitBranch = m.GitBranch
	}
	if m.LastSeen.After(v.LastSeen) {
		v.LastSeen = m.LastSeen.Local()
	}
	if v.Title == "" && len(v.Pages) > 0 {
		v.Title = v.Pages[0].Title
	}
	if v.Title == "" {
		v.Title = v.DirName
	}
	return v
}

// earliest は cur と t のうち早い方をローカルにして返す。ゼロ値は「無い」として扱う。
func earliest(cur, t time.Time) time.Time {
	if t.IsZero() || (!cur.IsZero() && !t.Before(cur)) {
		return cur
	}
	return t.Local()
}

// buildHaystack は検索対象を 1 本の小文字文字列に潰す。
//
// 対象はタイトル・cwd・ブランチ・状況 (now / next) と、各ページのタイトル・要約・
// タグ・元プロンプトと、各リンクの label・URL。
// 本文 (index.html) は含めない。常時の索引を軽く保つため。
func buildHaystack(v SessionView) string {
	var b strings.Builder
	b.WriteString(v.Title)
	b.WriteByte('\n')
	b.WriteString(v.Cwd)
	b.WriteByte('\n')
	b.WriteString(v.GitBranch)
	for _, p := range v.Pages {
		b.WriteByte('\n')
		b.WriteString(p.Title)
		b.WriteByte('\n')
		b.WriteString(p.Summary)
		b.WriteByte('\n')
		b.WriteString(p.Prompt)
		for _, t := range p.Tags {
			b.WriteByte('\n')
			b.WriteString(t)
		}
	}
	// 会話に残したリンクでも引けるようにする (「あの PR を出した会話」を探す)。
	for _, l := range v.Links {
		b.WriteByte('\n')
		b.WriteString(l.Label)
		b.WriteByte('\n')
		b.WriteString(l.URL)
	}
	// 状況の文言でも引けるようにする。
	if v.Status != nil {
		for _, s := range v.Status.Now {
			b.WriteByte('\n')
			b.WriteString(s)
		}
		for _, s := range v.Status.Next {
			b.WriteByte('\n')
			b.WriteString(s)
		}
	}
	return strings.ToLower(b.String())
}

// Sessions は LastSeen の降順で全セッションを返す。
func (ix *Index) Sessions() []SessionView {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := make([]SessionView, len(ix.sessions))
	copy(out, ix.sessions)
	return out
}

// Search は q を含むセッションを LastSeen の降順で返す。q が空なら全件。
func (ix *Index) Search(q string) []SessionView {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return ix.Sessions()
	}
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	var out []SessionView
	for _, v := range ix.sessions {
		if strings.Contains(ix.haystack[v.DirName], q) {
			out = append(out, v)
		}
	}
	return out
}

// Session は DirName でセッションを引く。
func (ix *Index) Session(dirName string) (SessionView, bool) {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	v, ok := ix.byDir[dirName]
	return v, ok
}

// SessionByID は session id でセッションを引く。同じ session id のディレクトリが
// 2 つあれば LastSeen の新しい方。
func (ix *Index) SessionByID(sessionID string) (SessionView, bool) {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	dir, ok := ix.bySession[sessionID]
	if !ok {
		return SessionView{}, false
	}
	v, ok := ix.byDir[dir]
	return v, ok
}

// Page はセッションとページのディレクトリ名でページを引く。
// 3 つ目の戻り値はページディレクトリの絶対パス。
func (ix *Index) Page(dirName, pageDirName string) (PageView, string, bool) {
	v, ok := ix.Session(dirName)
	if !ok {
		return PageView{}, "", false
	}
	for _, p := range v.Pages {
		if p.DirName == pageDirName {
			return p, p.DirPath, true
		}
	}
	return PageView{}, "", false
}
