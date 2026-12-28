package notes_test

import (
	"os"
	"strings"
	"testing"

	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/release/notes"
)

// 应用说自己这一版改了什么，和更新信息里的是同一份，界面的每种语言都有。
func TestTheVersionBeingReleasedHasItsNotes(t *testing.T) {
	b, err := os.ReadFile("../version")
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(b))
	got := notes.Of(version)
	for _, tag := range locales.Catalog.Languages() {
		file, err := os.ReadFile(version + "/" + tag + ".md")
		if err != nil {
			t.Fatal(err)
		}
		if got[tag] != string(file) || got[tag] == "" {
			t.Errorf("%s 的 %s 是 %q", version, tag, got[tag])
		}
	}
}

func TestADevelopmentBuildHasNone(t *testing.T) {
	for _, v := range []string{"dev", "9.9.9", ""} {
		if got := notes.Of(v); len(got) != 0 {
			t.Errorf("%q 有 %v", v, got)
		}
	}
}
