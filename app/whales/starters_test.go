package whales_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/app/whales"
)

// 每头鲸鱼的三句都不一样，认不出的职责会说进话里，不拿万能的话凑数。
func TestStartersFollowTheDuty(t *testing.T) {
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
