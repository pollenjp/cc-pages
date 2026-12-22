// windows-smoke は Release に載せる zip を展開して実際に動かし、
// .sha256・zip 構造・--version / version・serve / new / status / link を確かめる。
//
//	go tool windows-smoke --zip dist/cc-pages-windows-amd64.zip --version v0.1.0 [--port 7788]
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pollenjp/cc-pages/scripts/internal/releaseutil"
)

const (
	defaultPort        = 7788
	defaultWaitTimeout = 15 * time.Second
	pollInterval       = 300 * time.Millisecond
	httpRequestTimeout = 5 * time.Second
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			_, _ = fmt.Fprintf(os.Stderr, "::error::%v\n", err)
		} else {
			_, _ = fmt.Fprintf(os.Stderr, "windows-smoke: %v\n", err)
		}
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("windows-smoke", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		zipArg      string
		version     string
		port        int
		waitTimeout time.Duration
	)
	fs.StringVar(&zipArg, "zip", "", "検査する zip のパス (必須)")
	fs.StringVar(&version, "version", "", "期待する版 (必須)")
	fs.IntVar(&port, "port", defaultPort, "serve が待ち受けるポート")
	fs.DurationVar(&waitTimeout, "timeout", defaultWaitTimeout, "HTTP 応答待ちの上限")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("余分な引数がある: %q", fs.Args())
	}
	if zipArg == "" {
		return errors.New("--zip は必須")
	}
	if version == "" {
		return errors.New("--version は必須")
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("--port が範囲外: %d", port)
	}

	zipPath, err := filepath.Abs(zipArg)
	if err != nil {
		return err
	}
	name := filepath.Base(zipPath)

	// 1. .sha256 の形と値
	if err := verifySHA256(zipPath, name); err != nil {
		return err
	}

	// 2. zip の中は cc-pages.exe だけ
	if err := verifyZipStructure(zipPath, name); err != nil {
		return err
	}

	// 3. 展開して版を見る
	tmpBase := os.Getenv("RUNNER_TEMP")
	if tmpBase == "" {
		tmpBase = os.TempDir()
	}
	workDir, err := os.MkdirTemp(tmpBase, "cc-pages-smoke-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	exePath := filepath.Join(workDir, "bin", releaseutil.ExeName)
	if err := extractSingleExe(zipPath, exePath); err != nil {
		return err
	}

	wantVersion := "cc-pages " + version
	for _, arg := range []string{"--version", "version"} {
		out, err := invokeExe(exePath, nil, arg)
		if err != nil {
			return err
		}
		lines := outputLines(out)
		if len(lines) != 1 || lines[0] != wantVersion {
			return fmt.Errorf("cc-pages %s = '%s', want '%s'", arg, strings.Join(lines, " | "), wantVersion)
		}
	}

	// 4. config.toml の port で serve を起こし、new・status・link を打つ
	fakeHome := filepath.Join(workDir, "home")
	configDir := filepath.Join(fakeHome, ".config", "cc-pages")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return err
	}
	configContent := fmt.Sprintf("addr = \"127.0.0.1:%d\"\n", port)
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(configContent), 0o644); err != nil {
		return err
	}

	childEnv := releaseutil.ReplaceEnv(
		os.Environ(),
		[]string{"CC_PAGES_ADDR", "CC_PAGES_ROOT"},
		map[string]string{
			"USERPROFILE": fakeHome,
			"HOME":        fakeHome,
		},
	)

	var serveStdout, serveStderr lockedBuffer
	serveCmd := exec.Command(exePath, "serve")
	serveCmd.Env = childEnv
	serveCmd.Stdout = &serveStdout
	serveCmd.Stderr = &serveStderr
	if err := serveCmd.Start(); err != nil {
		return fmt.Errorf("serve の起動に失敗: %w", err)
	}
	defer stopProcess(serveCmd)

	if err := verifyServeFlow(exePath, childEnv, fakeHome, port, waitTimeout); err != nil {
		_, _ = fmt.Fprintln(stderr, "--- serve の stderr ---")
		if s := serveStderr.String(); s != "" {
			_, _ = fmt.Fprintln(stderr, strings.TrimRight(s, "\r\n"))
		}
		return err
	}

	_, _ = fmt.Fprintf(stdout, "ok: %s (%s)\n", name, version)
	return nil
}

func verifySHA256(zipPath, name string) error {
	shaBytes, err := os.ReadFile(zipPath + ".sha256")
	if err != nil {
		return err
	}
	shaText := string(shaBytes)
	wantHash, gotName, ok := releaseutil.ParseSHA256Line(shaText)
	if !ok {
		return fmt.Errorf("%s.sha256 が「<sha256 の 16 進>  <zip の名前>」の 1 行でない: '%s'", name, shaText)
	}
	if gotName != name {
		return fmt.Errorf("%s.sha256 の名前が %s でない: %s", name, name, gotName)
	}
	gotHash, err := releaseutil.FileSHA256(zipPath)
	if err != nil {
		return err
	}
	if gotHash != wantHash {
		return fmt.Errorf("%s の SHA-256 が .sha256 と合わない: %s", name, gotHash)
	}
	return nil
}

func verifyZipStructure(zipPath, name string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	entries := make([]string, len(zr.File))
	for i, f := range zr.File {
		entries[i] = f.Name
	}
	if len(entries) != 1 || entries[0] != releaseutil.ExeName {
		return fmt.Errorf("%s の中が %s だけでない: %s", name, releaseutil.ExeName, strings.Join(entries, ", "))
	}
	return nil
}

