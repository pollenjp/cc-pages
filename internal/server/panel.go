package server

import (
	"encoding/json"
	"html"
	"html/template"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pollenjp/cc-pages/internal/index"
	"github.com/pollenjp/cc-pages/internal/store"
)

// 会話のトップページの panel の節 (cc-pages panel が書いた panel.json)。
//
// panel.json の形は herdr-app の mod pjp-hub-panel と同じ (ハブの Claude が同じ書き方で
// 書く)。ここはそれを読むだけで描く。押して返す仕組み (問いの送信・段の answer・節の ×)
// は持たず、押せない見た目で出す。panel.json は手で崩れうるので、どの欄も型を確かめて
// 読み、形の違うものは空として出す (落ちない)。知らない type の節は、題と生の JSON を
// 畳んで出す。

// panelView はテンプレートに渡す panel。
type panelView struct {
	Title     string
	Updated   string
	Questions []questionView
	Sections  []sectionView
}

type questionView struct {
	Short   string
	Title   string
	Body    template.HTML
	Options []optionView
}

type optionView struct {
	Label       string
	Desc        string
	Answer      string
	Recommended bool
}

// sectionView は panel の節 1 つ。Type で中身の欄が分かれる。
type sectionView struct {
	Key   string // 開け閉めを覚える鍵 (data-key)
	Type  string
	Title string
	Open  bool
	Done  bool
	Count int // Q&A・メモの項目の数 (題の後ろに出す)

	Text    template.HTML // markdown
	QA      []qaItemView
	Memo    []memoItemView
	Work    []*workRowView // 関連でない根の行
	Related []*workRowView // related の根の行
	Flow    []flowRowView
	Rows    []listRowView // tickets・prs
	Image   *imageView
	Raw     string // 知らない type の生の JSON
}

type qaItemView struct {
	Key  string
	Q    string
	At   string
	A    template.HTML
	Open bool
}

type memoItemView struct {
	Key    string
	Label  string
	Value  string
	Href   string // kind が url で http(s) のとき
	Kind   string
	At     string
	Detail template.HTML
	Open   bool
}

type chipView struct {
	Text  string
	Class string
}

type stepView struct {
	Label  string
	State  string // done・active・todo・blocked。知らない値は字のまま (色は付かない)
	Answer string // ユーザーの番の段 (押せない。答えを title に出す)
	Mine   bool   // answer か choices がある (ユーザーの番)
}

type workRowView struct {
	Key      string
	Kind     string
	Source   string
	ID       string
	Title    string
	Href     string
	Chips    []chipView
	Who      string
	Steps    []stepView
	Note     string
	Children []*workRowView
	Foldable bool
	Open     bool
	Done     bool
	PRCount  string // 畳んだ済んだ行に添える PR の数
	prState  string // PR の行の state (小文字)
}

type flowRowView struct {
	Key   string
	Label string
	Sub   string
	Steps []stepView
	Done  bool
}

type listRowView struct {
	Key   string
	ID    string
	Title string
	Href  string
	Chips []chipView
	Note  string
	Done  bool
}

type imageView struct {
	Src     string // 配る URL。出せなければ空
	Reason  string // 出せないわけ
	Width   float64
	Height  float64
	Caption string
	Marks   template.HTML // 図の上に重ねる動き (SVG)
}

// buildPanel は panel.json を描く形にする。panel が無ければ nil。
func buildPanel(v index.SessionView) *panelView {
	if v.Panel == nil {
		return nil
	}
	p := v.Panel
	media := panelMediaFunc(v)
	out := &panelView{Title: str(p["title"]), Updated: str(p["updated"])}
	for _, q := range arr(p["questions"]) {
		qm := obj(q)
		qv := questionView{Short: str(qm["short"]), Title: str(qm["title"]), Body: renderMarkdown(str(qm["body"]), nil)}
		for _, o := range arr(qm["options"]) {
			om := obj(o)
			qv.Options = append(qv.Options, optionView{
				Label: str(om["label"]), Desc: str(om["desc"]), Answer: str(om["answer"]),
				Recommended: om["recommended"] == true,
			})
		}
		out.Questions = append(out.Questions, qv)
	}
	seen := map[string]int{}
	for i, s := range arr(p["sections"]) {
		out.Sections = append(out.Sections, buildSection(obj(s), s, i, seen, media))
	}
	return out
}

