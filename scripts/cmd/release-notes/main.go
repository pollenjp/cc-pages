// release-notes は CHANGELOG.md の該当版の節と asset の説明から Release 本文を出す。
//
//	go tool release-notes [<tag>]
//
// <tag> は v<版> か v<版>-<pre-release> (v0.1.0-rc.1 など)。rc でも本文は <版> の節から作る。
// <tag> を省くと、CHANGELOG.md のいちばん上の節 (新しい版) を出す。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pollenjp/cc-pages/scripts/internal/releaseutil"
)

var (
	semverRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	tagRe    = regexp.MustCompile(`^v([0-9]+\.[0-9]+\.[0-9]+)(-[0-9A-Za-z.-]+)?$`)
)

const assetSection = `## asset

- ` + "`cc-pages-windows-amd64.zip`" + `・` + "`cc-pages-windows-arm64.zip`" + `: Windows の ` + "`cc-pages.exe`" + ` (x64 と Arm64)。zip の直下に ` + "`cc-pages.exe`" + ` だけが入る。
- ` + "`.sha256`" + `: zip ごとの SHA-256。中身は ` + "`<16 進>  <zip の名前>`" + ` の 1 行。
- 入れ方と SHA-256 の確かめ方は [README の「Windows で使う」](https://github.com/pollenjp/cc-pages#windows-で使う)。Linux・macOS は Go で build する (README の「使い方」)。
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "release-notes: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("release-notes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var changelogPath string
	fs.StringVar(&changelogPath, "changelog", "", "CHANGELOG.md のパス (省略時は repo root の CHANGELOG.md)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	pos := fs.Args()
	if len(pos) > 1 {
		return fmt.Errorf("引数が多すぎる: %q", pos)
	}

	if changelogPath == "" {
		root, err := releaseutil.FindRepoRoot("")
		if err != nil {
			return err
		}
		changelogPath = filepath.Join(root, "CHANGELOG.md")
	}

	data, err := os.ReadFile(changelogPath)
	if err != nil {
		return err
	}

	var tag string
	if len(pos) == 1 {
		tag = pos[0]
	}

	notes, err := buildNotes(string(data), tag)
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, notes)
	return err
}

func buildNotes(changelog, tag string) (string, error) {
	lines := splitLines(changelog)

	var version string
	if tag != "" {
		m := tagRe.FindStringSubmatch(tag)
		if m == nil {
			return "", fmt.Errorf("tag %s が v<版> か v<版>-<pre-release> の形でない (v0.1.0・v0.1.0-rc.1 など)", tag)
		}
		version = m[1]
	} else {
		version = firstHeadingVersion(lines)
		if !semverRe.MatchString(version) {
			return "", fmt.Errorf("CHANGELOG.md のいちばん上の節の見出しが「## <版> — <日付>」の形でない (版: '%s')", version)
		}
	}

	section := extractSection(lines, version)
	if section == "" {
		return "", fmt.Errorf("CHANGELOG.md に「## %s — <日付>」の節が無いか、空", version)
	}

	return fmt.Sprintf("## 変わったこと\n\n%s\n\n%s", section, assetSection), nil
}

func splitLines(s string) []string {
	raw := strings.Split(s, "\n")
	out := make([]string, len(raw))
	for i, line := range raw {
		out[i] = strings.TrimSuffix(line, "\r")
	}
	return out
}

func firstHeadingVersion(lines []string) string {
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return fields[1]
			}
			return ""
		}
	}
	return ""
}

func extractSection(lines []string, version string) string {
	var body []string
	found := false
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			if found {
				break
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[1] == version {
				found = true
			}
			continue
		}
		if found {
			body = append(body, line)
		}
	}

	first, last := -1, -1
	for i, line := range body {
		if strings.Trim(line, " \t") != "" {
			if first == -1 {
				first = i
			}
			last = i
		}
	}
	if first == -1 {
		return ""
	}
	return strings.Join(body[first:last+1], "\n")
}
