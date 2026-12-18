package server

import (
	"html"
	"html/template"
	"regexp"
	"strconv"
	"strings"
)

// panel の markdown (markdown の節の text・問いの body・Q&A の答え・メモの詳細) を HTML にする。
//
// 書くのはハブの Claude で、herdr-app の pjp-hub-panel (TextView) で読める範囲を出せれば
// よい: 段落・見出し・箇条書き (入れ子・番号)・コードの囲み・太字・取り消し線・code の
// span・リンク・絵だけの行 (ミニ絵)。字はすべて escape し、HTML は通さない。リンクに
// するのは http と https の URL だけ (pjp-hub-panel と同じ)。

// mdImageFunc はミニ絵のパスを、配る URL に替える。出せなければ ok が false で、
// reason に出せないわけを返す。
type mdImageFunc func(path string) (src string, reason string, ok bool)

var (
	mdListItem = regexp.MustCompile(`^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$`)
	mdHeading  = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdImage    = regexp.MustCompile(`^(\s*)!\[([^\]]*)\]\(([^()\s]+)\)\s*$`)
)

type mdList struct {
	indent  int
	ordered bool
}

// renderMarkdown は text を HTML にする。
func renderMarkdown(text string, img mdImageFunc) template.HTML {
	var b strings.Builder
	var lists []mdList // 開いている箇条書き (外から内へ)
	para := false      // <p> を開いているか (箇条書きの外)
	fence := ""        // 開いているコードの囲みの印

	closePara := func() {
		if para {
			b.WriteString("</p>\n")
			para = false
		}
	}
	closeLists := func(toIndent int) {
		for len(lists) > 0 && lists[len(lists)-1].indent > toIndent {
			l := lists[len(lists)-1]
			lists = lists[:len(lists)-1]
			b.WriteString("</li>")
			if l.ordered {
				b.WriteString("</ol>\n")
			} else {
				b.WriteString("</ul>\n")
			}
		}
	}
	closeAll := func() {
		closePara()
		closeLists(-1)
	}

	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, line := range lines {
		if fence != "" {
			if strings.HasPrefix(strings.TrimSpace(line), fence) {
				b.WriteString("</code></pre>\n")
				fence = ""
				continue
			}
			b.WriteString(html.EscapeString(line))
			b.WriteByte('\n')
			continue
		}
		if f := fenceMarker(line); f != "" {
			closePara()
			if len(lists) == 0 || indentOf(line) <= lists[len(lists)-1].indent {
				closeLists(-1)
			}
			fence = f
			b.WriteString("<pre><code>")
			continue
		}
		if strings.TrimSpace(line) == "" {
			closePara()
			continue
		}
		if m := mdImage.FindStringSubmatch(line); m != nil {
			ind := len(expandTabs(m[1]))
			if len(lists) == 0 || ind <= lists[len(lists)-1].indent {
				closeAll()
			}
			closePara()
			b.WriteString(miniPicture(m[2], m[3], img))
			continue
		}
		if m := mdHeading.FindStringSubmatch(line); m != nil && len(lists) == 0 {
			closePara()
			// 節の見出し (h3) より小さく出す。
			lv := len(m[1]) + 3
			if lv > 6 {
				lv = 6
			}
			tag := "h" + strconv.Itoa(lv)
			b.WriteString("<" + tag + ">" + renderInline(m[2]) + "</" + tag + ">\n")
			continue
		}
		if m := mdListItem.FindStringSubmatch(line); m != nil {
			closePara()
			ind := len(expandTabs(m[1]))
			ordered := m[2] != "-" && m[2] != "*" && m[2] != "+"
			closeLists(ind)
			if n := len(lists); n > 0 && lists[n-1].indent == ind {
				if lists[n-1].ordered != ordered {
					closeLists(ind - 1)
					openList(&b, ordered, m[2])
					lists = append(lists, mdList{indent: ind, ordered: ordered})
				} else {
					b.WriteString("</li>\n")
				}
			} else {
				openList(&b, ordered, m[2])
				lists = append(lists, mdList{indent: ind, ordered: ordered})
			}
			b.WriteString("<li>" + renderInline(m[3]))
			continue
		}
		// ふつうの文。箇条書きより深く下げてあれば、その項目の続き。
		if n := len(lists); n > 0 && indentOf(line) > lists[n-1].indent {
			b.WriteString("<br>" + renderInline(strings.TrimSpace(line)))
			continue
		}
		closeLists(-1)
		if para {
			b.WriteString("<br>")
		} else {
			b.WriteString("<p>")
			para = true
		}
		b.WriteString(renderInline(strings.TrimSpace(line)))
	}
	if fence != "" {
		b.WriteString("</code></pre>\n")
	}
	closeAll()
	return template.HTML(b.String())
}

func openList(b *strings.Builder, ordered bool, marker string) {
	if !ordered {
		b.WriteString("<ul>\n")
		return
	}
	n, _ := strconv.Atoi(strings.TrimRight(marker, ".)"))
	if n > 1 {
		b.WriteString(`<ol start="` + strconv.Itoa(n) + `">` + "\n")
		return
	}
	b.WriteString("<ol>\n")
}