func buildSection(m map[string]any, raw any, idx int, seen map[string]int, media mdImageFunc) sectionView {
	typ := str(m["type"])
	sv := sectionView{Type: typ, Title: str(m["title"])}
	// 鍵は id。id の無い節は type と title と、前に同じ type と title が出た回数
	// (pjp-hub-panel と同じ考え。前に節を足しても、題が同じでなければずれない)。
	if id := str(m["id"]); id != "" {
		sv.Key = "s:" + id
	} else {
		k := typ + ":" + sv.Title
		sv.Key = "s@" + k + "#" + strconv.Itoa(seen[k])
		seen[k]++
	}
	sv.Done = m["done"] == true
	sv.Open = !sv.Done && !truthy(m["collapsed"])
	if m == nil {
		sv.Type = "unknown"
	}

	switch typ {
	case "markdown":
		sv.Text = renderMarkdown(str(m["text"]), media)
	case "qa":
		items := arr(m["items"])
		for i, it := range items {
			im := obj(it)
			open := i == 0
			if b, ok := im["open"].(bool); ok {
				open = b
			}
			sv.QA = append(sv.QA, qaItemView{
				Key: sv.Key + "/" + itemKey(im, i), Q: str(im["q"]), At: str(im["at"]),
				A: renderMarkdown(str(im["a"]), media), Open: open,
			})
		}
		sv.Count = len(sv.QA)
	case "memo":
		for i, it := range arr(m["items"]) {
			im := obj(it)
			mv := memoItemView{
				Key: sv.Key + "/" + itemKey(im, i), Label: str(im["label"]),
				Value: strings.TrimSpace(str(im["value"])), At: str(im["at"]),
			}
			mv.Kind = memoKind(str(im["kind"]), mv.Value)
			if mv.Kind == "url" && isHTTPURL(mv.Value) {
				mv.Href = mv.Value
			}
			if d := str(im["detail"]); strings.TrimSpace(d) != "" {
				mv.Detail = renderMarkdown(d, media)
				mv.Open, _ = im["open"].(bool)
			}
			sv.Memo = append(sv.Memo, mv)
		}
		sv.Count = len(sv.Memo)
	case "work":
		for i, r := range arr(m["rows"]) {
			row := buildWorkRow(obj(r), sv.Key, i)
			if obj(r)["related"] == true {
				sv.Related = append(sv.Related, row)
			} else {
				sv.Work = append(sv.Work, row)
			}
		}
	case "flow":
		for i, r := range arr(m["rows"]) {
			rm := obj(r)
			fv := flowRowView{Key: sv.Key + "/" + itemKey(rm, i), Label: str(rm["label"]), Sub: str(rm["sub"]), Steps: buildSteps(rm["steps"])}
			fv.Done = allDone(fv.Steps)
			sv.Flow = append(sv.Flow, fv)
		}
	case "tickets", "prs":
		for i, r := range arr(m["rows"]) {
			rm := obj(r)
			lv := listRowView{Key: sv.Key + "/" + itemKey(rm, i), ID: str(rm["id"]), Title: str(rm["title"]), Note: strings.TrimSpace(str(rm["note"]))}
			if u := str(rm["url"]); isHTTPURL(u) {
				lv.Href = u
			}
			if typ == "tickets" {
				st := str(rm["status"])
				lv.Chips = appendChip(lv.Chips, st, ticketStatusClass(st))
				lv.Done = isDoneStatus(st)
			} else {
				st := str(rm["state"])
				lv.Chips = appendChip(lv.Chips, st, prStateClass(st))
				lv.Chips = appendCI(lv.Chips, str(rm["ci"]))
				lv.Done = isDonePR(st)
			}
			sv.Rows = append(sv.Rows, lv)
		}
	case "image":
		sv.Image = buildImage(m, media)
	default:
		sv.Type = "unknown"
		// < > & を < などにせず、字のまま出す (テンプレートが escape する)。
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(raw); err != nil {
			buf.Reset()
			buf.WriteString("(JSON にできない)")
		}
		sv.Raw = strings.TrimSpace(buf.String())
		if sv.Title == "" {
			sv.Title = "(type " + typ + ")"
		}
		sv.Open = false
	}
	return sv
}

func itemKey(m map[string]any, i int) string {
	if id := str(m["id"]); id != "" {
		return id
	}
	return "#" + strconv.Itoa(i)
}

