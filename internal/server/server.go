// Package server は HTTP のルーティングと描画を担う。
package server

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/pollenjp/cc-pages/internal/config"
	"github.com/pollenjp/cc-pages/internal/index"
	"github.com/pollenjp/cc-pages/internal/store"
	"github.com/pollenjp/cc-pages/internal/web"
)

// CSP は全ページに付ける Content-Security-Policy。
//
// フラグメントの <style> のために style-src だけインラインを開ける。
// script-src は開けないので、フラグメントに <script> は書けない。
const CSP = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:"

// StandaloneCSP は standalone ページの文書にだけ付ける CSP。
//
// script-src にインラインを開けるのが standalone モードの存在理由そのもの。
// ただし外部オリジンは 1 つも足さない — このビューアの前提はローカル完結で、
// 業務内容が外へ出ないことの方が JS の自由度より重い。'unsafe-eval' も
// 開けていないので、eval を要求するライブラリは動かない。
const StandaloneCSP = "default-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"script-src 'self' 'unsafe-inline'; img-src 'self' data:"

// Server は cc-pages serve の HTTP 側。
type Server struct {
	cfg            config.Config
	ix             *index.Index
	refresh        func()
	refreshSession func(dirName string)

	listTmpl     *template.Template
	sessionTmpl  *template.Template
	pageTmpl     *template.Template
	notFoundTmpl *template.Template

	streams streams // 開いている SSE の接続 (events.go)
}

// New はサーバを組み立てる。
//
// refresh は POST /_/touch から呼ぶ、索引を強制的に全部読み直す関数
// (Refresher.RefreshAll)。差分走査を渡すと「再読み込み」ボタンが
// 定期走査と同じ取りこぼしを共有してしまい、押しても直らなくなる。
//
// refreshSession は POST /_/touch/{session} (cc-pages link の知らせ) から呼ぶ、
// 1 つの会話のディレクトリだけを読み直す関数 (Refresher.RefreshSession)。
// nil なら何もしない。
func New(cfg config.Config, ix *index.Index, refresh func(), refreshSession func(dirName string)) *Server {
	if refreshSession == nil {
		refreshSession = func(string) {}
	}
	return &Server{
		cfg:            cfg,
		ix:             ix,
		refresh:        refresh,
		refreshSession: refreshSession,
		listTmpl:       parseTemplate("list.html"),
		sessionTmpl:    parseTemplate("session.html", "panel.html"),
		pageTmpl:       parseTemplate("page.html"),
		notFoundTmpl:   parseTemplate("notfound.html"),
		streams:        streams{done: make(chan struct{})},
	}
}

// Handler はルーティング済みの http.Handler を返す。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /_/", http.StripPrefix("/_/", http.FileServerFS(web.Static)))
	mux.HandleFunc("POST /_/touch", s.handleTouch)
	mux.HandleFunc("POST /_/touch/{session}", s.handleTouchSession)
	mux.HandleFunc("GET /_/events/{session}", s.handleEvents)
	mux.HandleFunc("GET /_/version/{session}", s.handleVersion)
	mux.HandleFunc("GET /{$}", s.handleList)
	mux.HandleFunc("GET /s/{session}/{$}", s.handleSessionByID)
	mux.HandleFunc("GET /s/{session}", s.handleSessionByID)
	mux.HandleFunc("GET /p/{session}/{$}", s.handleSession)
	mux.HandleFunc("GET /p/{session}/panel-media/{name}", s.handlePanelMedia)
	mux.HandleFunc("GET /p/{session}/{page}/assets/{path...}", s.handleAsset)
	mux.HandleFunc("GET /p/{session}/{page}/{$}", s.handlePage)
	mux.HandleFunc("GET /p/{session}/{page}", s.handlePageLegacy)
	return s.withHeaders(mux)
}

// withHeaders は全レスポンスに CSP を付ける。
func (s *Server) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", CSP)
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// handleList はセッション一覧を出す。
func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	views := s.ix.Search(q)
	rows := make([]sessionRow, 0, len(views))
	for _, v := range views {
		rows = append(rows, toRow(v))
	}
	s.render(w, s.listTmpl, pageData{
		Title: "cc-pages", Query: q, ShowSearch: true, Sessions: rows,
	})
}

