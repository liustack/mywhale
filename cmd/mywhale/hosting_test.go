package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// 画廊里的 PDF、Office 文件和视频是系统的视图画的，窗口要托得住它们才看得见。托的那部分在 mygo 的
// native 包里，程序没连上它，ui.NativeView 就什么都不显示，也不报错：台面上开了洞，洞底下是空的。
// 检查用的小程序各自连了它，全都通过，真的应用却是一张白纸。所以这里查的是真的应用连了什么。
func TestTheAppHostsViewsOfTheSystem(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	const hosting = "github.com/egoist/mygo/native"
	if !slices.Contains(strings.Fields(string(out)), hosting) {
		t.Fatalf("应用没有连上 %s：画廊里系统画的文件（PDF、Office、视频）会是空白的", hosting)
	}
}
