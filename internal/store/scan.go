package store

import (
	"os"
	"path/filepath"
	"sort"
	"time"
)

// PageEntry は走査で見つかった 1 ページ。
type PageEntry struct {
	Page    Page
	DirName string // "0007-notion-callout"
	DirPath string // 絶対パス
}

// SessionEntry は走査で見つかった 1 セッション。
type SessionEntry struct {
	Session Session
	DirName string
	DirPath string
	Pages   []PageEntry // 連番の昇順
	ModTime time.Time   // セッションディレクトリの mtime。差分判定に使う

	// PageModTime は配下のページディレクトリの mtime の最大値。差分判定に使う。
	//
	// セッションディレクトリの mtime はページの追加・削除でしか動かない。
	// skill は cc-pages new が戻った後にページディレクトリへ index.html を書くので、
	// こちらも見ないとその本文が永久に読み直されない。
	PageModTime time.Time

	// Bytes は配下のページディレクトリの合計サイズ。session.json は含まない。
	Bytes int64

	// Status はセッション直下の status.json。無い / 壊れている / 空なら nil。
	Status *Status

	// StatusModTime は status.json の mtime。無ければゼロ値。差分判定に使う。
	//
	// status.json の上書きもセッションディレクトリの mtime を動かさない。
	// cc-pages status は毎回 touch を送るが、届かなかったときに定期走査が
	// 永久に取りこぼさないよう、これも見る。
	StatusModTime time.Time

	// Links はセッション直下の links.json のリンク。無い / 壊れている / 0 件なら nil。
	Links []Link

	// LinksModTime は links.json の mtime。無ければゼロ値。差分判定に使う。
	//
	// cc-pages link は rename で書くのでセッションディレクトリの mtime も動くが、
	// 手で直したとき (その場で上書き) にも取りこぼさないよう、これも見る。
	LinksModTime time.Time

	// Panel はセッション直下の panel.json (cc-pages panel が書いたもの)。無い / 壊れていれば nil。
	Panel map[string]any

	// PanelModTime は panel.json の mtime。無ければゼロ値。差分判定に使う。
	PanelModTime time.Time
}

// Scan は sessionsDir を走査する。
//
// prev を渡すと、mtime が変わっていないセッションは読み直さず prev の結果を
// 使い回す。ファイル監視 (inotify) を持たずに更新を拾うための仕組み。
// 見るのはセッションディレクトリと、その直下のページディレクトリの mtime の
// 両方。ページディレクトリを stat するだけならページ 1 枚の page.json を読み直す
// より安いので、「変わっていないセッションは読み直さない」という狙いは保てる。
// sessionsDir が存在しない場合は空の結果を返し、エラーにしない。
// 壊れた page.json は黙って飛ばす。ページ 1 枚のために一覧全体を落とさない。
func Scan(sessionsDir string, prev map[string]SessionEntry) (map[string]SessionEntry, error) {
	ents, err := os.ReadDir(sessionsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]SessionEntry{}, nil
		}
		return nil, err
	}

	out := make(map[string]SessionEntry, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dirPath := filepath.Join(sessionsDir, e.Name())
		fi, err := os.Stat(dirPath)
		if err != nil {
			continue
		}
		if old, ok := prev[e.Name()]; ok && old.ModTime.Equal(fi.ModTime()) &&
			!maxPageModTime(dirPath).After(old.PageModTime) &&
			statusModTime(dirPath).Equal(old.StatusModTime) &&
			linksModTime(dirPath).Equal(old.LinksModTime) &&
			panelModTime(dirPath).Equal(old.PanelModTime) {
			out[e.Name()] = old
			continue
		}
		out[e.Name()] = readSession(dirPath, e.Name(), fi.ModTime())
	}
	return out, nil
}

// ReadSessionEntry は sessionsDir/dirName の 1 セッションだけを読む。dir が無ければ false。
//
// cc-pages link の知らせを受けた serve が、全体を走査せずにその会話だけを読み直すのに
// 使う。中身は Scan がそのセッションを読み直したときと同じ。
func ReadSessionEntry(sessionsDir, dirName string) (SessionEntry, bool) {
	dirPath := filepath.Join(sessionsDir, dirName)
	fi, err := os.Stat(dirPath)
	if err != nil || !fi.IsDir() {
		return SessionEntry{}, false
	}
	return readSession(dirPath, dirName, fi.ModTime()), true
}

