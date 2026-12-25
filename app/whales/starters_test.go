package whales_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// 每头鲸鱼的三句都不一样，认不出的职责会说进话里，不拿万能的话凑数。
func TestStartersFollowTheDuty(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		seen := map[string]string{}
		for _, duty := range []string{"", "中英互译", "陪我练英语口语", "记账、对账", "盯着夜里的构建", "查资料，给出处", "写稿、改稿", "照看家里的植物"} {
			for _, say := range whales.Starters(duty) {
				if was, ok := seen[say]; ok {
					t.Errorf("「%s」和「%s」说的是同一句：%s", was, duty, say)
				}
				seen[say] = duty
			}
		}
		for _, say := range whales.Starters("照看家里的植物") {
			if !strings.Contains(say, "照看家里的植物") {
				t.Errorf("没说是哪件事：%s", say)
			}
		}
		if got := whales.Starters("管理社交账号"); !strings.Contains(got[0], "管理社交账号") {
			t.Errorf("账号不是记账：%s", got[0])
		}
	}
}

// 职责是用户写的：英文界面里可以写中文，中文界面里也可以写英文，认出来的是同一类。
func TestStartersKnowTheDutyInEitherLanguage(t *testing.T) {
	cases := []struct {
		duties []string
		first  func() string
	}{
		{[]string{"帮我翻译合同", "Translate our docs", "Localization"}, locales.StarterTranslate1},
		{[]string{"陪我练口语", "Practice spoken Spanish with me"}, locales.StarterLanguage1},
		{[]string{"管发票和报销", "Bookkeeping and invoices", "Do my taxes"}, locales.StarterMoney1},
		{[]string{"盯着构建", "Watch the nightly builds", "on-call"}, locales.StarterWatch1},
		{[]string{"改代码", "Fix bugs in the app", "Software developer"}, locales.StarterCode1},
		{[]string{"回客服邮件", "Answer support email"}, locales.StarterMail1},
		{[]string{"做调研", "Research new papers"}, locales.StarterResearch1},
		{[]string{"改稿", "Edit my blog posts"}, locales.StarterWriting1},
		{[]string{"写周报", "Weekly reports and meeting notes"}, locales.StarterReport1},
		{[]string{"整理下载", "Keep my Downloads folder tidy"}, locales.StarterFiles1},
	}
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		for _, c := range cases {
			for _, duty := range c.duties {
				if got := whales.Starters(duty); got[0] != c.first() {
					t.Errorf("%s 界面，「%s」给的是 %q", tag, duty, got[0])
				}
			}
		}
	}
}

// 英文按词认，不认词中间的一截。认不出的职责带进话里，拉丁字母留得长一些。
func TestStartersReadEnglishByTheWord(t *testing.T) {
	apptest.In(t, "en")
	for _, duty := range []string{"Manage my social accounts", "Teach me SQL syntax", "Water the plants at the resort"} {
		if got := whales.Starters(duty); got[0] != locales.StarterJob1(duty) {
			t.Errorf("「%s」认成了别的：%q", duty, got[0])
		}
	}
}