// buildWorkRow は進み具合の木の行を作る。
func buildWorkRow(m map[string]any, parent string, i int) *workRowView {
	kind := strings.ToLower(str(m["kind"]))
	switch kind {
	case "":
		kind = "ticket"
	case "issue":
		kind = "task"
	case "ticket", "task", "pr", "item":
	default:
		kind = "item"
	}
	r := &workRowView{
		Kind: kind, Source: str(m["source"]), ID: str(m["id"]), Title: str(m["title"]),
		Who: str(m["who"]), Note: strings.TrimSpace(str(m["note"])), Steps: buildSteps(m["steps"]),
	}
	r.Key = parent + "/" + itemKey(m, i)
	if u := str(m["url"]); isHTTPURL(u) {
		r.Href = u
	}
	status := str(m["status"])
	switch kind {
	case "ticket":
		r.Chips = appendChip(r.Chips, status, ticketStatusClass(status))
	case "task":
		if status == "" {
			status = str(m["state"])
		}
		r.Chips = appendChip(r.Chips, status, taskStatusClass(status))
	case "pr":
		r.prState = strings.ToLower(strings.TrimSpace(str(m["state"])))
		r.Chips = appendChip(r.Chips, str(m["state"]), prStateClass(str(m["state"])))
		r.Chips = appendCI(r.Chips, str(m["ci"]))
	}
	for j, c := range arr(m["children"]) {
		r.Children = append(r.Children, buildWorkRow(obj(c), r.Key, j))
	}
	r.Foldable = len(r.Steps) > 0 || len(r.Children) > 0 || r.Note != ""

	moving := rowMoving(r, m)
	switch kind {
	case "ticket":
		r.Done = !moving && isDoneStatus(status)
	case "pr":
		r.Done = !moving && isDonePR(str(m["state"]))
	case "task":
		if b, ok := m["done"].(bool); ok {
			r.Done = b && !moving
		} else {
			r.Done = !moving && taskDoneWords[strings.ToLower(strings.TrimSpace(status))]
		}
	default:
		r.Done = !moving && allDone(r.Steps)
	}
	r.Open = !r.Done
	if r.Done {
		r.PRCount = prCount(r)
	}
	return r
}

// rowMoving は行の下 (自分の段と、深さを問わず子) に動いているもの (active か blocked の
// 段・open か draft の PR) があるかを返す。
func rowMoving(r *workRowView, m map[string]any) bool {
	for _, s := range r.Steps {
		if s.State == "active" || s.State == "blocked" {
			return true
		}
	}
	children := arr(m["children"])
	for j, c := range r.Children {
		cm := obj(children[j])
		if c.Kind == "pr" {
			st := strings.ToLower(str(cm["state"]))
			if st == "open" || st == "draft" {
				return true
			}
		}
		if rowMoving(c, cm) {
			return true
		}
	}
	return false
}

// prCount は下 (深さを問わず) の PR の数を state ごとに数えた字 (「PR 3 本 merged」)。
func prCount(r *workRowView) string {
	order := []string{}
	n := map[string]int{}
	total := 0
	var walk func(rows []*workRowView)
	walk = func(rows []*workRowView) {
		for _, c := range rows {
			if c.Kind == "pr" {
				total++
				st := c.prState
				if _, ok := n[st]; !ok {
					order = append(order, st)
				}
				n[st]++
			}
			walk(c.Children)
		}
	}
	walk(r.Children)
	if total == 0 {
		return ""
	}
	var parts []string
	for _, st := range order {
		if st == "" {
			parts = append(parts, strconv.Itoa(n[st])+" 本")
			continue
		}
		parts = append(parts, strconv.Itoa(n[st])+" 本 "+st)
	}
	return "PR " + strings.Join(parts, "・")
}

func buildSteps(v any) []stepView {
	var out []stepView
	for _, s := range arr(v) {
		sm := obj(s)
		st := stepView{Label: str(sm["label"]), State: str(sm["state"]), Answer: str(sm["answer"])}
		st.Mine = st.Answer != "" || len(arr(sm["choices"])) > 0
		if st.Answer == "" {
			var labels []string
			for _, c := range arr(sm["choices"]) {
				labels = append(labels, str(obj(c)["label"]))
			}
			st.Answer = strings.Join(labels, " / ")
		}
		out = append(out, st)
	}
	return out
}

func allDone(steps []stepView) bool {
	if len(steps) == 0 {
		return false
	}
	for _, s := range steps {
		if s.State != "done" {
			return false
		}
	}
	return true
}

func appendChip(chips []chipView, text, class string) []chipView {
	if strings.TrimSpace(text) == "" {
		return chips
	}
	return append(chips, chipView{Text: text, Class: class})
}