// handleTouch は索引を作り直す。cc-pages new と「再読み込み」ボタンから呼ばれる。
//
// Accept ヘッダが無い呼び出し (cc-pages new) には 204 を返し、ブラウザからの
// フォーム送信には一覧へのリダイレクトを返す。
func (s *Server) handleTouch(w http.ResponseWriter, r *http.Request) {
	s.refresh()
	if r.Header.Get("Accept") == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleTouchSession は 1 つの会話のディレクトリだけを読み直す。cc-pages link から
// 呼ばれる。link は応答を読まずに接続を閉じるので、返す中身に意味は無い。
//
// {session} は会話のディレクトリ名。ディレクトリ名は「日付-session id の先頭」で、
// session id と同じ文字 (文字・数字・"-") しか含まないので、同じ規則で弾く
// (".." などでディレクトリの外を読ませない)。
func (s *Server) handleTouchSession(w http.ResponseWriter, r *http.Request) {
	dir := r.PathValue("session")
	if dir == "" || store.ValidateSessionID(dir) != nil {
		http.NotFound(w, r)
		return
	}
	s.refreshSession(dir)
	w.WriteHeader(http.StatusNoContent)
}

// handleSession はセッション内のページ一覧を出す。
func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	v, ok := s.ix.Session(r.PathValue("session"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	row := toRow(v)
	s.render(w, s.sessionTmpl, pageData{
		Title: row.Title, Crumb: row.Title, Session: &row, Links: s.buildLinks(v),
		Panel: buildPanel(v), Version: v.Version,
	})
}

// handleSessionByID は session id から会話のトップページ (/p/<session>/) へ送る。
//
// Claude Code の status line は session id しか知らないので、会話のディレクトリ名
// (日付-session id の先頭) を組み立てずに開ける入口を用意する。末尾の "/" の有る無しは
// 同じに扱い、直接トップページへ送る。
//
// 索引に無ければディスクも探す。cc-pages link の知らせが serve に届かなかったとき
// (serve の再起動中など) でも、定期走査を待たずに入口が開くようにする。見つかれば
// その会話を読み直させてから送る。
//
// 見つからない・session id の文字が new の検証に通らないときは 404 のページを出す。
// 302 にしないのは、会話がまだ何も書いていないことが分かるようにするため。
func (s *Server) handleSessionByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session")
	if id == "" || store.ValidateSessionID(id) != nil {
		s.notFoundSession(w)
		return
	}
	dir := ""
	if v, ok := s.ix.SessionByID(id); ok {
		dir = v.DirName
	} else if d, ok := store.FindSessionDir(s.cfg.SessionsDir(), id); ok {
		s.refreshSession(d)
		dir = d
	}
	if dir == "" {
		s.notFoundSession(w)
		return
	}
	http.Redirect(w, r, sessionURL(dir), http.StatusFound)
}

// notFoundSession は /s/ で会話が見つからないときの 404 のページを出す。
func (s *Server) notFoundSession(w http.ResponseWriter) {
	// 開いたままのタブ (Orca の内部ブラウザなど) が、会話が書かれたら開けるように、
	// 5 秒ごとに読み直す。
	s.renderStatus(w, s.notFoundTmpl, pageData{Title: "cc-pages", Refresh: 5}, http.StatusNotFound)
}

// handlePage は 1 ページを出す。fragment は chrome で包み、standalone は
// index.html をそのまま返す。
func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	sessionDir, pageDir := r.PathValue("session"), r.PathValue("page")
	v, ok := s.ix.Session(sessionDir)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, path, ok := s.ix.Page(sessionDir, pageDir)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// standalone の index.html は完全な HTML なので、chrome に埋めると <html> が
	// 二重になって崩れる。iframe に入れる手もあるが、52rem の本文枠と入れ子の
	// スクロールに押し込むのは「フラグメントで表現しきれないときの逃げ道」と
	// いう目的に逆行する。この URL でそのまま返し、外枠は諦める。
	//
	// 戻りはブラウザの戻るでセッション一覧に着く。相対リンク ../ がちょうど
	// そのセッションのページ一覧なので、文書側で戻り導線を作ることもできる。
	//
	// 末尾スラッシュのおかげで、中の文書が書く相対参照 (assets/x.png) は
	// fragment のときと同じ /p/{session}/{page}/assets/... に解決される。
	//
	// まだ index.html が書かれていない間は fragment と同じプレースホルダへ
	// 落とす。作った直後に開いて 404 が出るより「書きかけ」だと分かる。
	// そのときは chrome を出すので、CSP も緩めたままにしない。
	if p.Mode == store.ModeStandalone && hasIndexHTML(path) {
		// withHeaders が既に立てた既定の CSP を、この 1 レスポンスだけ差し替える。
		// ヘッダはまだフラッシュされていないので Set で上書きが効く。
		w.Header().Set("Content-Security-Policy", StandaloneCSP)
		http.ServeFile(w, r, filepath.Join(path, "index.html"))
		return
	}

	row := toRow(v)
	d := pageData{
		Title: p.Title,
		Crumb: p.Title,
		Body:  readFragment(path),
		// パンくずのセッション部分はページ一覧へのリンクにする。ページからは
		// ここを通らないと同じセッションの他のページへ戻れない。
		SessionTitle: row.Title,
		SessionURL:   sessionURL(sessionDir),
	}
	// 前後ページ。Pages は連番の昇順に並んでいる。
	for i, q := range row.Pages {
		if q.DirName != pageDir {
			continue
		}
		if i > 0 {
			d.PrevURL = pageURL(sessionDir, row.Pages[i-1].DirName)
		}
		if i+1 < len(row.Pages) {
			d.NextURL = pageURL(sessionDir, row.Pages[i+1].DirName)
		}
	}
	s.render(w, s.pageTmpl, d)
}

