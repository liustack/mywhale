package fake_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/task"
)

// 说到的文件盘上都有，后缀和内容对得上。说不在了的真的不在。
func TestTheFilesItTalksAboutAreThere(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC) }
	for name, make := range map[string]func(dir string, now func() time.Time, history int) *fake.World{"平常": fake.CalmIn, "凑齐": fake.NewIn} {
		dir := t.TempDir()
		sv := make(dir, now, 0).Services()
		kinds := map[string]bool{}
		there := func(what, path string, gone bool) {
			info, err := os.Stat(path)
			switch {
			case gone && err == nil:
				t.Errorf("%s：%s 说不在了，盘上却有", name, what)
			case gone:
			case err != nil:
				t.Errorf("%s：%s 盘上没有：%v", name, what, err)
			case !strings.HasPrefix(path, dir):
				t.Errorf("%s：%s 放到了 %s", name, what, path)
			case task.Hollow(path, info.Size()) != "":
				t.Errorf("%s：%s 是空的，或者内容和后缀对不上", name, what)
			}
			kinds[filepath.Ext(path)] = true
		}
		for _, k := range sv.Whales.Whales() {
			for _, f := range sv.Artifacts.Files(k.ID) {
				there(f.Name, f.Path, f.Gone)
			}
			for _, e := range sv.Conversations.Entries(k.ID, 0, 1000) {
				for _, a := range e.Attachments {
					there(a.Name, a.Path, false)
				}
				for _, f := range e.Files {
					there(f.Name, f.Path, f.Gone)
				}
			}
		}
		for _, want := range []string{".png", ".pdf", ".csv", ".md"} {
			if !kinds[want] {
				t.Errorf("%s：一个 %s 都没有", name, want)
			}
		}
	}
}