func extractSingleExe(zipPath, dstPath string) (retErr error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()

	if len(zr.File) != 1 || zr.File[0].Name != releaseutil.ExeName {
		return fmt.Errorf("%s の中が %s だけでない", filepath.Base(zipPath), releaseutil.ExeName)
	}

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}

	rc, err := zr.File[0].Open()
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := dst.Close(); cerr != nil && retErr == nil {
			retErr = cerr
		}
	}()

	_, err = io.Copy(dst, rc)
	return err
}

func invokeExe(exePath string, env []string, args ...string) (string, error) {
	cmd := exec.Command(exePath, args...)
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				return "", fmt.Errorf("cc-pages %s が終了コード %d で終わった: %s", strings.Join(args, " "), exitErr.ExitCode(), msg)
			}
			return "", fmt.Errorf("cc-pages %s が終了コード %d で終わった", strings.Join(args, " "), exitErr.ExitCode())
		}
		return "", fmt.Errorf("cc-pages %s の実行に失敗: %w", strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

func verifyServeFlow(exePath string, childEnv []string, fakeHome string, port int, waitTimeout time.Duration) error {
	client := &http.Client{Timeout: httpRequestTimeout}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if !waitPage(client, base+"/", "cc-pages", waitTimeout) {
		return fmt.Errorf("serve が config.toml の addr (%s) で待ち受けない", base)
	}

	const session = "smoke-0001"
	newOut, err := invokeExe(exePath, childEnv, "new", "--session", session, "--title", "smoke page", "--summary", "smoke")
	if err != nil {
		return err
	}
	var page struct {
		Dir string `json:"dir"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(newOut), &page); err != nil {
		return fmt.Errorf("new の JSON を読めない: %w", err)
	}
	sessionsDir := filepath.Join(fakeHome, ".local", "share", "cc-pages", "sessions")
	if !isUnderDir(page.Dir, sessionsDir) {
		return fmt.Errorf("new のページが既定のデータ root (%s) の下に無い: %s", sessionsDir, page.Dir)
	}
	if err := os.WriteFile(filepath.Join(page.Dir, "index.html"), []byte("<p>smoke-body-0001</p>\n"), 0o644); err != nil {
		return err
	}
	if !waitPage(client, localURL(page.URL), "smoke-body-0001", waitTimeout) {
		return fmt.Errorf("new で作ったページが出ない (serve に知らせが届いていない): %s", page.URL)
	}

	statusOut, err := invokeExe(exePath, childEnv, "status", "--session", session, "--now", "smoke-now-0001", "--next", "smoke-next-0001")
	if err != nil {
		return err
	}
	var statusRes struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(statusOut), &statusRes); err != nil {
		return fmt.Errorf("status の JSON を読めない: %w", err)
	}
	if !waitPage(client, localURL(statusRes.URL), "smoke-now-0001", waitTimeout) {
		return fmt.Errorf("status が会話のページに出ない: %s", statusRes.URL)
	}

	linkOut, err := invokeExe(exePath, childEnv, "link", "--session", session, "--url", "https://example.com/smoke-link-0001", "--label", "smoke-link-0001")
	if err != nil {
		return err
	}
	var linkRes struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(linkOut), &linkRes); err != nil {
		return fmt.Errorf("link の JSON を読めない: %w", err)
	}
	if !waitPage(client, localURL(linkRes.URL), "smoke-link-0001", waitTimeout) {
		return fmt.Errorf("link が会話のページに出ない: %s", linkRes.URL)
	}

	if !waitPage(client, fmt.Sprintf("%s/s/%s/", base, session), "smoke-link-0001", waitTimeout) {
		return fmt.Errorf("/s/%s/ が会話のページに送らない", session)
	}
	return nil
}

// localURL は cc-pages が出す URL (http://localhost:<port>/...) を 127.0.0.1 に向け直す。
// serve は 127.0.0.1 だけで待ち受ける。localhost が ::1 を先に引くと、繋がらないと分かるまで
// Windows では待たされるので、確かめる側は直に打つ。
func localURL(raw string) string {
	if rest, ok := strings.CutPrefix(raw, "http://localhost:"); ok {
		return "http://127.0.0.1:" + rest
	}
	return raw
}

func waitPage(client *http.Client, targetURL, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fetchContains(client, targetURL, want) {
			return true
		}
		time.Sleep(pollInterval)
	}
	return false
}

func fetchContains(client *http.Client, targetURL, want string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), httpRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false
	}
	return strings.Contains(string(body), want)
}

func isUnderDir(child, parent string) bool {
	cleanChild := filepath.Clean(child)
	prefix := filepath.Clean(parent) + string(filepath.Separator)
	if runtime.GOOS == "windows" {
		return strings.HasPrefix(strings.ToLower(cleanChild), strings.ToLower(prefix))
	}
	return strings.HasPrefix(cleanChild, prefix)
}

func outputLines(s string) []string {
	trimmed := strings.TrimSuffix(s, "\n")
	trimmed = strings.TrimSuffix(trimmed, "\r")
	if trimmed == "" {
		return nil
	}
	raw := strings.Split(trimmed, "\n")
	for i := range raw {
		raw[i] = strings.TrimSuffix(raw[i], "\r")
	}
	return raw
}

func stopProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
