package artifacts_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/files"
)

// 交了以后又改过的要说，没改过的不能说。以前交的没记修改时间，拿交的那一刻比，也不能误报。
func TestChangedSinceItWasHandedOver(t *testing.T) {
	at := time.Date(2026, 12, 25, 10, 24, 0, 500, time.UTC)
	kept, old := artifacts.File{At: at, Modified: at.Add(-time.Hour)}, artifacts.File{At: at}
	for name, c := range map[string]struct {
		f    artifacts.File
		now  files.Sight
		want bool
	}{
		"没动过":        {kept, files.Sight{Here: true, Modified: at.Add(-time.Hour)}, false},
		"时区写法不同":     {kept, files.Sight{Here: true, Modified: at.Add(-time.Hour).In(time.FixedZone("", 8*3600))}, false},
		"改过":         {kept, files.Sight{Here: true, Modified: at.Add(-time.Hour + time.Millisecond)}, true},
		"换成了更旧的一份":   {kept, files.Sight{Here: true, Modified: at.Add(-48 * time.Hour)}, true},
		"不在了":        {kept, files.Sight{Known: true}, false},
		"还没查到":       {kept, files.Sight{}, false},
		"旧卡片，没动过":    {old, files.Sight{Here: true, Modified: at.Add(-time.Hour)}, false},
		"旧卡片，写完就登记的": {old, files.Sight{Here: true, Modified: at.Add(300 * time.Millisecond)}, false},
		"旧卡片，改过":     {old, files.Sight{Here: true, Modified: at.Add(time.Minute)}, true},
	} {
		if got := c.f.Changed(c.now); got != c.want {
			t.Errorf("%s：说改过是 %v", name, got)
		}
	}
}