// handlePageLegacy は末尾スラッシュの無い旧形式の URL を正規形へ送る。
//
// cc-pages new は既にこの形の URL を出力しており、設計書も例示で固定している。
// ServeMux 自身も「末尾スラッシュ付きだけが登録されている」場合に 307 を返す
// 機能を持つが、それは存在しないページにも無条件で掛かり、「知らない URL は
// 404」という保証を崩す。だからここで明示的に登録し、引けるページに限って
// 恒久リダイレクト (301) する。
func (s *Server) handlePageLegacy(w http.ResponseWriter, r *http.Request) {
	sessionDir, pageDir := r.PathValue("session"), r.PathValue("page")
	if _, _, ok := s.ix.Page(sessionDir, pageDir); !ok {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, pageURL(sessionDir, pageDir), http.StatusMovedPermanently)
}

// pageURL はページへのパスを組み立てる。日本語のディレクトリ名も通る。
//
// 末尾のスラッシュは飾りではない。これがないと、フラグメントが書く相対参照
// (assets/x.png) が 1 階層上に解決されて 404 になり、同一文書内のアンカー
// (#toc) も「別の文書の断片」として扱われてページ内移動にならない。
// <base> で誤魔化すと後者が直らないので、URL 自体を正規形にする。
func pageURL(sessionDir, pageDir string) string {
	return sessionURL(sessionDir) + url.PathEscape(pageDir) + "/"
}

// sessionURL はセッション内ページ一覧へのパスを組み立てる。
func sessionURL(sessionDir string) string {
	return "/p/" + url.PathEscape(sessionDir) + "/"
}

