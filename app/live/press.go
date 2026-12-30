package live

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 系统通知上的按钮和输入框。哪些事能在通知上办由引擎定，这里写字，写不下就不给。

// Button 是通知上的一颗按钮，按了把 Press 交给 Live.Press。
type Button struct {
	Title string
	Press engine.Press
	// Field 是 engine.PressReply 那一颗打开的输入框，写的放进 Press.Text。别的按钮没有。
	Field Field
}

// Field 是一个输入框上的字：空着时的提示，和交出去的那颗按钮。
type Field struct{ Hint, Send string }

// buttonText 是一颗按钮最多多少个字。再长系统会截掉，按的人看不全选的是什么。
const buttonText = 32

// Buttons 是一条通知上的按钮，照该显示的顺序。
func (l *Live) Buttons(n engine.Notification) []Button {
	_, all := l.offered(n)
	return all
}

// offered 是能当场办的通知上的正文和按钮。正文写全了才有按钮：看不全就不该在这里定。
func (l *Live) offered(n engine.Notification) (text string, all []Button) {
	if n.Offer == engine.OfferNone && !n.Reply || len(n.About) != 1 || n.About[0].Ask == nil {
		return "", nil
	}
	a := *n.About[0].Ask
	add := func(title string, p engine.Press) {
		p.Ask, p.At = a.ID, a.At
		all = append(all, Button{Title: title, Press: p})
	}
	var lines []string
	switch n.Offer {
	case engine.OfferNone, engine.OfferAnswers:
		lines = append(lines, oneLine(a.Text))
		for i, c := range a.Choices {
			if n.Offer == engine.OfferAnswers {
				add(oneLine(c.Label), engine.Press{Do: engine.PressAnswer, Choice: i})
			}
			if c.Detail != "" {
				lines = append(lines, locales.JoinColon(oneLine(c.Label), oneLine(c.Detail)))
			} else if n.Offer == engine.OfferNone { // 按钮上没有的，写在这里
				lines = append(lines, oneLine(c.Label))
			}
		}
	case engine.OfferDecision:
		r, yes, no := l.lay(a, false), "", locales.ApprovalDeny()
		if r.Goal != nil {
			yes, no = locales.NoticesApproveWhale(r.Goal.Codename), locales.ApprovalGoalDrop()
			lines = append(lines, r.Title, oneLine(r.Goal.Goal))
		} else {
			path := given(a, "file_path")
			yes = locales.NoticesApproveWrite(filepath.Base(path))
			lines = append(lines, locales.ApprovalWrite(l.short(path)))
		}
		if r.Why != "" {
			lines = append(lines, oneLine(r.Why))
		}
		add(yes, engine.Press{Do: engine.PressApprove})
		add(no, engine.Press{Do: engine.PressDeny})
	}
	if n.Reply {
		title := locales.QuestionAnswer()
		if len(all) > 0 { // 旁边是选项
			title = locales.QuestionOwn()
		}
		add(title, engine.Press{Do: engine.PressReply})
		all[len(all)-1].Field = Field{Hint: locales.QuestionOwn(), Send: locales.QuestionAnswer()}
	}
	text = strings.Join(lines, "\n")
	if utf8.RuneCountInString(text) > newsText {
		return "", nil
	}
	for _, b := range all {
		if utf8.RuneCountInString(b.Title) > buttonText {
			return "", nil
		}
	}
	return text, all
}

// given 是一张审批的参数里的一段字。引擎说能在通知上定的，这几样都在。
func given(a engine.Ask, name string) string {
	var args map[string]any
	if json.Unmarshal(a.Args, &args) != nil {
		return ""
	}
	text, _ := args[name].(string)
	return text
}

// Press 办一颗按钮说的事，和在卡片上点一样。引擎起来以后才能叫。
func (l *Live) Press(p engine.Press) error {
	done, err := l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	return plain(l.eng.Press(l.ctx, p))
}

// Unanswered 报告通知上写的那句答的提问是不是还等着，等着就值得把字留给卡片。读不出来就当不等了，照实说一声。
func (l *Live) Unanswered(p engine.Press) bool {
	waits, err := l.eng.Unanswered(l.ctx, p)
	if err != nil && l.ctx.Err() == nil {
		l.faults.tell(plain(err))
	}
	return waits
}
