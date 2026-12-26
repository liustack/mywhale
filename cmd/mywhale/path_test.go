package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

	ready, err := widenPath("/kit", shell, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ready()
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
	ready, err := widenPath("", filepath.Join(t.TempDir(), "none"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ready()
	if got, want := os.Getenv("PATH"), "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin"; got != want {
		t.Errorf("PATH 成了 %s", got)
	}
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