// handleAsset はページディレクトリの assets/ を配信する。
//
// 以前は http.StripPrefix に prefix ("/p/"+session+"/"+page+"/assets/") を
// 文字列結合で渡していた。session/page は r.PathValue から取るのでデコード済み
// (日本語ならその文字自体) だが、StripPrefix はその prefix を r.URL.Path
// (デコード済み) からだけでなく、r.URL.RawPath が空でないときは
// r.URL.EscapedPath() (リクエストされた生のエンコードのまま) からも同じ文字列で
// 剥がそうとする。RawPath は「リクエストされた生のエンコードが、デコード後の値を
// 正準にパーセントエンコードし直した形とバイト単位で一致しない」ときにだけ立つ
// フィールドで、これは url.PathEscape が出す大文字 %XX 以外 — 実ブラウザが
// アドレスバーで使う小文字 %xx など — でリクエストされた瞬間に起きる。
// その形だけ EscapedPath() 側の剥がしに失敗し、StripPrefix はハンドラを素通し
// せず 404 を返していた (ページ本体は開けるのに、そのページの画像だけ死ぬ実バグ)。
//
// ルートの {path...} は既に assets/ の中身をデコード済みで切り出しており、
// prefix を文字列で再構築する必要はそもそも無い。fs.FS を assets/ に根付かせ、
// その値をそのまま渡して開けば、リクエストがどうエンコードされて来たかに
// 依存しなくなる。「StripPrefix + http.Dir の方が単純に見える」と元の文字列
// 結合へ戻さないこと — それがこの関数を壊した張本人。
//
// assets/ の外へ出られないことは http.ServeFileFS 自身が保証する: name
// (r.PathValue("path")) を fs.FS 越しに開く前に r.URL.Path に ".." 要素が
// 無いか確認し、あれば 400 で弾く。加えて fs.FS の実装自体も fs.ValidPath に
// 反する名前 (".." を含む等) を拒む。
//
// それは "../" のような字面のトラバーサルの話で、assets/ の中に置かれた
// シンボリックリンクが外を指すケースはまた別。os.DirFS は「セキュリティ
// 境界ではない」とドキュメントに明記されている通りで、そのリンクは普通に
// 辿って読めてしまう。os.OpenRoot (Go 1.24+) はリンクが root の外を指すと
// 開けなくするので、DirFS ではなくこちらで根付かせる。大した話ではない
// (このサーバは 127.0.0.1 限定で、assets/ にリンクを仕込める側は対象を
// 直接読める立場に既にいる) が、防げるものは防いでおく。
func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	_, dirPath, ok := s.ix.Page(r.PathValue("session"), r.PathValue("page"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(filepath.Join(dirPath, "assets"))
	if err != nil {
		// assets/ を持たないページの方が普通 (何も貼っていないページ)。
		// os.DirFS もこの場合は Open 時に遅延して同じ 404 相当のエラーに
		// なっていたので、ここで先に弾いても外から見た挙動は変わらない。
		http.NotFound(w, r)
		return
	}
	defer func() { _ = root.Close() }() // *os.Root はディレクトリの fd を握るので閉じ忘れないこと
	assets := root.FS()
	// {path...} は "assets/" そのもの (末尾スラッシュ、その先が無い) だと空文字を
	// 返す。io/fs はルート自身を "" ではなく "." で表す契約 (fs.ValidPath("") は
	// false) なので、ここで変換しないと assets.Open("") がエラーになり、
	// ディレクトリ一覧を出すつもりの参照が 500 になる。
	name := r.PathValue("path")
	if name == "" {
		name = "."
	}
	http.ServeFileFS(w, r, assets, name)
}

// render はテンプレートをいったんバッファに組み立ててから w に書く。
//
// w に直接 ExecuteTemplate すると、Content-Type を立てた後で描画が途中失敗した
// 場合に 200 と部分的な HTML が既に書き出されてしまい、続く http.Error が効かず
// 壊れた出力に追記されるだけになる (Task 7 レビュー指摘)。バッファに通すことで、
// 失敗時は w に何も書かずに 500 を返せる。
func (s *Server) render(w http.ResponseWriter, t *template.Template, d pageData) {
	s.renderStatus(w, t, d, http.StatusOK)
}

// renderStatus は render と同じく組み立ててから、code で返す (/s/ の 404 のページ用)。
func (s *Server) renderStatus(w http.ResponseWriter, t *template.Template, d pageData, code int) {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	_, _ = buf.WriteTo(w) // クライアント切断など書き込み側のエラーはもう手当てしようがない
}
