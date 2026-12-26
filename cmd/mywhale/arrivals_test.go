package main

import (
	"reflect"
	"testing"
	"time"
)

// inbox 是一份假的钟和收件人。
type inbox struct {
	*arrivals
	later []func()
	got   [][]string
	// refused 是说了哪几条链接没收。
	refused []error
}

func newInbox() *inbox {
	b := &inbox{}
	b.arrivals = newArrivals(func(files []string, refused error) {
		if b.got = append(b.got, files); refused != nil {
			b.refused = append(b.refused, refused)
		}
	})
	b.after = func(_ time.Duration, do func()) { b.later = append(b.later, do) }
	return b
}

// pass 让等着的都到时间。
func (b *inbox) pass() {
	due := b.later
	b.later = nil
	for _, do := range due {
		do()
	}
}

func TestFilesThatComeBeforeTheWindowWaitForIt(t *testing.T) {
	b := newInbox()
	b.come("/a/一.pdf")
	b.come("/a/二.pdf")
	b.pass()
	if len(b.got) != 0 {
		t.Fatalf("窗口还没好就交出去了 %q", b.got)
	}
	b.open()
	b.pass()
	b.pass()
	if want := [][]string{{"/a/一.pdf", "/a/二.pdf"}}; !reflect.DeepEqual(b.got, want) {
		t.Errorf("窗口好了以后交出去 %q，应当是 %q，只交一次", b.got, want)
	}
}

func TestFilesThatComeTogetherAreOneBatch(t *testing.T) {
	b := newInbox()
	b.open()
	b.pass()
	b.come("/a/一.pdf")
	first := b.later
	b.later = nil
	b.come("/a/二.pdf") // 头一个还在等
	for _, do := range first {
		do()
	}
	if len(b.got) != 0 {
		t.Fatalf("后面还在来就交出去了 %q", b.got)
	}
	b.pass()
	b.come("/a/三.pdf")
	b.pass()
	if want := [][]string{{"/a/一.pdf", "/a/二.pdf"}, {"/a/三.pdf"}}; !reflect.DeepEqual(b.got, want) {
		t.Errorf("交出去 %q，应当是 %q", b.got, want)
	}
}
