package chat

import (
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// Tell 替你把一句话发出去，带上 paths 那些文件，输入框里写了一半的不动。没发出去就说一声，返回 false。
func (t *Thread) Tell(text string, paths ...string) bool {
	d, gone := Draft{Text: text}, 0
	for _, p := range paths {
		if a, ok := t.attachment(p); ok {
			d.Attachments = append(d.Attachments, a)
		} else {
			gone++
		}
	}
	if gone > 0 { // 放上来以后又没了的，不少带几个照样发出去
		ui.Current().AddToast(ui.Toast{Title: locales.WindowDropRefused(gone), Description: locales.WindowDropRefusedDetail()})
		return false
	}
	if err := t.src.Send(t.Whale, d); err != nil {
		kit.Tell(locales.ChatUnsent(), err)
		return false
	}
	t.ToLatest()
	return true
}

// Fill 替你把一句话写进输入框，不发，光标落在末尾。写进去算一次编辑，撤销能回到原来的字。
func (t *Thread) Fill(text string) {
	if t.field == nil {
		t.Text.Set(text)
		return
	}
	t.field.ReplaceText(0, utf8.RuneCountInString(t.Text.Peek()), text)
	t.field.Focus()
}

// Typing 报告光标是不是在这条对话的输入框里。
func (t *Thread) Typing() bool { return t.typing.Get() }
