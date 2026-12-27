package connectors_test

import (
	"testing"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/connectors"
)

// 哪个连接器里的哪个工具，挨着汉字的字母才空一格，和别处放名字一样。
func TestAToolIsSpacedLikeANameInASentence(t *testing.T) {
	for _, c := range []struct{ place, tool, en, zh string }{
		{"邮箱", "send_email", "send_email in 邮箱", "邮箱里的 send_email"},
		{"GitHub", "list_issues", "list_issues in GitHub", "GitHub 里的 list_issues"},
		{"日历", "「看日程」", "「看日程」 in 日历", "日历里的「看日程」"},
	} {
		for tag, want := range map[string]string{"en": c.en, "zh-Hans": c.zh} {
			apptest.In(t, tag)
			if got := connectors.ToolOf(c.place, c.tool); got != want {
				t.Errorf("%s 写成「%s」，应当是「%s」", tag, got, want)
			}
		}
	}
}