func appendCI(chips []chipView, ci string) []chipView {
	switch strings.ToLower(strings.TrimSpace(ci)) {
	case "":
		return chips
	case "pass":
		return append(chips, chipView{Text: "CI ✓", Class: "ci ok"})
	case "fail":
		return append(chips, chipView{Text: "CI ✗", Class: "ci blocked"})
	case "pending":
		return append(chips, chipView{Text: "CI …", Class: "ci working"})
	default:
		return append(chips, chipView{Text: "CI " + ci, Class: "ci muted"})
	}
}

// 札の色の名前 (CSS の .chip.<名前>)。pjp-hub-panel の札の色と同じ割り当て。
func ticketStatusClass(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "todo":
		return "muted"
	case "in progress":
		return "working"
	case "in review":
		return "accent"
	case "done":
		return "ok"
	case "canceled", "cancelled":
		return "dim"
	case "blocked":
		return "blocked"
	}
	return "muted"
}

func prStateClass(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "open":
		return "ok"
	case "draft":
		return "muted"
	case "merged":
		return "merged"
	case "closed":
		return "blocked"
	}
	return "muted"
}

func taskStatusClass(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "open", "done", "closed", "completed", "resolved", "fixed", "merged":
		return "ok"
	case "in progress", "doing", "active", "working", "in_progress":
		return "working"
	case "in review", "review", "in_review":
		return "accent"
	case "canceled", "cancelled", "wontfix", "won't fix", "not planned", "not_planned", "duplicate":
		return "dim"
	case "blocked", "on hold", "on_hold":
		return "blocked"
	}
	return "muted"
}

var taskDoneWords = map[string]bool{
	"done": true, "closed": true, "completed": true, "resolved": true, "fixed": true, "merged": true,
	"canceled": true, "cancelled": true, "wontfix": true, "won't fix": true, "not planned": true,
	"not_planned": true, "duplicate": true, "完了": true, "終了": true, "クローズ": true, "解決済み": true,
}

func isDoneStatus(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "done", "canceled", "cancelled":
		return true
	}
	return false
}

func isDonePR(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "merged", "closed":
		return true
	}
	return false
}

// memoKind はメモの値の種類 (url・path・text)。kind が無い・知らない値なら値から決める。
func memoKind(kind, value string) string {
	switch kind {
	case "url", "path", "text":
		return kind
	}
	switch {
	case isHTTPURL(value):
		return "url"
	case winPath.MatchString(value), strings.HasPrefix(value, "/"), strings.HasPrefix(value, "~/"):
		return "path"
	}
	return "text"
}

var winPath = regexp.MustCompile(`^(?:[A-Za-z]:[\\/]|\\\\)`)

// panelMediaFunc は panel の図のパス ("panel-media/<名前>") を、配る URL にする関数を返す。
func panelMediaFunc(v index.SessionView) mdImageFunc {
	return func(p string) (string, string, bool) {
		name, ok := strings.CutPrefix(p, store.PanelMediaDir+"/")
		if !ok {
			return "", "図を写せなかった (" + p + ")。cc-pages panel の警告を見る", false
		}
		if !store.ValidPanelMediaName(name) {
			return "", "図の名前が違う (" + p + ")", false
		}
		if _, err := os.Stat(filepath.Join(v.DirPath, store.PanelMediaDir, name)); err != nil {
			return "", "図が無い (" + p + ")", false
		}
		return sessionURL(v.DirName) + store.PanelMediaDir + "/" + url.PathEscape(name), "", true
	}
}

// buildImage は図の節を作る。
func buildImage(m map[string]any, media mdImageFunc) *imageView {
	iv := &imageView{Caption: str(m["caption"]), Width: num(m["width"]), Height: num(m["height"])}
	if iv.Width <= 0 || iv.Height <= 0 {
		iv.Width, iv.Height = 520, 300
	}
	src, reason, ok := media(str(m["src"]))
	if !ok {
		iv.Reason = reason
		return iv
	}
	iv.Src = src
	iv.Marks = buildMarks(arr(m["marks"]), iv.Width, iv.Height)
	return iv
}

var hexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

// markColor は mark の色を、SVG にそのまま書ける字にする。theme の名前は CSS の変数へ。
func markColor(v any, def string) string {
	s := strings.TrimSpace(str(v))
	if hexColor.MatchString(s) {
		return s
	}
	switch s {
	case "accent":
		return "var(--accent)"
	case "ok":
		return "var(--ok-line)"
	case "warn":
		return "var(--warn-line)"
	case "blocked":
		return "var(--diff-del-line)"
	case "muted":
		return "var(--muted)"
	}
	return def
}

