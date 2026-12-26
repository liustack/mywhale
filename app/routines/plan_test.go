package routines_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
	if p := routines.PlanOf(routines.Trigger{At: at}, now); p.Rhythm != routines.Once || !p.Trigger().At.Equal(at) || p.Words() != "2026 年 12 月 26 日 12:24，只做一次" {
		t.Errorf("只做一次的成了 %+v，%s", p, p.Words())
	}
	folder := routines.Trigger{Folder: "/Users/me/发票", Pattern: "*.pdf"}
	if p := routines.PlanOf(folder, now); p.Trigger() != folder || p.Words() != "「发票」里有 *.pdf 变了就做" {
		t.Errorf("盯文件夹的成了 %+v，%s", p, p.Words())
	}
	folder.Once = true
	if p := routines.PlanOf(folder, now); p.Trigger() != folder || p.Words() != "「发票」里有 *.pdf 变了就做，只等一次" {
		t.Errorf("只等一次的成了 %+v，%s", p, p.Words())
	}
	folder.Until = at
	if p := routines.PlanOf(folder, now); p.Trigger() != folder || p.Words() != "「发票」里有 *.pdf 变了就做，只等一次，最晚等到 2026 年 12 月 26 日 12:24" {
		t.Errorf("有最晚时间的成了 %+v，%s", p, p.Words())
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

// 换成英文界面，整句是英文的语序，填没填照样认得出。
func TestAPlanIsSaidInEnglish(t *testing.T) {
	tt := ui.NewTester(func() {}, 1, 1)
	tt.SetLocale("en")
	t.Cleanup(tt.Close)
	for cron, want := range map[string]string{
		"0 9 * * *": "Every day at 9:00 AM", "30 17 * * 1-5": "Every weekday at 5:30 PM", "0 9 * * 1,3,5": "Every Mon, Wed, Fri at 9:00 AM",
		"5 8 15 * *": "Monthly on the 15th at 8:05 AM", "0 */2 * * *": "Every 2 hours", "0 */1 * * *": "Every hour", "0 9 1 * 1": "On the schedule “0 9 1 * 1”",
	} {
		if got := plain(routines.PlanOf(routines.Trigger{Cron: cron}, now).Words()); got != want {
			t.Errorf("%q 说成「%s」，应当是「%s」", cron, got, want)
		}
	}
	for pattern, want := range map[string]string{"": "When a file in “发票” changes", "*.pdf": "When a file like *.pdf in “发票” changes"} {
		p := routines.PlanOf(routines.Trigger{Folder: "/Users/me/发票", Pattern: pattern}, now)
		if got := p.Words(); got != want {
			t.Errorf("%q 说成「%s」，应当是「%s」", pattern, got, want)
		}
	}
	if got, want := plain(routines.PlanOf(routines.Trigger{At: now.Add(26 * time.Hour)}, now).Words()), "Once, Dec 26, 2026 at 12:24 PM"; got != want {
		t.Errorf("只做一次的说成「%s」，应当是「%s」", got, want)
	}
}

// plain 把系统日期写法里的不换行窄空格换成平常的空格。
func plain(s string) string { return strings.ReplaceAll(s, "\u202f", " ") }
