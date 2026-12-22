// Package releaseutil は CI / Release 用ツールで共有する定数と補助関数を提供する。
package releaseutil

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ExeName は Windows 配布 zip の直下に置く実行ファイル名。
const ExeName = "cc-pages.exe"

// sha256LineRe は `<64桁の小文字16進>  <ファイル名>\n` の 1 行に一致する。
var sha256LineRe = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)\n$`)

// FindRepoRoot は startDir (空なら cwd) から親方向へ go.mod を探し、repo root を返す。
func FindRepoRoot(startDir string) (string, error) {
	dir := startDir
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("作業ディレクトリの取得に失敗: %w", err)
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("ディレクトリの解決に失敗: %w", err)
	}
	cur := abs
	for {
		if fi, statErr := os.Stat(filepath.Join(cur, "go.mod")); statErr == nil && !fi.IsDir() {
			return cur, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", errors.New("go.mod が見つからない")
		}
		cur = parent
	}
}

// FileSHA256 はファイルの SHA-256 を小文字 16 進 64 文字で返す。
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FormatSHA256Line は sha256sum 互換の 1 行 (`<hex>  <name>\n`) を返す。
func FormatSHA256Line(hexDigest, filename string) string {
	return fmt.Sprintf("%s  %s\n", hexDigest, filename)
}

// ParseSHA256Line は `.sha256` ファイルの中身を厳密に検証し、ハッシュ値とファイル名を返す。
func ParseSHA256Line(content string) (hexDigest, filename string, ok bool) {
	m := sha256LineRe.FindStringSubmatch(content)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// ReplaceEnv は環境変数一覧から keys (大文字小文字を区別せず) を除き、
// replacements のキーと値を足した新しいスライスを返す。
func ReplaceEnv(base []string, dropKeys []string, set map[string]string) []string {
	drop := make(map[string]struct{}, len(dropKeys)+len(set))
	for _, k := range dropKeys {
		drop[strings.ToUpper(k)] = struct{}{}
	}
	for k := range set {
		drop[strings.ToUpper(k)] = struct{}{}
	}

	out := make([]string, 0, len(base)+len(set))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, skip := drop[strings.ToUpper(k)]; skip {
				continue
			}
		}
		out = append(out, entry)
	}
	for k, v := range set {
		out = append(out, k+"="+v)
	}
	return out
}
