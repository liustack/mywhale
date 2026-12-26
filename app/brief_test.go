package app

import (
	"testing"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/locales"
)

// 胶囊里连是哪一件都写不下时，各说各的那件事：说做成了的、卡住的、没守住的都不是在等你批准。
func TestTheShortWordsSayWhatKindOfThingWaits(t *testing.T) {
	for _, c := range []struct {
		name        string
		r           approvals.Request
		short, what string
	}{
		{"reached", approvals.Request{Reached: &approvals.Reached{Goal: "去东京"}}, locales.ReachedBrief(), "去东京"},
		{"stuck", approvals.Request{Stuck: &approvals.Stuck{What: "订酒店"}}, locales.StuckBrief(), "订酒店"},
		{"missed", approvals.Request{Stuck: &approvals.Stuck{Missed: true, What: "没对上账"}}, locales.MissedBrief(), "没对上账"},
		{"approval", approvals.Request{Title: "改文件"}, locales.TaskNeedsApproval(), "改文件"},
	} {
		if short, what := brief(pending.Item{Request: &c.r}); short != c.short || what != c.what {
			t.Errorf("%s: %q %q, want %q %q", c.name, short, what, c.short, c.what)
		}
	}
}
