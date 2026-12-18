package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// PanelFileName は会話の panel を置くファイル名 (会話のディレクトリの直下)。
const PanelFileName = "panel.json"

// PanelMediaDir は panel の図を写して置くディレクトリ名 (会話のディレクトリの直下)。
//
// ページのディレクトリ (連番-slug) と並ぶが、page.json を持たないので走査はページと
// 見なさない (壊れたページと同じく飛ばす)。連番の数字で始まらないので、new の連番も
// 狂わない。
const PanelMediaDir = "panel-media"

const (
	// MaxPanelBytes は panel.json の大きさの上限。ふつうは数十 KB で、上限は呼ぶ側の
	// 不具合 (終わらない入力) に引きずられないためだけにある。
	MaxPanelBytes = 4 << 20
	// maxPanelMediaBytes は写す図 1 つの大きさの上限。
	maxPanelMediaBytes = 16 << 20
	// panelLockName は panel.json と panel-media/ を書く間だけ握る lock のファイル名。
	panelLockName = "panel.lock"
)

// panelMediaExts は panel-media/ へ写してよい図の拡張子。serve はこのディレクトリを
// そのまま配るので、図でないファイル (鍵・設定) を間違って写して配らないよう絞る。
var panelMediaExts = map[string]bool{
	".svg": true, ".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

// miniPicLine は markdown の文の、絵だけの行 (ミニ絵) "  ![説明](パス)"。
// herdr-app の pjp-hub-panel と同じく、前の空白はいくつでもよく、後ろに字を続けない。
// パスに空白と括弧を含むものは絵の行と見なさない (panel と同じ)。
var miniPicLine = regexp.MustCompile(`^(\s*!\[[^\]]*\]\()([^()\s]+)(\)\s*)$`)

// PanelInput は cc-pages panel の入力。
type PanelInput struct {
	SessionID string
	// Data は panel.json の中身。
	Data []byte
	// BaseDir は図のパス (image の節の src・ミニ絵) の相対パスを解く基準。
	BaseDir string
}

// PanelResult は panel を書いた結果。
type PanelResult struct {
	URL     string // 会話のトップ (/s/<session_id>/)
	Dir     string // 会話のディレクトリ名。会話が無ければ空
	Media   int    // 写した図の数 (同じ図は 1 つ)
	Missing int    // 写せなかった図の数
	Changed bool   // ディスクを書き換えたか
}

// ParsePanel は panel.json を読む。JSON のオブジェクトでなければ失敗にする。
//
// 数は json.Number のまま持つ (書き戻すときに桁を変えない)。中の節の形は確かめない。
// 知らない type・欄も残す (描く側が、知らない節を壊れない形で出す)。
func ParsePanel(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("panel の JSON を読めない: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("panel の JSON の後ろに余計なものがある")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("panel の JSON はオブジェクト ({…}) でなければならない")
	}
	return m, nil
}

// ReadPanel は dir/panel.json を読む。
func ReadPanel(dir string) (map[string]any, error) {
	b, err := readFile(filepath.Join(dir, PanelFileName))
	if err != nil {
		return nil, err
	}
	return ParsePanel(b)
}

// panelModTime は dir/panel.json の mtime を返す。無ければゼロ値 (statusModTime と同じ)。
func panelModTime(dir string) time.Time {
	fi, err := os.Stat(filepath.Join(dir, PanelFileName))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// SessionTopURL は session id から会話のトップへ送る入口 (/s/<session_id>/) を組み立てる。
func SessionTopURL(baseURL, sessionID string) string {
	return strings.TrimRight(baseURL, "/") + "/s/" + url.PathEscape(sessionID) + "/"
}

// WritePanel は会話の panel を全置換で書く。
//
// 読めない JSON は、ディスクに触る前に失敗にする (前の panel をそのまま残す)。
// 図 (image の節の src と、markdown の文・Q&A の答え・メモの詳細のミニ絵) のパスは
// BaseDir からの相対パスか絶対パスで、panel-media/ へ写し、panel.json の中のパスを
// "panel-media/<名前>" に書き換える。名前は中身の指紋から作るので、同じ名前のまま
// 書き換えた図も新しい名前になり、ブラウザの写しに引っかからない。写せない図
// (無い・大きすぎる・図の拡張子でない) は warn に出してパスをそのまま残す
// (描く側が「図を出せない」と出す)。panel を書けたなら失敗にはしない。
//
// 会話のディレクトリが無ければ new・status と同じ規則で作る。panel-media/ のうち、
// 新しい panel から指していない図は消す。
func WritePanel(root, baseURL string, now time.Time, in PanelInput, warn func(string)) (PanelResult, error) {
	if in.SessionID == "" {
		return PanelResult{}, errors.New("session id が空")
	}
	if err := ValidateSessionID(in.SessionID); err != nil {
		return PanelResult{}, err
	}
	if len(in.Data) > MaxPanelBytes {
		return PanelResult{}, fmt.Errorf("panel の JSON が大きすぎる (%d バイトまで)", MaxPanelBytes)
	}
	panel, err := ParsePanel(in.Data)
	if err != nil {
		return PanelResult{}, err
	}
	res := PanelResult{URL: SessionTopURL(baseURL, in.SessionID)}

	// 図を先に読む (ディスクに書く前に、写すものを決める)。
	media := map[string][]byte{} // panel-media/ の中の名前 → 中身
	resolve := func(ref string) (string, bool) {
		name, b, err := loadPanelMedia(in.BaseDir, ref)
		if err != nil {
			warn(fmt.Sprintf("図を写せない (%s): %v", ref, err))
			res.Missing++
			return "", false
		}
		media[name] = b
		return PanelMediaDir + "/" + name, true
	}
	rewritePanelMedia(panel, resolve)
	res.Media = len(media)

	out, err := json.MarshalIndent(panel, "", "  ")
	if err != nil {
		return PanelResult{}, err
	}

	sessionsDir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o700); err != nil {
		return PanelResult{}, err
	}
	name, err := findOrMakeSessionDir(sessionsDir, in.SessionID, now)
	if err != nil {
		return PanelResult{}, err
	}
	res.Dir = name
	sessionPath := filepath.Join(sessionsDir, name)

	unlock, err := lockFile(filepath.Join(sessionPath, panelLockName), lockTimeout)
	if err != nil {
		return PanelResult{}, err
	}
	defer unlock()

	mediaPath := filepath.Join(sessionPath, PanelMediaDir)
	if len(media) > 0 {
		if err := os.MkdirAll(mediaPath, 0o700); err != nil {
			return PanelResult{}, err
		}
	}
	for n, b := range media {
		p := filepath.Join(mediaPath, n)
		if _, err := os.Stat(p); err == nil {
			continue // 名前は中身の指紋なので、あれば同じ中身
		}
		if err := writeFileAtomic(p, b, 0o600); err != nil {
			return PanelResult{}, err
		}
	}
	// panel.json は図の後に書く (読み直した serve が、まだ無い図を指さないように)。
	if err := writeFileAtomic(filepath.Join(sessionPath, PanelFileName), append(out, '\n'), 0o600); err != nil {
		return PanelResult{}, err
	}
	prunePanelMedia(mediaPath, media, warn)
	if err := touchSession(sessionPath, name, in.SessionID, now); err != nil {
		return PanelResult{}, err
	}
	res.Changed = true
	return res, nil
}

// ClearPanel は会話の panel (panel.json と panel-media/) を消す。
//
// 会話のディレクトリが無い・panel が無ければ何もしない (Changed は false)。
func ClearPanel(root, baseURL string, now time.Time, sessionID string) (PanelResult, error) {
	if sessionID == "" {
		return PanelResult{}, errors.New("session id が空")
	}
	if err := ValidateSessionID(sessionID); err != nil {
		return PanelResult{}, err
	}
	res := PanelResult{URL: SessionTopURL(baseURL, sessionID)}
	sessionsDir := filepath.Join(root, "sessions")
	name, ok := FindSessionDir(sessionsDir, sessionID)
	if !ok {
		return res, nil
	}
	res.Dir = name
	sessionPath := filepath.Join(sessionsDir, name)

	unlock, err := lockFile(filepath.Join(sessionPath, panelLockName), lockTimeout)
	if err != nil {
		return PanelResult{}, err
	}
	defer unlock()

	err = os.Remove(filepath.Join(sessionPath, PanelFileName))
	switch {
	case err == nil:
		res.Changed = true
	case !errors.Is(err, os.ErrNotExist):
		return PanelResult{}, err
	}
	if _, err := os.Stat(filepath.Join(sessionPath, PanelMediaDir)); err == nil {
		if err := os.RemoveAll(filepath.Join(sessionPath, PanelMediaDir)); err != nil {
			return PanelResult{}, err
		}
		res.Changed = true
	}
	if res.Changed {
		if err := touchSession(sessionPath, name, sessionID, now); err != nil {
			return PanelResult{}, err
		}
	}
	return res, nil
}

// rewritePanelMedia は panel の中の図のパスを resolve で書き換える。
//
// 見るのは herdr-app の pjp-hub-panel が図を読む所と同じ: image の節の src と、
// markdown の節の text・Q&A の項目の a・メモの項目の detail の絵だけの行。
// resolve が false を返したパスは書き換えない。
func rewritePanelMedia(panel map[string]any, resolve func(string) (string, bool)) {
	secs, _ := panel["sections"].([]any)
	for _, s := range secs {
		sec, ok := s.(map[string]any)
		if !ok {
			continue
		}
		switch sec["type"] {
		case "image":
			if src, ok := sec["src"].(string); ok && isLocalMediaRef(src) {
				if p, ok := resolve(src); ok {
					sec["src"] = p
				}
			}
		case "markdown":
			rewriteMiniPics(sec, "text", resolve)
		case "qa":
			rewriteItems(sec, "a", resolve)
		case "memo":
			rewriteItems(sec, "detail", resolve)
		}
	}
}

func rewriteItems(sec map[string]any, key string, resolve func(string) (string, bool)) {
	items, _ := sec["items"].([]any)
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			rewriteMiniPics(m, key, resolve)
		}
	}
}

