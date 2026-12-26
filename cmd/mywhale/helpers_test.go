package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/mywhale/whale/workdir"
)

func TestFindTheCommandsForWhales(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(path string, mode os.FileMode) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	put("mywhale.app/Contents/MacOS/mywhale", 0o755)
	put("repo/cmd/mywhale/helpers.go", 0o644)
	if err := os.Symlink(filepath.Join(root, "mywhale.app/Contents/MacOS/mywhale"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	exe, source := filepath.Join(root, "mywhale.app/Contents/MacOS/mywhale"), filepath.Join(root, "repo/cmd/mywhale/helpers.go")
	want := func(exe, source, dir string) {
		t.Helper()
		if dir != "" {
			dir = filepath.Join(root, dir)
		}
		if got := helpersFor(exe, source); got != dir {
			t.Errorf("找到 %q，应当是 %q", got, dir)
		}
	}
	want(exe, source, "") // 主程序自己也叫 mywhale，它不是
	put("repo/build/helpers/mywhale", 0o644)
	want(exe, source, "") // 跑不起来的不算
	if err := os.Chmod(filepath.Join(root, "repo/build/helpers/mywhale"), 0o755); err != nil {
		t.Fatal(err)
	}
	want(exe, source, "repo/build/helpers")
	want(exe, "github.com/liustack/mywhale/cmd/mywhale/helpers.go", "") // 发布的版本不看仓库
	put("mywhale.app/Contents/Helpers/mywhale", 0o755)
	want(exe, source, "mywhale.app/Contents/Helpers")
	want(filepath.Join(root, "link"), source, "mywhale.app/Contents/Helpers")
	want("", source, "repo/build/helpers")
}

func TestDshIsToldWhereWhalesWork(t *testing.T) {
	if got := first("/a/Helpers", "/usr/bin:/bin"); got != "/a/Helpers:/usr/bin:/bin" {
		t.Errorf("PATH 成了 %s", got)
	}
	if got := first("", "/usr/bin:/bin"); got != "/usr/bin:/bin" {
		t.Errorf("没有命令时 PATH 成了 %s", got)
	}
	t.Setenv(workdir.Env, "/old")
	if tellWork("/w"); os.Getenv(workdir.Env) != "/w/whales" {
		t.Errorf("命令看到的是 %q", os.Getenv(workdir.Env))
	}
	// dsh 不把这几种变量给它跑的命令。
	for _, bad := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD"} {
		if strings.Contains(workdir.Env, bad) || strings.HasPrefix(workdir.Env, "DSH_") {
			t.Errorf("%s 到不了命令手里", workdir.Env)
		}
	}
}
