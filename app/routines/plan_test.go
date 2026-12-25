package routines_test

import (
	"testing"
	"time"

	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/routines"
)

var now = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)

// 编辑页上的几格和 cron 互相换得来，换不出的原样留着，不能悄悄改掉你原来定的时间。
func TestAPlanGivesBackTheSameTrigger(t *testing.T) {
	for cron, want := range map[string]string{
		"0 9 * * *": "每天 09:00", "30 17 * * 1-5": "每个工作日 17:30", "0 9 * * 1,3": "每周一、三 09:00", "5 8 15 * *": "每月 15 号 08:05",
		"0 */2 * * *": "每 2 小时", "0 23,0-7 * * *": "按「0 23,0-7 * * *」", "0 9 1 * 1": "按「0 9 1 * 1」", "0 8 1 3 *": "按「0 8 1 3 *」",
		"0 9 * * MON": "按「0 9 * * MON」", "*/10 * * * *": "按「*/10 * * * *」", "0 25 * * *": "按「0 25 * * *」", "": "每天 09:00",
	} {
		p := routines.PlanOf(routines.Trigger{Cron: cron}, now)
		if got := p.Words(); got != want {
			t.Errorf("%q 说成「%s」，应当是「%s」", cron, got, want)
		}
		if got := p.Trigger().Cron; cron != "" && got != cron {
			t.Errorf("%q 换回来成了 %q", cron, got)
		}
	}
	at := now.Add(26 * time.Hour)
	if p := routines.PlanOf(routines.Trigger{At: at}, now); p.Rhythm != routines.Once || !p.Trigger().At.Equal(at) || p.Words() != "2026-12-26 12:24，只做一次" {
		t.Errorf("只做一次的成了 %+v，%s", p, p.Words())
	}
	folder := routines.Trigger{Folder: "/Users/me/发票", Pattern: "*.pdf"}
	if p := routines.PlanOf(folder, now); p.Trigger() != folder || p.Words() != "「发票」里有 *.pdf 变了就做" {
		t.Errorf("盯文件夹的成了 %+v，%s", p, p.Words())
	}
}

// 填没填「只看这样的文件」看的是填了什么，填的恰好是「文件」两个字也算填了。
func TestAPatternIsGivenOrNot(t *testing.T) {
	for pattern, want := range map[string]string{"": "「发票」里有文件变了就做", "  ": "「发票」里有文件变了就做", "文件": "「发票」里有 文件 变了就做"} {
		p := routines.PlanOf(routines.Trigger{Folder: "/Users/me/发票", Pattern: pattern}, now)
		if got := p.Words(); got != want {
			t.Errorf("%q 说成「%s」，应当是「%s」", pattern, got, want)
		}
	}
}