// readSession は 1 セッション分を読み直す。
func readSession(dirPath, dirName string, modTime time.Time) SessionEntry {
	entry := SessionEntry{DirName: dirName, DirPath: dirPath, ModTime: modTime}
	if s, err := ReadSession(dirPath); err == nil {
		entry.Session = s
	}
	if entry.Session.Dir == "" {
		entry.Session.Dir = dirName
	}

	// status.json。mtime は中身を読む前に採る (ページと同じ理由)。
	// 壊れていれば黙って飛ばし、now も next も無いものは「無い」扱いにする。
	entry.StatusModTime = statusModTime(dirPath)
	if s, err := ReadStatus(dirPath); err == nil && !s.Empty() {
		entry.Status = &s
	}

	// links.json。status.json と同じく mtime を先に採り、壊れていれば黙って飛ばす。
	entry.LinksModTime = linksModTime(dirPath)
	if l, err := ReadLinks(dirPath); err == nil && len(l.Links) > 0 {
		entry.Links = l.Links
	}

	// panel.json。ほかと同じく mtime を先に採り、壊れていれば黙って飛ばす
	// (cc-pages panel は読めない JSON を書かないので、手で崩したときにしか起きない)。
	entry.PanelModTime = panelModTime(dirPath)
	if p, err := ReadPanel(dirPath); err == nil {
		entry.Panel = p
	}

	ents, err := os.ReadDir(dirPath)
	if err != nil {
		return entry
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		pagePath := filepath.Join(dirPath, e.Name())
		// mtime は中身を読む前に採る。読んだ後に採ると、読んでいる最中に入った
		// 変更まで「見たことにして」次回の読み直しを取りこぼす。
		if t := pageDirModTime(pagePath); t.After(entry.PageModTime) {
			entry.PageModTime = t
		}
		p, err := ReadPage(pagePath)
		if err != nil {
			continue // 壊れたページは飛ばす
		}
		entry.Pages = append(entry.Pages, PageEntry{Page: p, DirName: e.Name(), DirPath: pagePath})
		entry.Bytes += dirBytes(pagePath)
	}
	sort.Slice(entry.Pages, func(i, j int) bool {
		return entry.Pages[i].Page.ID < entry.Pages[j].Page.ID
	})

	// session.json が無い / 古い場合の補完。ページから最終更新を作る。
	if len(entry.Pages) > 0 {
		last := entry.Pages[len(entry.Pages)-1].Page
		if entry.Session.SessionID == "" {
			entry.Session.SessionID = last.SessionID
		}
		if entry.Session.LastSeen.IsZero() {
			entry.Session.LastSeen = last.CreatedAt
		}
		if entry.Session.FirstSeen.IsZero() {
			entry.Session.FirstSeen = entry.Pages[0].Page.CreatedAt
		}
		if entry.Session.Cwd == "" {
			entry.Session.Cwd = last.Cwd
		}
		if entry.Session.GitBranch == "" {
			entry.Session.GitBranch = last.GitBranch
		}
	}
	return entry
}

// maxPageModTime はセッション直下のページディレクトリの mtime の最大値を返す。
// 読めなければゼロ値を返し、使い回しを妨げない。
func maxPageModTime(dir string) time.Time {
	var newest time.Time
	ents, err := os.ReadDir(dir)
	if err != nil {
		return newest
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if t := pageDirModTime(filepath.Join(dir, e.Name())); t.After(newest) {
			newest = t
		}
	}
	return newest
}

// pageDirModTime はページディレクトリの mtime を返す。読めなければゼロ値。
//
// os.ReadDir の DirEntry.Info は使わない。Windows では、その時刻は親ディレクトリの索引に
// ある写しで、NTFS は遅れて書き換える (FindFirstFile の文書の Remarks)。写しが古いうちに
// 走査すると、ページに index.html が増えたのを見落とし、写しが追いついた次の走査で何も
// 変わっていないのに読み直す。os.Lstat はディレクトリそのものの時刻を返す (Linux・macOS の
// DirEntry.Info も lstat なので、そこでは同じ値)。
func pageDirModTime(path string) time.Time {
	fi, err := os.Lstat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// dirBytes はディレクトリ配下の合計サイズを返す。読めないものは 0 扱い。
//
// 大きさは DirEntry.Info でなく os.Lstat で採る。Windows の列挙が返す大きさは、
// 時刻と同じく遅れることがある (pageDirModTime)。
func dirBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // 読めないものは 0 扱いで飛ばす
		}
		if fi, err := os.Lstat(path); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}

// linksModTime は dir/links.json の mtime を返す。無ければゼロ値 (statusModTime と同じ)。
func linksModTime(dir string) time.Time {
	fi, err := os.Stat(filepath.Join(dir, LinksFileName))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}