// miniPicture は絵だけの行を、小さな図 (かわりの 1 行) にする。
func miniPicture(alt, path string, img mdImageFunc) string {
	if img == nil {
		return `<span class="mini-ng">ミニ絵を出せない: 図を配れない所</span>` + "\n"
	}
	src, reason, ok := img(path)
	if !ok {
		return `<span class="mini-ng">ミニ絵を出せない: ` + html.EscapeString(reason) + `</span>` + "\n"
	}
	return `<span class="mini"><img src="` + html.EscapeString(src) + `" alt="` + html.EscapeString(alt) +
		`" title="` + html.EscapeString(alt) + `" loading="lazy"></span>` + "\n"
}

func fenceMarker(line string) string {
	t := strings.TrimSpace(line)
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(t, f) {
			return f
		}
	}
	return ""
}

func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

func indentOf(line string) int {
	return len(expandTabs(line)) - len(strings.TrimLeft(expandTabs(line), " "))
}

// renderInline は 1 行の中の印 (code の span・太字・取り消し線・リンク) を HTML にする。
func renderInline(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && isMDPunct(s[i+1]):
			b.WriteString(html.EscapeString(s[i+1 : i+2]))
			i += 2
			continue
		case c == '`':
			n := runOf(s[i:], '`')
			if j := strings.Index(s[i+n:], strings.Repeat("`", n)); j >= 0 {
				code := strings.TrimSpace(s[i+n : i+n+j])
				b.WriteString("<code>" + html.EscapeString(code) + "</code>")
				i += n + j + n
				continue
			}
		case (c == '*' || c == '_') && strings.HasPrefix(s[i:], strings.Repeat(string(c), 2)):
			mark := strings.Repeat(string(c), 2)
			if j := strings.Index(s[i+2:], mark); j > 0 {
				b.WriteString("<strong>" + renderInline(s[i+2:i+2+j]) + "</strong>")
				i += 2 + j + 2
				continue
			}
		case c == '~' && strings.HasPrefix(s[i:], "~~"):
			if j := strings.Index(s[i+2:], "~~"); j > 0 {
				b.WriteString("<del>" + renderInline(s[i+2:i+2+j]) + "</del>")
				i += 2 + j + 2
				continue
			}
		case c == '[':
			if text, href, n, ok := parseMDLink(s[i:]); ok {
				b.WriteString(linkHTML(renderInline(text), href))
				i += n
				continue
			}
		case c == '<':
			if j := strings.IndexByte(s[i:], '>'); j > 0 {
				u := s[i+1 : i+j]
				if isHTTPURL(u) {
					b.WriteString(linkHTML(html.EscapeString(u), u))
					i += j + 1
					continue
				}
			}
		case c == 'h' && (strings.HasPrefix(s[i:], "http://") || strings.HasPrefix(s[i:], "https://")):
			if i == 0 || !isWordByte(s[i-1]) {
				u := bareURL(s[i:])
				if isHTTPURL(u) {
					b.WriteString(linkHTML(html.EscapeString(u), u))
					i += len(u)
					continue
				}
			}
		}
		// 印でない字。次の印になりうる字の前までをまとめて escape する。
		j := i + 1
		for j < len(s) && !strings.ContainsRune("\\`*_~[<h", rune(s[j])) {
			j++
		}
		b.WriteString(html.EscapeString(s[i:j]))
		i = j
	}
	return b.String()
}

func runOf(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

func isMDPunct(c byte) bool { return strings.IndexByte("\\`*_{}[]()#+-.!~<>|", c) >= 0 }

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// parseMDLink は s の頭の [字](URL) を読む。n は読んだバイト数。
func parseMDLink(s string) (text, href string, n int, ok bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if i+1 >= len(s) || s[i+1] != '(' {
					return "", "", 0, false
				}
				end := strings.IndexByte(s[i+2:], ')')
				if end < 0 {
					return "", "", 0, false
				}
				href = strings.TrimSpace(s[i+2 : i+2+end])
				return s[1:i], href, i + 2 + end + 1, true
			}
		}
	}
	return "", "", 0, false
}

// bareURL は s の頭の素の URL を返す。後ろの句読点と閉じ括弧は URL に含めない。
func bareURL(s string) string {
	end := len(s)
	for i, r := range s {
		if r <= ' ' || r == '<' || r == '>' || r == '"' || r > 0x7e {
			end = i
			break
		}
	}
	u := s[:end]
	for len(u) > 0 && strings.ContainsRune(".,;:!?)]}'", rune(u[len(u)-1])) {
		// 括弧の釣り合う ")" は残す (Wikipedia の URL など)
		if u[len(u)-1] == ')' && strings.Count(u, "(") >= strings.Count(u, ")") {
			break
		}
		u = u[:len(u)-1]
	}
	return u
}

// linkHTML は内側の HTML (escape 済み) を href へのリンクにする。http と https でなければ
// リンクにせず字だけを出す。新しいタブで開く (panel を開いたタブから離れない)。
func linkHTML(inner, href string) string {
	if !isHTTPURL(href) {
		return inner
	}
	return `<a href="` + html.EscapeString(href) + `" target="_blank" rel="noopener noreferrer">` + inner + `</a>`
}

// isHTTPURL は u が host のある http か https の URL かを返す。
func isHTTPURL(u string) bool {
	p, ok := safeHref(u)
	return ok && p.Host != "" && !strings.Contains(p.Host, "@") && p.User == nil
}
