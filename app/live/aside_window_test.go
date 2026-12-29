package live_test

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// asks 是支线问的那一句，问完就一直等着，好看它停在哪。
func asks(t *enginetest.Turn) {
	t.Question(engine.Question{ID: "q", Text: "这笔要不要报", Choices: []engine.Choice{{Label: "报"}, {Label: "不报"}}})
	t.Hang()
}

// 支线要问的先问小鲸。小鲸答得了，你什么都不用看，支线那一页写着问过它。答不了，卡片上写它也拿不准和它知道的。
func TestWindowAThreadAsksItsWhaleFirst(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") != "" {
		was := runtime.GOMAXPROCS(1)
		t.Cleanup(func() { runtime.GOMAXPROCS(was) })
	}
	t.Run("answered", func(t *testing.T) {
		window(t, func(d *desk) {
			id := d.main()
			d.Dsh.PlayAside(id, func(t *enginetest.Turn) { t.Ours("task_answer", map[string]any{"answer": "要报，算公司的"}) })
			d.hands(id, "报销", func(t *enginetest.Turn) {
				t.Question(engine.Question{ID: "q", Text: "这笔要不要报"})
				t.Ours("task_progress", map[string]any{"task_id": t.Task(), "note": "在填表"})
				t.Hang()
			})
			d.pass(time.Second)
			d.hides("这笔要不要报")
			d.press("报销，在做")
			d.shows("问了自己的鲸鱼 1 次")
			d.shoot("aside-answered")
			d.must(d.StopTask(context.Background(), 1))
		})
	})
	t.Run("for-you", func(t *testing.T) {
		window(t, func(d *desk) {
			id := d.main()
			d.Dsh.PlayAside(id, func(t *enginetest.Turn) {
				t.Ours("task_answer", map[string]any{"known": "去年报过一笔差不多的，算的公司", "for_user": true})
			})
			d.hands(id, "报销", asks)
			d.pass(time.Second)
			d.shows("这笔要不要报")
			d.shows("小鲸也拿不准。它知道的是：去年报过一笔差不多的，算的公司")
			d.shoot("aside-for-you")
			d.must(d.StopTask(context.Background(), 1))
		})
	})
}
