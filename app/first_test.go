package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
)

// 第一次打开，一头鲸鱼都没有：直接问名字，起完就能说话。
func TestFirstLaunchAsksForAName(t *testing.T) {
	world := fake.Empty(func() time.Time { return noon })
	d := open(t, setup{world: world})
	if !d.HasText("新鲸鱼") {
		t.Fatalf("没有问名字：%q", d.Texts())
	}
	d.Type("小鲸")
	d.press(0, ui.KeyEnter)
	if got := d.title(t); !strings.HasPrefix(got, "小鲸") {
		t.Fatalf("建完应当在它的对话里，在 %q", got)
	}
	d.Type("你好")
	d.press(0, ui.KeyEnter)
	if !d.HasText("你好") {
		t.Error("建完应当能直接说话")
	}
}

// 看着它做完的，绿勾也要收走，不能只看未读数。
func TestLookingClearsDone(t *testing.T) {
	d := open(t, setup{})
	d.world.Finish(fake.Main)
	d.Advance(time.Second)
	all := d.world.Services().Whales.Whales()
	if k := all[slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == fake.Main })]; k.State != whales.Idle {
		t.Errorf("正看着它，它却还是 %s", k.State)
	}
}
