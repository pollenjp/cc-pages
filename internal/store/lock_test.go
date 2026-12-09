package store

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// lockWorks は lockFile が lock する OS か。android と ios は linux・darwin の build tag で
// flock 版になる。ほかの OS の lockFile は何もしない (lock_other.go)。
var lockWorks = map[string]bool{
	"linux": true, "android": true, "darwin": true, "ios": true, "windows": true,
}[runtime.GOOS]

// skipIfNoLock は、lockFile が lock しない OS でテストを飛ばす。
func skipIfNoLock(t *testing.T) {
	t.Helper()
	if !lockWorks {
		t.Skipf("%s では lockFile が lock しない (lock_other.go)", runtime.GOOS)
	}
}

// TestLockFileExcludes は、握られている lock を timeout まで待ってから諦めることと、外せば
// 取れることを確かめる。別に開いた handle どうしなので、同じ process の中でも締め出す
// (TestAddLinksConcurrent は goroutine どうしでこれに頼る)。
func TestLockFileExcludes(t *testing.T) {
	skipIfNoLock(t)
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := lockFile(path, time.Second)
	if err != nil {
		t.Fatalf("lockFile() error = %v", err)
	}

	const timeout = 100 * time.Millisecond
	start := time.Now()
	if u, err := lockFile(path, timeout); err == nil {
		u()
		unlock()
		t.Fatal("握られている lock を取れてしまった")
	} else if !strings.Contains(err.Error(), "のあいだ取れない") {
		t.Errorf("lockFile() error = %v, want timeout の error", err)
	}
	if d := time.Since(start); d < timeout {
		t.Errorf("timeout (%v) より前の %v で諦めた", timeout, d)
	}

	unlock()
	u, err := lockFile(path, time.Second)
	if err != nil {
		t.Fatalf("外した lock を取れない: %v", err)
	}
	u()
}

// lockHolderEnv は、TestLockFileHolderProcess に lock するファイルを渡す環境変数。
const lockHolderEnv = "CC_PAGES_TEST_LOCK_HOLDER"

// TestLockFileAcrossProcesses は、lock が process をまたいで効くことと、握った process が
// 落ちれば OS が外すことを確かめる。cc-pages link は turn の終わりごとに別の process として
// 打たれ、lock を握ったまま殺されることもある。
func TestLockFileAcrossProcesses(t *testing.T) {
	skipIfNoLock(t)
	path := filepath.Join(t.TempDir(), "x.lock")

	// 子は、このテストの binary で TestLockFileHolderProcess だけを流したもの
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestLockFileHolderProcess$")
	cmd.Env = append(os.Environ(), lockHolderEnv+"="+path)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe() // 子は stdin が閉じるまで握る
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := false
	t.Cleanup(func() {
		if !exited {
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	// 子が lock を握ったら "locked" の行が来る。来ずに終わったら、子の出力を返す
	first := make(chan string, 1)
	go func() {
		s := bufio.NewScanner(stdout)
		var lines []string
		for s.Scan() {
			if s.Text() == "locked" {
				first <- "locked"
				return
			}
			lines = append(lines, s.Text())
		}
		first <- strings.Join(lines, "\n")
	}()
	select {
	case l := <-first:
		if l != "locked" {
			t.Fatalf("子の process が lock を取らずに終わった:\n%s", l)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("子の process が lock を取らない")
	}

	// 子が握っている間は取れない
	if u, err := lockFile(path, 200*time.Millisecond); err == nil {
		u()
		t.Fatal("子の process が握っている lock を取れてしまった")
	} else if !strings.Contains(err.Error(), "のあいだ取れない") {
		t.Fatalf("lockFile() error = %v, want timeout の error", err)
	}

	// 待っている間に子が落ちれば、OS が外すので取れる
	got := make(chan error, 1)
	go func() {
		u, err := lockFile(path, 20*time.Second)
		if err == nil {
			u()
		}
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	select {
	case err := <-got:
		t.Fatalf("子の process が握っている間に lockFile が返った: %v", err)
	default:
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait() // 殺したので、終わり方の error が返る
	exited = true
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("lock を握った process が落ちても外れない: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("lockFile が返らない")
	}
}

// TestLockFileHolderProcess は、TestLockFileAcrossProcesses が起こす子の process の中身。
// lock を握って "locked" の行を出し、殺されるか stdin が閉じるまで握り続ける。
// 環境変数が無いとき (ふつうに流したとき) は何もしない。
func TestLockFileHolderProcess(t *testing.T) {
	path := os.Getenv(lockHolderEnv)
	if path == "" {
		return
	}
	unlock, err := lockFile(path, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	fmt.Println("locked")
	_, _ = io.Copy(io.Discard, os.Stdin)
}
