package app_test

import (
	"math"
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
	toggle bool    // 右栏连着开关
	made   int     // 平均每帧最多新建多少个节点
}

// TestLongTalkKeepsItsFrames 在一千条消息的对话里量每一帧：翻旧消息、在底下看它写、一边写一边翻。
func TestLongTalkKeepsItsFrames(t *testing.T) {
	for _, r := range []ride{
		{name: "翻旧消息", frames: 600, scroll: -90, made: 40},
		{name: "看它写", frames: 150, write: true, made: 2},
		{name: "边写边翻", frames: 150, write: true, scroll: -90, made: 40},
		{name: "右栏开合", frames: 180, toggle: true, made: 2},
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
		if r.toggle && i%45 == 0 {
			d.Key(ui.Cmd|ui.Alt, ui.KeyI)
		}
		if r.scroll != 0 {
			d.Scroll(ui.Point{X: 620, Y: 400}, 0, r.scroll)
		}
		d.Frame()
		took[i] = time.Since(from)
	}
	return took, (d.Stats().Made - was) / r.frames
}

// TestPanelsSlideOnWholePixels 守着滑动不掉帧的原因：字要是停在半个像素上，
// 整屏的字形都得按新位置重画，第一次开合就会卡一下。
func TestPanelsSlideOnWholePixels(t *testing.T) {
	for name, k := range map[string]ui.Key{"左栏": ui.KeyS, "右栏": ui.KeyI} {
		t.Run(name, func(t *testing.T) {
			d := open(t, setup{history: 40})
			mark := map[string]string{"左栏": "资料员", "右栏": "写日报"}[name]
			talk := "是，要改两个文件，再跑一次发布检查。改动在下面，你看过我再动。"
			var seen int
			for range 2 {
				d.Key(ui.Cmd|ui.Alt, k)
				for range 30 {
					d.Frame()
					for _, text := range []string{mark, talk} {
						r, ok := d.Find(text)
						if !ok {
							continue
						}
						seen++
						if px := float64(r.X * 2); px != math.Trunc(px) {
							t.Fatalf("「%s」停在第 %v 个像素上", text, px)
						}
					}
				}
			}
			if seen < 60 {
				t.Fatalf("只看到 %d 次，标记找错了", seen)
			}
		})
	}
}
