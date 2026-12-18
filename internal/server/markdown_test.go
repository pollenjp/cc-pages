package server

import (
	"strings"
	"testing"
)

func TestRenderMarkdown(t *testing.T) {
	img := func(p string) (string, string, bool) {
		if p == "panel-media/a.svg" {
			return "/p/s/panel-media/a.svg", "", true
		}
		return "", "図が無い (" + p + ")", false
	}
	cases := []struct {
		name string
		in   string
		want []string
		bad  []string
	}{
		{"入れ子の箇条書き", "- **見出し**\n  - 詳細\n  - 詳細 2\n- 次",
			[]string{"<ul>\n<li><strong>見出し</strong><ul>\n<li>詳細</li>\n<li>詳細 2</li></ul>\n</li>\n<li>次</li></ul>"}, nil},
		{"番号", "3. c\n4. d", []string{`<ol start="3">`, "<li>c</li>"}, nil},
		{"段落と改行", "一行目\n二行目\n\n次の段落", []string{"<p>一行目<br>二行目</p>", "<p>次の段落</p>"}, nil},
		{"見出し", "# 題", []string{"<h4>題</h4>"}, nil},
		{"escape", "<b>x</b> & \"q\"", []string{"&lt;b&gt;x&lt;/b&gt; &amp; &#34;q&#34;"}, []string{"<b>"}},
		{"code の span は印を読まない", "`**a** <x>`", []string{"<code>**a** &lt;x&gt;</code>"}, []string{"<strong>"}},
		{"リンク", "[字](https://example.com/a?b=1&c=2) と <https://example.com/x> と https://example.com/y。",
			[]string{
				`<a href="https://example.com/a?b=1&amp;c=2" target="_blank" rel="noopener noreferrer">字</a>`,
				`<a href="https://example.com/x" target="_blank" rel="noopener noreferrer">https://example.com/x</a>`,
				`<a href="https://example.com/y" target="_blank" rel="noopener noreferrer">https://example.com/y</a>。`,
			}, nil},
		{"http(s) でないリンク", "[a](javascript:alert(1)) [b](file:///etc/passwd) <mailto:x@example.com>",
			[]string{"a", "b"}, []string{"href", "javascript"}},
		{"取り消し線と escape", `~~古い~~ \*星\*`, []string{"<del>古い</del>", "*星*"}, nil},
		{"コードの囲み", "```\n<a>\n- x\n```\n後", []string{"<pre><code>&lt;a&gt;\n- x\n</code></pre>", "<p>後</p>"}, []string{"<li>"}},
		{"ミニ絵", "- **a**\n  - b\n  ![前と後](panel-media/a.svg)\n- c",
			[]string{`<span class="mini"><img src="/p/s/panel-media/a.svg" alt="前と後"`, "<li>c</li>"}, nil},
		{"出せないミニ絵", "![x](nope.svg)", []string{"ミニ絵を出せない: 図が無い (nope.svg)"}, []string{"<img"}},
		{"閉じない印", "**半端 `半端 [半端", []string{"**半端 `半端 [半端"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := string(renderMarkdown(c.in, img))
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("出力に %q が無い:\n%s", w, got)
				}
			}
			for _, b := range c.bad {
				if strings.Contains(got, b) {
					t.Errorf("出力に %q がある:\n%s", b, got)
				}
			}
		})
	}
}

func TestBareURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.com/a.":          "https://example.com/a",
		"https://example.com/wiki/A_(B))": "https://example.com/wiki/A_(B)",
		"https://example.com/x と":         "https://example.com/x",
		"https://example.com/y、":          "https://example.com/y",
	} {
		if got := bareURL(in); got != want {
			t.Errorf("bareURL(%q) = %q, want %q", in, got, want)
		}
	}
}
