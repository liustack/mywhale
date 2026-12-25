package fake_test

import (
	"testing"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
)

func steps(w *fake.World, n int) {
	for range n {
		w.Step()
	}
}

func TestThreadsLiveNextToTheChat(t *testing.T) {
	w := world(t)
	sv := w.Services()
	all := sv.Threads.Threads(fake.Main)
	if len(all) != 2 || all[0].Unread+all[1].Unread == 0 {
		t.Fatalf("一开始有 %+v", all)
	}
	root := all[0].Root
	e, ok := sv.Threads.Root(fake.Main, root)
	if !ok || e.Side == nil || e.Side.Replies != all[0].Replies {
		t.Fatalf("主对话那一条是 %+v", e.Side)
	}
	var side *chat.Side
	_, _, stop := sv.Conversations.Watch(fake.Main, 50, func(ev chat.Event) {
		if ev.What == chat.Changed && ev.Entry.ID == root {
			side = ev.Entry.Side
		}
	})
	defer stop()
	main := len(sv.Conversations.Entries(fake.Main, 0, 5000))
	if err := sv.Threads.Send(fake.Main, root, chat.Draft{Text: "再说说"}); err != nil {
		t.Fatal(err)
	}
	steps(w, 40)
	if side == nil || side.Pace != chat.Busy || !side.Mine && side.Last == "" {
		t.Errorf("它在写的时候 %+v", side)
	}
	steps(w, 2000)
	if side.Replies != all[0].Replies+2 || side.Pace != chat.Resting {
		t.Errorf("写完以后 %+v", side)
	}
	if n := len(sv.Conversations.Entries(fake.Main, 0, 5000)); n != main {
		t.Errorf("串里的话进了主对话")
	}
	sv.Threads.Seen(fake.Main, root)
	if side.Unread != 0 {
		t.Errorf("看过了 %+v", side)
	}
	root = w.AskAside(fake.Main)
	var item int64
	for _, it := range sv.Pending.Items() {
		if it.Thread == root {
			item = it.Request.ID
		}
	}
	if item == 0 || !side.Waiting && root == side.Root || sv.Whales.Whales()[0].Aside.State != whales.Waiting {
		t.Errorf("串里的审批没到等你处理里")
	}
	if err := sv.Desk.Approve(item); err != nil {
		t.Fatal(err)
	}
	if hits := sv.Conversations.Search("再说说", 10); len(hits) != 1 || hits[0].Thread == 0 || hits[0].Whale != fake.Main {
		t.Errorf("搜到 %+v", hits)
	}
}
