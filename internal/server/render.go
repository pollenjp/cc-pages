package server

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"time"

	"github.com/pollenjp/cc-pages/internal/index"
	"github.com/pollenjp/cc-pages/internal/web"
)

// sessionRow は一覧に出す 1 セッション。テンプレートに渡す形。
type sessionRow struct {
	DirName   string
	Title     string
	Cwd       string
	GitBranch string
	PageCount int
	LinkCount int
	Bytes     int64
	LastSeen  time.Time
	Pages     []pageRow
	Status    *statusRow // 無ければ nil。session.html が {{with}} で分岐する
}

// statusRow はセッションの「現在の状況」。テンプレートに渡す形。
//
// 項目は素の string のまま渡す。フラグメント (index.html) は template.HTML で
// 信頼するが、こちらは html/template に普通にエスケープさせる。
type statusRow struct {
	Now       []string
	Next      []string
	UpdatedAt time.Time
}

// pageRow はセッション内の 1 ページ。テンプレートに渡す形。
//
// 索引の PageView にはこれ以外のフィールド (ID / Tags / Mode / DirPath) も
// あるが、テンプレートが読むものだけを写す。
type pageRow struct {
	DirName   string
	Title     string
	Summary   string
	CreatedAt time.Time
}

// pageData は全テンプレートに渡す共通の形。
type pageData struct {
	Title      string
	Crumb      string
	Query      string
	ShowSearch bool
	Sessions   []sessionRow
	Session    *sessionRow
	Body       template.HTML
	PrevURL    string
	NextURL    string
	// パンくずのセッション部分。ページ表示のときだけ入る。
	SessionTitle string
	SessionURL   string
	// Links は会話のトップページの「リンク」の節。リンクが無ければ nil。
	Links *linkSection
	// Panel は会話のトップページの panel の節。panel.json が無ければ nil。
	Panel *panelView
	// Version は会話のトップページを描いたときの版 (開いたタブが読み直すかを決める)。
	Version string
	// Refresh が正なら、その秒数ごとにページを読み直す (/s/ で会話がまだ無いとき)。
	Refresh int
}

// toRow は索引のビューをテンプレート用の形に写す。
func toRow(v index.SessionView) sessionRow {
	r := sessionRow{
		DirName: v.DirName, Title: v.Title, Cwd: v.Cwd, GitBranch: v.GitBranch,
		PageCount: v.PageCount, LinkCount: v.LinkCount, Bytes: v.Bytes, LastSeen: v.LastSeen,
	}
	for _, p := range v.Pages {
		r.Pages = append(r.Pages, pageRow{
			DirName: p.DirName, Title: p.Title,
			Summary: p.Summary, CreatedAt: p.CreatedAt,
		})
	}
	if v.Status != nil {
		r.Status = &statusRow{Now: v.Status.Now, Next: v.Status.Next, UpdatedAt: v.Status.UpdatedAt}
	}
	return r
}

// humanBytes は 2048 を "2.0 KB" のような形にする。
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

// templateFuncs はテンプレートから使える関数。
var templateFuncs = template.FuncMap{
	"humanBytes": humanBytes,
	"inc":        func(i int) int { return i + 1 },
}

// parseTemplate は layout と body のテンプレート (と、それが使う部品) を組み合わせて返す。
func parseTemplate(files ...string) *template.Template {
	return template.Must(template.New("layout").Funcs(templateFuncs).
		ParseFS(web.Templates, append([]string{"layout.html"}, files...)...))
}

// hasIndexHTML はページディレクトリに index.html が書かれているかを返す。
func hasIndexHTML(dirPath string) bool {
	fi, err := os.Stat(filepath.Join(dirPath, "index.html"))
	return err == nil && fi.Mode().IsRegular()
}

// readFragment はページディレクトリの index.html を読む。
//
// フラグメントは信頼された入力 (自分の CC が書いたもの) なので、テンプレートでは
// エスケープせずそのまま埋める。外部への通信は CSP で止める。
// cc-pages new の直後はまだ書かれていないので、その場合はプレースホルダを返す。
// ここで 500 を返すと「作った直後に開いたら壊れている」ことになる。
//
// 唯一の書き換えが <pre class="diff"> の着色 (diff.go)。書き手に 1 行ずつ
// span を巻かせない代わりに、ここで機械的に巻く。
func readFragment(dirPath string) template.HTML {
	b, err := os.ReadFile(filepath.Join(dirPath, "index.html"))
	if err != nil {
		return template.HTML(`<p class="empty">このページの内容はまだ書かれていません。</p>`)
	}
	return template.HTML(colorizeDiffs(b))
}