// markPeriod は pulse・dot の 1 往復のミリ秒。pjp-hub-panel と同じく、0 より大きい数は
// 100〜86400000 に収め、ほかは既定。
func markPeriod(v any, def float64) float64 {
	f, ok := numOK(v)
	if !ok || f <= 0 {
		return def
	}
	return math.Min(math.Max(f, 100), 86400000)
}

// buildMarks は marks (点滅する枠・流れる点・行き来する点・字) を、図に重ねる SVG にする。
// 動きは SMIL で付ける (CSP は script を止めるが、SVG の animate は止めない)。
func buildMarks(marks []any, w, h float64) template.HTML {
	if len(marks) == 0 {
		return ""
	}
	f := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	var b strings.Builder
	b.WriteString(`<svg class="marks" viewBox="0 0 ` + f(w) + ` ` + f(h) + `" preserveAspectRatio="none" aria-hidden="true">`)
	for _, mk := range marks {
		m := obj(mk)
		if m == nil {
			continue
		}
		switch str(m["kind"]) {
		case "pulse":
			col := markColor(m["color"], "#e5c07b")
			dur := f(markPeriod(m["period"], 1600)/1000) + "s"
			b.WriteString(`<rect x="` + f(num(m["x"])) + `" y="` + f(num(m["y"])) + `" width="` + f(num(m["w"])) +
				`" height="` + f(num(m["h"])) + `" rx="` + f(num(m["radius"])) + `" fill="none" stroke-width="2" style="stroke:` + col +
				`"><animate attributeName="opacity" values="1;0.15;1" dur="` + dur + `" repeatCount="indefinite"/></rect>`)
		case "flow", "dot":
			x1, y1, x2, y2 := num(m["x1"]), num(m["y1"]), num(m["x2"]), num(m["y2"])
			col := markColor(m["color"], "#61afef")
			path := "M" + f(x1) + " " + f(y1) + " L" + f(x2) + " " + f(y2)
			var anim string
			if str(m["kind"]) == "flow" {
				speed, ok := numOK(m["speed"])
				if !ok || speed <= 0 {
					speed = 40
				}
				dist := math.Hypot(x2-x1, y2-y1)
				ms := math.Min(math.Max(dist/speed*1000, 100), 86400000)
				anim = `<animateMotion dur="` + f(ms/1000) + `s" repeatCount="indefinite" path="` + path + `"/>`
				b.WriteString(`<line x1="` + f(x1) + `" y1="` + f(y1) + `" x2="` + f(x2) + `" y2="` + f(y2) +
					`" stroke-width="1" stroke-dasharray="3 3" style="stroke:` + col + `;opacity:.5"/>`)
			} else {
				dur := f(markPeriod(m["period"], 2200)/1000) + "s"
				anim = `<animateMotion dur="` + dur + `" repeatCount="indefinite" path="` + path +
					`" keyPoints="0;1;0" keyTimes="0;0.5;1" calcMode="linear"/>`
			}
			r := num(m["size"]) / 2
			if r <= 0 {
				r = 4
			}
			b.WriteString(`<circle class="moving" r="` + f(r) + `" style="fill:` + col + `">` + anim + `</circle>`)
		case "label":
			size := num(m["size"])
			if size <= 0 {
				size = 12
			}
			b.WriteString(`<text x="` + f(num(m["x"])) + `" y="` + f(num(m["y"])) + `" font-size="` + f(size) +
				`" style="fill:` + markColor(m["color"], "var(--fg)") + `">` + html.EscapeString(str(m["text"])) + `</text>`)
		}
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// --- panel.json の欄を型を確かめて読む小さな道具 ---

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

// str は字・数・真偽を字にする。ほか (オブジェクト・null) は空。
func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	return ""
}

func numOK(v any) (float64, bool) {
	var f float64
	var err error
	switch t := v.(type) {
	case json.Number:
		f, err = t.Float64()
	case float64:
		f = t
	case string:
		f, err = strconv.ParseFloat(strings.TrimSpace(t), 64)
	default:
		return 0, false
	}
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func num(v any) float64 {
	f, _ := numOK(v)
	return f
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case nil:
		return false
	case string:
		return t != ""
	case json.Number:
		f, _ := t.Float64()
		return f != 0
	}
	return true
}
