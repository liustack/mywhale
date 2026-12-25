package chat

import "unicode/utf8"

// Fill 替你把一句话写进输入框，不发，光标落在末尾。写进去算一次编辑，撤销能回到原来的字。
func (t *Thread) Fill(text string) {
	if t.field == nil {
		t.Text.Set(text)
		return
	}
	t.field.ReplaceText(0, utf8.RuneCountInString(t.Text.Peek()), text)
	t.field.Focus()
}