// rewriteMiniPics は m[key] の markdown の、絵だけの行のパスを書き換える。
// ``` や ~~~ で囲んだコードの中の行は絵にしない (panel と同じ)。
func rewriteMiniPics(m map[string]any, key string, resolve func(string) (string, bool)) {
	text, ok := m[key].(string)
	if !ok || !strings.Contains(text, "![") {
		return
	}
	lines := strings.Split(text, "\n")
	fence := ""
	changed := false
	for i, line := range lines {
		if f := fenceMarker(line); f != "" {
			switch {
			case fence == "":
				fence = f
			case strings.HasPrefix(f, fence[:1]):
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		g := miniPicLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if g == nil || !isLocalMediaRef(g[2]) {
			continue
		}
		if p, ok := resolve(g[2]); ok {
			lines[i] = g[1] + p + g[3]
			changed = true
		}
	}
	if changed {
		m[key] = strings.Join(lines, "\n")
	}
}

// fenceMarker は行がコードの囲み (``` か ~~~) なら、その印を返す。
func fenceMarker(line string) string {
	t := strings.TrimSpace(line)
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(t, f) {
			return f
		}
	}
	return ""
}

// isLocalMediaRef は、ref がファイルのパス (URL でない) かを返す。
func isLocalMediaRef(ref string) bool {
	if strings.TrimSpace(ref) == "" {
		return false
	}
	if strings.HasPrefix(ref, "data:") || strings.Contains(ref, "://") {
		return false
	}
	return true
}

// loadPanelMedia は図 ref を読み、panel-media/ の中の名前と中身を返す。
func loadPanelMedia(baseDir, ref string) (string, []byte, error) {
	p := ref
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, filepath.FromSlash(ref))
	}
	ext := strings.ToLower(filepath.Ext(p))
	if !panelMediaExts[ext] {
		return "", nil, fmt.Errorf("図の拡張子でない (%s のどれか)", "svg・png・jpg・jpeg・gif・webp")
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", nil, errors.New("ファイルが無い")
	}
	if !fi.Mode().IsRegular() {
		return "", nil, errors.New("ふつうのファイルでない")
	}
	if fi.Size() > maxPanelMediaBytes {
		return "", nil, fmt.Errorf("大きすぎる (%d バイトまで)", maxPanelMediaBytes)
	}
	b, err := readFile(p)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(b)
	base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	return hex.EncodeToString(sum[:6]) + "-" + safeMediaName(base) + ext, b, nil
}

// safeMediaName は図の名前を、URL とファイル名にそのまま使える字だけにする。
func safeMediaName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
		if b.Len() >= 40 {
			break
		}
	}
	if b.Len() == 0 {
		return "img"
	}
	return b.String()
}

// ValidPanelMediaName は panel-media/ の中の名前として配ってよい形かを返す
// (safeMediaName と loadPanelMedia が作る形。ディレクトリの外へ出る名前を弾く)。
func ValidPanelMediaName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '-' || r == '_' || r == '.'
		if !ok {
			return false
		}
	}
	return panelMediaExts[strings.ToLower(filepath.Ext(name))]
}

// prunePanelMedia は panel-media/ のうち、keep に無い図を消す。消せなくても panel は
// 書けているので、warn に出すだけにする。
func prunePanelMedia(dir string, keep map[string][]byte, warn func(string)) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if _, ok := keep[e.Name()]; ok || e.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			warn(fmt.Sprintf("前の図を消せない (%s): %v", e.Name(), err))
		}
	}
	if len(keep) == 0 {
		_ = os.Remove(dir) // 空なら消す。消せなくてもよい
	}
}
