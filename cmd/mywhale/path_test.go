package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/dsh/dshtest"
)

// script 写一个可以执行的小脚本，返回它在哪。
func script(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// 从访达打开的应用，PATH 里没有用户自己装命令的文件夹，要问登录 shell。
func TestDshFoundThroughLoginShell(t *testing.T) {
	bin := t.TempDir()
	dsh := script(t, filepath.Join(bin, "dsh"), "")
	// 配置文件里常有别的输出，夹在前后的都不算。
	shell := script(t, filepath.Join(t.TempDir(), "shell"), `[ "$1 $2 $3" = "-i -l -c" ] || exit 2
echo welcome
PATH='`+bin+`':/usr/bin; export PATH
eval "$4"
echo bye`)
	t.Setenv("PATH", "/usr/bin:/bin")

	path, err := widenPath("/kit", shell, 10*time.Second, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !path.wait(t.Context()) {
		t.Error("说没问到")
	}
	if got := strings.Join(findDsh(nil), " "); got != dsh {
		t.Errorf("找到 %q，应当是 %q", got, dsh)
	}
	if got, want := os.Getenv("PATH"), "/kit:/usr/bin:/bin:"+bin+":/opt/homebrew/bin:/usr/local/bin"; got != want {
		t.Errorf("PATH 成了 %s，应当是 %s", got, want)
	}
}

// 读不到时还是原来那个 PATH，应用照常开。
func TestPathWithoutLoginShell(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	path, err := widenPath("", filepath.Join(t.TempDir(), "none"), 10*time.Second, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if path.wait(t.Context()) {
		t.Error("没有这个 shell，却说问到了")
	}
	if got, want := os.Getenv("PATH"), "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin"; got != want {
		t.Errorf("PATH 成了 %s", got)
	}
}

// slowShell 是一个要等 go 这个文件出现才肯答的登录 shell，答出来的 PATH 里有 bin。
func slowShell(t *testing.T, bin string) (shell string, answer func()) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "go")
	shell = script(t, filepath.Join(t.TempDir(), "shell"), `until [ -e '`+gate+`' ]; do sleep 0.02; done
PATH='`+bin+`':/usr/bin:/bin; export PATH
eval "$4"`)
	return shell, func() {
		if err := os.WriteFile(gate, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// 机器很忙时登录 shell 答得慢。还没问到就不能说没装，问到了自己接上，不用点什么。
func TestDshFoundOnceTheSlowShellAnswers(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	bin := t.TempDir()
	script(t, filepath.Join(bin, "dsh"), "")
	shell, answer := slowShell(t, bin)
	path, err := widenPath("", shell, 50*time.Millisecond, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	srv := dshtest.New(t)
	sv, win := standWith(t, finding{checked{srv}, func() []string { return findDsh(nil) }, path.wait}, false, path.late)
	win.shows("没问到 DeepSeek Harness 装在哪，不一定是没装")
	if win.HasText("先装 DeepSeek Harness") || srv.Starts() != 0 {
		t.Errorf("还没问到就说没装，或者起了 %d 次：%q", srv.Starts(), win.Texts())
	}
	answer()
	until(t, "自己接上", func() bool { return sv.Health.Problem() == health.None && srv.Starts() == 1 })
}

// 问到了还是没有，才说没装。
func TestTheSlowShellKnowsOfNoDsh(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	shell, answer := slowShell(t, t.TempDir())
	path, err := widenPath("", shell, 50*time.Millisecond, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	srv := dshtest.New(t)
	_, win := standWith(t, finding{checked{srv}, func() []string { return findDsh(nil) }, path.wait}, false, path.late)
	win.shows("没问到 DeepSeek Harness 装在哪")
	answer()
	win.shows("先装 DeepSeek Harness")
}

// 在常见的位置找到了 dsh，就先起来。登录 shell 后来答了，再重起一次，鲸鱼才用得上用户装的命令。
func TestTheSlowShellDoesNotHoldUpDsh(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	near, bin := t.TempDir(), t.TempDir()
	at := filepath.Join(near, "DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	script(t, at, "")
	shell, answer := slowShell(t, bin)
	path, err := widenPath("", shell, 50*time.Millisecond, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	srv := dshtest.New(t)
	sv, _ := standWith(t, finding{checked{srv}, func() []string { return findDsh([]string{near}) }, path.wait}, false, path.late)
	until(t, "先起来", func() bool { return sv.Health.Problem() == health.None && srv.Starts() == 1 })
	answer()
	until(t, "再重起", func() bool { return srv.Starts() == 2 })
	if !strings.Contains(os.Getenv("PATH"), bin) {
		t.Errorf("PATH 是 %s，没有 %s", os.Getenv("PATH"), bin)
	}
}

// 一直没答出来，点「再试一次」就再问一次。
func TestTryingAgainAsksTheShellAgain(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	bin, mark := t.TempDir(), filepath.Join(t.TempDir(), "fixed")
	script(t, filepath.Join(bin, "dsh"), "")
	shell := script(t, filepath.Join(t.TempDir(), "shell"), `[ -e '`+mark+`' ] || exit 1
PATH='`+bin+`':/usr/bin; export PATH
eval "$4"`)
	path, err := widenPath("", shell, 10*time.Second, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	srv := dshtest.New(t)
	sv, win := standWith(t, finding{checked{srv}, func() []string { return findDsh(nil) }, path.wait}, false, path.late)
	win.shows("没问到 DeepSeek Harness 装在哪")
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := win.Click("再试一次"); err != nil {
		t.Fatal(err)
	}
	until(t, "接上", func() bool { return sv.Health.Problem() == health.None && srv.Starts() > 0 })
}

// 没设 SHELL 的用系统默认的 zsh。配置指到临时文件夹，不读本机的。
func TestLoginPathWithoutShell(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".zshrc"), []byte("export PATH=/from/zshrc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZDOTDIR", dir)
	got, err := loginPath("", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/from/zshrc" {
		t.Errorf("读到 %q", got)
	}
}

// shell 坏了或者卡住了，说一声出错，不能一直等，应用照样要起得来。
func TestLoginPathGivesUp(t *testing.T) {
	for name, body := range map[string]string{
		"出错":       "exit 1",
		"什么都没说":    "exit 0",
		"卡住":       "sleep 30",
		"后台的还占着输出": "sleep 30 &\nexit 1",
	} {
		t.Run(name, func(t *testing.T) {
			shell := script(t, filepath.Join(t.TempDir(), "shell"), body)
			began := time.Now()
			got, err := loginPath(shell, 500*time.Millisecond)
			if err == nil || got != "" {
				t.Errorf("得到 %q 和 %v，应当只有错误", got, err)
			}
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("等了 %v", took)
			}
		})
	}
}
