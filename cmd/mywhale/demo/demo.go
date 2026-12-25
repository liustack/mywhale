// Package demo 是一个演的 dsh：真引擎、真数据库，只有鲸鱼的话是假的。
// 它靠测试用的那套 Harness，所以只有带着 demo 标签编出来的程序和测试里才有它。
package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// Harness 是 -harness fake 用的假 dsh：每句话都会逐字回，第一句还会请你批准一件事。
// 话里带这些字就演别的：「写」再请你批准一次，「问」问你一个问题，「慢」说很久好让你叫停，
// 「断网」和「崩」演出事。它什么都不真做，批准了也不会真写文件。
type Harness struct {
	*enginetest.Harness
	mu     sync.Mutex
	whales map[string]int64 // 会话是哪头鲸鱼的
	met    map[int64]bool   // 说过话的鲸鱼
}

// New 给一个，里面还没有鲸鱼。
func New() *Harness {
	return &Harness{Harness: enginetest.NewHarness(complain{}, enginetest.NewDisk(), nil), whales: map[string]int64{}, met: map[int64]bool{}}
}

// complain 让测试用的 Harness 在测试外面也能用：不合规矩的调用记进日志。
type complain struct{ testing.TB }

func (complain) Helper()                   {}
func (complain) Error(a ...any)            { log.Println(a...) }
func (complain) Errorf(f string, a ...any) { log.Printf(f, a...) }
func (complain) Fatal(a ...any)            { log.Panicln(a...) }

func (d *Harness) NewSession(ctx context.Context, preset, dir string) (string, error) {
	id, err := d.Harness.NewSession(ctx, preset, dir)
	if err == nil {
		d.opened(id, preset)
	}
	return id, err
}

func (d *Harness) ResumeSession(ctx context.Context, id, preset, dir string) error {
	err := d.Harness.ResumeSession(ctx, id, preset, dir)
	if err == nil {
		d.opened(id, preset)
	}
	return err
}

func (d *Harness) Fork(ctx context.Context, session string, mark int64, preset, dir string) (string, error) {
	id, err := d.Harness.Fork(ctx, session, mark, preset, dir)
	if err == nil {
		d.opened(id, preset)
	}
	return id, err
}

func (d *Harness) opened(session, preset string) {
	var id int64
	if _, err := fmt.Sscanf(preset, "whale-%d", &id); err != nil {
		log.Printf("demo: %s: %v", preset, err)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.whales[session] = id
}

func (d *Harness) Send(ctx context.Context, p engine.Prompt) error {
	if p.Text != engine.TidyText {
		d.mu.Lock()
		id := d.whales[p.Session]
		d.mu.Unlock()
		d.Play(id, func(t *enginetest.Turn) { d.act(id, t) })
	}
	return d.Harness.Send(ctx, p)
}

// act 演一回合。
func (d *Harness) act(id int64, t *enginetest.Turn) {
	said := t.Prompt.Text
	if _, after, ok := strings.Cut(said, "</mywhale-note>"); ok { // 前面是引擎附上的
		said = after
	}
	d.mu.Lock()
	first := !d.met[id]
	d.met[id] = true
	d.mu.Unlock()
	has := func(words string) bool { return strings.Contains(said, words) }
	t.Pause(600 * time.Millisecond)
	switch {
	case has("断网"):
		t.Fail(engine.Offline, "demo")
	case has("崩"):
		go d.Crash()
		t.Hang()
	case has("慢"):
		speak(t, strings.Repeat("这一段会说很久，随时可以停下。", 40))
	case has("问"):
		got := t.Question(engine.Question{ID: "size", Text: "写多长？", Choices: []engine.Choice{{Label: "一屏", Detail: "扫一眼就够"}, {Label: "三页", Detail: "每一步都写"}}})
		if len(got) == 0 {
			speak(t, "好，那我先按一屏写。")
			return
		}
		speak(t, "好，就"+strings.Join(got[0].Choices, "、")+got[0].Text+"。")
	case first || has("写"):
		speak(t, "收到。我先看看这里有什么。")
		t.Use("bash", `{"command":"ls","description":"看看文件夹里有什么"}`, "")
		args, err := json.Marshal(map[string]string{"file_path": "计划.md", "content": "# 计划\n\n1. 列出要做的事\n2. 先做最急的一件\n3. 傍晚对一遍\n"})
		if err != nil {
			log.Panicln(err)
		}
		if t.Do("write", string(args), "把计划记下来") {
			speak(t, "记好了，在 **计划.md** 里，一共三步：\n\n1. 列出要做的事\n2. 先做最急的一件\n3. 傍晚对一遍")
		} else {
			speak(t, "好，不写。")
		}
	default:
		speak(t, "听见了："+strings.TrimSpace(said)+"\n\n要我先动手，还是先把想法理一遍？")
	}
	t.Spend(1200, 180, 4000, 128000)
}

// speak 一个字一个字地说。
func speak(t *enginetest.Turn, text string) {
	for _, r := range text {
		t.Say(string(r))
		t.Pause(25 * time.Millisecond)
	}
	t.Settle(text)
}
