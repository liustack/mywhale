package chat

import (
	"unicode/utf8"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// Tell 替你把一句话发出去，输入框里写了一半的不动。没发出去就说一声，返回 false。
func (t *Thread) Tell(text string) bool {
	if err := t.src.Send(t.Whale, Draft{Text: text}); err != nil {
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
