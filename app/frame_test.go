package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
)

// frameBudget 是一帧最多用多久。120 赫兹的屏幕一帧是 8.3 毫秒。
const frameBudget = 8 * time.Millisecond

// frameRounds 是同一段动作重复量几遍。每遍的同一帧做的事一样，取最短的那遍，
// 滤掉电脑正忙别的事时被抢走的时间。
const frameRounds = 4

const settle = time.Second

type ride struct {
	name   string
	frames int
	write  bool    // 它一直在写
	scroll float32 // 每帧滚多少
	made   int     // 平均每帧最多新建多少个节点
}

// TestLongTalkKeepsItsFrames 在一千条消息的对话里量每一帧：翻旧消息、在底下看它写、一边写一边翻。
func TestLongTalkKeepsItsFrames(t *testing.T) {
	for _, r := range []ride{
		{name: "翻旧消息", frames: 600, scroll: -90, made: 40},
		{name: "看它写", frames: 150, write: true, made: 2},
		{name: "边写边翻", frames: 150, write: true, scroll: -90, made: 40},
	} {
		t.Run(r.name, func(t *testing.T) {
			var took []time.Duration
			var made int
			rounds := frameRounds
			if racing { // 查竞争时慢很多倍，量不准，只数新建了多少
				rounds = 1
			}
			for range rounds {
				once, n := r.run(t)
				made = n
				if took == nil {
					took = once
				}
				for i := range took {
					took[i] = min(took[i], once[i])
				}
			}
			slices.Sort(took)
			at := func(share float64) time.Duration {
				return took[int(share*float64(len(took)-1))].Round(time.Microsecond)
			}
			t.Logf("%d 帧：p50 %v，p95 %v，最大 %v，每帧新建 %d 个节点", r.frames, at(0.5), at(0.95), at(1), made)
			if made > r.made {
				t.Errorf("每帧新建 %d 个节点，说好不超过 %d", made, r.made)
			}
			if !racing && at(0.95) > frameBudget {
				t.Errorf("p95 是 %v，超过 %v", at(0.95), frameBudget)
			}
		})
	}
}

// run 走一遍，回每帧用的时间和平均每帧新建的节点数。
func (r ride) run(t *testing.T) ([]time.Duration, int) {
	d := open(t, setup{history: 1000})
	defer d.Close()
	if r.write {
		if err := d.world.Services().Conversations.Stop(fake.Main); err != nil {
			t.Fatal(err)
		}
		d.step(60)
		d.world.Stream()
		d.step(5)
	}
	d.Advance(settle)
	was := d.Stats().Made
	took := make([]time.Duration, r.frames)
	for i := range took {
		if r.write {
			d.world.Step()
		}
		from := time.Now()
		if r.scroll != 0 {
			d.Scroll(ui.Point{X: 620, Y: 400}, 0, r.scroll)
		}
		d.Frame()
		took[i] = time.Since(from)
	}
	return took, (d.Stats().Made - was) / r.frames
}
