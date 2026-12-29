package chat

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
)

// About 是同一条对话的另一个输入框，写在正看着的 path 那一页底下：话照样进这条对话，那个文件跟着去。
// 写了一半的只留在这里，不进对话的草稿。sent 在话交出去以后叫，after 是交之前对话里最新的那一条。
func (t *Thread) About(path string, sent func(after int64)) *Thread {
	return &Thread{
		Whale: t.Whale, src: about{t.src, t, path, sent}, byID: map[int64]*line{}, whole: true, beside: true,
		Text: ui.NewSignal(""), NewGoal: ui.NewSignal(false), Goals: func() bool { return false }, Files: ui.NewSignalFunc([]Attachment(nil), nil), Points: ui.NewSignalFunc([]kit.Pointed(nil), nil), Pace: t.Pace,
		News: ui.NewSignal(0), typing: ui.NewSignal(false), found: newFound(), lines: ui.NewSignalFunc([]*line(nil), nil),
	}
}

// Beside 报告它是不是 About 给的。
func (t *Thread) Beside() bool { return t.beside }

type about struct {
	Conversations
	talk *Thread
	path string
	sent func(after int64)
}

func (about) SaveDraft(int64, string) {}

func (a about) Send(whale int64, d Draft) error {
	info, err := os.Stat(a.path)
	if err != nil {
		return err
	}
	it := Attachment{Name: filepath.Base(a.path), Path: a.path, Size: info.Size(), Shape: files.Measure(a.path), InPlace: true}
	d.Attachments = append([]Attachment{it}, slices.DeleteFunc(slices.Clone(d.Attachments), func(x Attachment) bool { return x.Path == a.path })...)
	after := ui.Untrack(func() int64 { return a.talk.Newest(func(Entry) bool { return true }) })
	if err := a.Conversations.Send(whale, d); err != nil {
		return err
	}
	a.talk.ToLatest()
	a.sent(after)
	return nil
}
