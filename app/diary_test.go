package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

const (
	calendarSwitch  = "让鲸鱼用你的日历"
	remindersSwitch = "让鲸鱼用你的提醒事项"
)

// keeping 是停在日历或提醒事项上的连接器窗口。leave 是系统让它做到哪一步，空着就是还没打开过。
func keeping(t testing.TB, o prefsSetup, k connectors.Diary, leave connectors.Leave) *drawer {
	t.Helper()
	if o.world == nil {
		o.world = fake.New(func() time.Time { return noon }, 0)
	}
	if leave != "" {
		o.world.Diary(k, func(u *connectors.DiaryUse) { u.Leave = leave })
		if err := o.world.Services().Diaries.Set(k, true); err != nil {
			t.Fatal(err)
		}
	}
	d := connectorsIn(t, o)
	d.pick(t, k.Title())
	return d
}

// 一个开关，一次系统的提问，就都能用了。单独不给哪一头在「更多」里。
func TestTheCalendarIsTurnedOnOnceForAll(t *testing.T) {
	d := keeping(t, prefsSetup{still: true, h: 1100}, connectors.Calendar, "")
	if d.HasText(allow) || d.HasText("更多") {
		t.Errorf("还没打开就要授权了：%q", d.Texts())
	}
	d.do(t, calendarSwitch)
	if !d.HasText("等你选") || !d.HasText("系统问你的时候，选「允许完全访问」。") {
		t.Errorf("系统正在问，没说：%q", d.Texts())
	}
	if got := d.row(t, "日历").Name; got != "日历" {
		t.Errorf("正在问你，左边写着「%s」", got)
	}
	d.after()
	if !d.HasText("好了") || d.HasText(allow) {
		t.Errorf("允许了，写着 %q", d.Texts())
	}
	if on, every := d.uses(t, "日历"); !every || !slices.Contains(on, fake.Main) || !slices.Contains(on, fake.Release) {
		t.Errorf("开给了 %v，所有鲸鱼 %v", on, every)
	}
	d.do(t, "更多")
	d.give(t, "东京之行")
	d.after()
	if on, _ := d.uses(t, "日历"); slices.Contains(on, fake.Tokyo) || !slices.Contains(on, fake.Main) {
		t.Errorf("关掉一头以后开给了 %v", on)
	}
	d.do(t, "逐个设置")
	for _, want := range []string{"看日程", "加日程", "删日程"} {
		if !d.HasText(want) {
			t.Errorf("没有「%s」：%q", want, d.Texts())
		}
	}
	if d.HasText("list_events") || d.HasText("对方说只看不改") {
		t.Errorf("自带的写成了别人的：%q", d.Texts())
	}
	d.tier(t, "加日程", "直接用")
	if !d.HasText("「加日程」不会先问你。") || d.HasText("看日程不问你，要加、要改、要删都先问你。") {
		t.Errorf("改成不问了，还写着 %q", d.Texts())
	}
	d.tidy(t)

	// 关了就是每一头都没有。
	d.do(t, calendarSwitch)
	d.after()
	if on, _ := d.uses(t, "日历"); len(on) != 0 {
		t.Errorf("关了以后还开给 %v", on)
	}
}

// 和浏览器、操作电脑一样，去掉「所有鲸鱼」是改成点名，开关不动，关了再开点过名的还在。
func TestTheCalendarForWhalesByNameStaysOn(t *testing.T) {
	d := keeping(t, prefsSetup{still: true, h: 1100}, connectors.Calendar, connectors.LeaveAll)
	d.do(t, "更多")
	d.give(t, "所有鲸鱼，包括以后新建的")
	if on, _ := d.uses(t, "日历"); len(on) != 0 || d.who(t) != "还没给谁" || !d.HasText("好了") {
		t.Errorf("去掉所有鲸鱼以后开给 %v，写着「%s」", on, d.who(t))
	}
	d.give(t, "东京之行")
	if on, _ := d.uses(t, "日历"); !slices.Equal(on, []int64{fake.Tokyo}) || d.who(t) != "只有「东京之行」" {
		t.Errorf("点了一头以后开给 %v，写着「%s」", on, d.who(t))
	}
	d.do(t, calendarSwitch)
	if on, _ := d.uses(t, "日历"); len(on) != 0 || d.HasText("更多") {
		t.Errorf("关了以后还开给 %v：%q", on, d.Texts())
	}
	d.do(t, calendarSwitch)
	if on, _ := d.uses(t, "日历"); !slices.Equal(on, []int64{fake.Tokyo}) {
		t.Errorf("再打开，开给了 %v", on)
	}
	d.tidy(t)
}

// 系统让它做到哪一步，页上就说什么能用、什么不能用，不提底下是怎么做的。
func TestThePageSaysWhatWorksAndWhatDoesNot(t *testing.T) {
	const (
		calendars = "x-apple.systempreferences:com.apple.preference.security?Privacy_Calendars"
		reminders = "x-apple.systempreferences:com.apple.preference.security?Privacy_Reminders"
	)
	for _, c := range []struct {
		kind  connectors.Diary
		leave connectors.Leave
		says  string
		short string // 左边那一行
		goes  string // 点「去允许」去哪
	}{
		{connectors.Calendar, connectors.LeaveAll, "能看，也能加、改、删。", "", ""},
		{connectors.Calendar, connectors.LeaveNone, "你选了不允许，它看不到，也改不了。在系统设置里找到 MyWhale Calendar and Reminders，选「完全访问」。", "没允许", calendars},
		{connectors.Calendar, connectors.LeaveAddOnly, "你选了只能加日程。加新的可以，已有的它看不到，也改不了、删不掉。想让它看，在系统设置里找到 MyWhale Calendar and Reminders，选「完全访问」。", "只能加", calendars},
		{connectors.Calendar, connectors.LeaveUnknown, "这会儿查不到你允许了没有。", "", calendars},
		{connectors.Reminders, connectors.LeaveNone, "你选了不允许，它看不到，也改不了。在系统设置里打开 MyWhale Calendar and Reminders 后面的开关。", "没允许", reminders},
		{connectors.Reminders, connectors.LeaveRestricted, "管这台电脑的人不让用，只有他能改。", "没允许", ""},
	} {
		d := keeping(t, prefsSetup{still: true, h: 1100}, c.kind, c.leave)
		if !d.HasText(c.says) || d.HasText("好了") != (c.leave == connectors.LeaveAll) || d.HasText(allow) != (c.goes != "") {
			t.Errorf("%s %s：%q", c.kind, c.leave, d.Texts())
		}
		row := c.kind.Title()
		if c.short != "" {
			row += "，" + c.short
		}
		if got := d.row(t, c.kind.Title()).Name; got != row {
			t.Errorf("%s %s，左边写着「%s」", c.kind, c.leave, got)
		}
		for _, s := range d.Texts() {
			if low := strings.ToLower(s); strings.Contains(low, "dsh") || strings.Contains(low, "harness") || strings.Contains(low, "node") || strings.Contains(s, "终端") {
				t.Errorf("页上写着「%s」", s)
			}
		}
		if c.goes != "" {
			d.do(t, "去允许："+map[connectors.Diary]string{connectors.Calendar: "完全访问日历", connectors.Reminders: "访问提醒事项"}[c.kind])
			if got := d.OpenedURLs(); !slices.Equal(got, []string{c.goes}) {
				t.Errorf("%s %s，去了 %q", c.kind, c.leave, got)
			}
		}
	}
}

// 开不了就说为什么，也不给开关。
func TestTheCalendarSaysWhyItCannotBeTurnedOn(t *testing.T) {
	none := func(d *drawer, want string) {
		t.Helper()
		if _, ok := d.AccessByRole(ui.RoleSwitch, remindersSwitch); ok || !d.HasText(want) || d.HasText(allow) {
			t.Errorf("还能开，或者没说「%s」：%q", want, d.Texts())
		}
	}
	w := fake.New(func() time.Time { return noon }, 0)
	w.Diary(connectors.Reminders, func(u *connectors.DiaryUse) { u.Usable = false })
	none(keeping(t, prefsSetup{still: true, world: w}, connectors.Reminders, ""), "暂时用不了")
	w = fake.New(func() time.Time { return noon }, 0)
	w.AgeSystem()
	none(keeping(t, prefsSetup{still: true, world: w}, connectors.Reminders, ""), "要 macOS 14 或更新的。")
}

// 开着，系统却没让，右栏那一行说出来，点一下去那一页。
func TestTheCalendarNotAllowedShowsInHand(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}, h: 1100, w: theme.WindowWidth, world: w})
	went := int64(0)
	d.win.Connectors = func(at connectors.At) { went = at.ID }
	w.Diary(connectors.Calendar, func(u *connectors.DiaryUse) { u.Leave = connectors.LeaveNone })
	d.Advance(time.Second)
	if d.HasText("「日历」没允许") {
		t.Error("还没打开，就说没允许")
	}
	if err := w.Services().Diaries.Set(connectors.Calendar, true); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if !d.HasText("「日历」没允许") {
		t.Errorf("没说系统没允许：%q", d.Texts())
	}
	if d.tap(t, "连接器"); went != connectors.CalendarID {
		t.Errorf("点了去的是 %d", went)
	}
	d.tidy(t)
}

// 鲸鱼要用日历，开关关着：开关就在卡片上，拨的就是连接器窗口里那一个。还差系统那一步就带你去，
// 什么都不差了，它自己接着做。不是在卡片上拨开的，照旧叫你再跟它说一声。
func TestTheCalendarIsSwitchedOnFromItsCard(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	sv := d.world.Services()
	went := connectors.At{}
	d.win.Connectors = func(at connectors.At) { went = at }
	d.world.Diary(connectors.Calendar, func(u *connectors.DiaryUse) { u.Leave = connectors.LeaveAddOnly })
	d.world.Offer(fake.Tokyo, string(connectors.Calendar))
	d.Advance(time.Second)
	if !d.HasText(calendarSwitch) || !d.HasText("现在关着。打开以后它看得到你的日程，要加要改先问你。") || d.HasText("去打开…") {
		t.Fatalf("没有卡片：%q", d.Texts())
	}
	d.flip(t, calendarSwitch)
	if !sv.Diaries.Diary(connectors.Calendar).On {
		t.Fatal("拨了卡片上的开关，日历没开")
	}
	if !d.HasText("开着，不过你选了只能加日程，它看不到已有的。") || !d.HasText(allow) || len(d.world.WentOn(fake.Tokyo)) != 0 {
		t.Errorf("只让加的时候写着 %q，叫它接着做了 %v", d.Texts(), d.world.WentOn(fake.Tokyo))
	}
	if d.tap(t, allow); went.ID != connectors.CalendarID {
		t.Errorf("「%s」去了 %+v", allow, went)
	}
	d.world.Diary(connectors.Calendar, func(u *connectors.DiaryUse) { u.Leave = connectors.LeaveAll })
	d.Advance(time.Second)
	if !d.HasText("能用你的日历了") || !d.HasText("它接着做了") || d.HasText("再跟它说一声") || d.HasText(calendarSwitch) {
		t.Errorf("都好了还写着 %q", d.Texts())
	}
	if got := d.world.WentOn(fake.Tokyo); !slices.Equal(got, []string{string(connectors.Calendar)}) {
		t.Errorf("叫它接着做的是 %v", got)
	}
	cal := sv.Diaries.Diary(connectors.Calendar).Connector
	if err := sv.Connectors.SetForWhale(cal, fake.Tokyo, false); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if !d.HasText("开着，没给这头鲸鱼。谁能用由你定。") || !d.HasText("去看看") {
		t.Errorf("开着，没给这一头，写着 %q", d.Texts())
	}
	if err := sv.Connectors.SetForWhale(cal, fake.Tokyo, true); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if !d.HasText("再跟它说一声") || len(d.world.WentOn(fake.Tokyo)) != 1 {
		t.Errorf("在别处给了它，写着 %q，叫它接着做了 %v", d.Texts(), d.world.WentOn(fake.Tokyo))
	}
	d.tidy(t)
}

// 鲸鱼要用浏览器也是这张卡片，变的是写着的那一句。卡片上拨开的，中间差过几步，能用了它照样接着做。
func TestTheBrowserIsSwitchedOnFromItsCard(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	rack := d.world.Services().Connectors
	browser := func() connectors.Browser { return rack.Browser(fake.Tokyo) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	went := connectors.At{}
	d.win.Connectors = func(at connectors.At) { went = at }
	shows := func(why, act string) {
		t.Helper()
		d.Advance(time.Second)
		if !d.HasText("让鲸鱼用浏览器") || !d.HasText(why) {
			t.Fatalf("没写「%s」：%q", why, d.Texts())
		}
		went = connectors.At{}
		d.tap(t, act)
		if went.ID != connectors.BrowserID {
			t.Errorf("「%s」去了 %+v", act, went)
		}
	}
	must(rack.SetBrowser(false))
	d.world.Offer(fake.Tokyo, connectors.BrowserName)
	d.Advance(time.Second)
	if !d.HasText("现在关着。打开以后它在自己的窗口里看网页，要动手先问你。") || d.HasText("去打开…") {
		t.Fatalf("关着的时候写着 %q", d.Texts())
	}
	d.world.LoseChrome()
	d.flip(t, "让鲸鱼用浏览器")
	if !browser().On {
		t.Fatal("拨了卡片上的开关，浏览器没开")
	}
	shows("这台电脑没装 Google Chrome 或 Microsoft Edge", "去看看")
	id := slices.IndexFunc(rack.Connectors(), func(c connectors.Connector) bool { return c.Browser })
	must(rack.Try(rack.Connectors()[id].ID))
	shows("正在试", "去看看") // 还没试成，不能说能用了
	for range 60 {
		d.world.Step()
	}
	d.Advance(time.Second)
	if !d.HasText("能用浏览器了") || !d.HasText("它接着做了") || d.HasText("让鲸鱼用浏览器") {
		t.Errorf("都好了还写着 %q", d.Texts())
	}
	if got := d.world.WentOn(fake.Tokyo); !slices.Equal(got, []string{connectors.BrowserName}) {
		t.Errorf("叫它接着做的是 %v", got)
	}
	must(rack.SetForWhale(rack.Connectors()[id].ID, fake.Tokyo, false))
	shows("开着，没给这头鲸鱼。谁能用由你定。", "去看看")
	d.tidy(t)
}

// changes 是要改日历的几张审批，各种样子都有。
func changes() map[string]approvals.Request {
	return map[string]approvals.Request{
		"add": {Title: "在日历里加「和小王吃饭」", Icon: "calendar", Facts: []approvals.Fact{
			{Icon: "clock", Name: "时间", Now: "明天 12:00 到 13:30"}, {Icon: "calendar", Name: "日历", Now: "个人"},
			{Icon: "mappin.and.ellipse", Name: "地点", Now: "静安寺那家本帮菜"}, {Icon: "bell", Name: "提醒", Now: "提前 30 分钟提醒"},
			{Icon: "text.alignleft", Name: "备注", Now: "他不吃香菜。\n带上次借的书，还有合同的两份复印件，他要当场签一份带走。"},
		}},
		"move": {Title: "改日历里的「周会」", Icon: "calendar", Facts: []approvals.Fact{
			{Icon: "clock", Name: "时间", Changes: true, Was: "周二 10:00 到 11:00", Now: "周三 15:00 到 16:00"},
			{Icon: "calendar", Name: "日历", Now: "工作"}, {Icon: "mappin.and.ellipse", Name: "地点", Changes: true, Now: "三楼小会议室"},
			{Icon: "person.2", Now: "还请了 3 个人。"}, {Icon: "repeat", Now: "只动这一次，同一组别的不变。"},
		}},
		"delete": {Title: "从日历里删掉「周会」和以后的每一次", Loses: true, Icon: "calendar", Facts: []approvals.Fact{
			{Icon: "clock", Name: "时间", Now: "周二 10:00 到 11:00"}, {Icon: "calendar", Name: "日历", Now: "工作"}, {Icon: "person.2", Now: "还请了 3 个人。"},
		}},
		"complete": {Title: "勾掉提醒事项「交房租」", Icon: "list.bullet", Facts: []approvals.Fact{
			{Icon: "clock", Name: "到期", Now: "今天"}, {Icon: "list.bullet", Name: "列表", Now: "家里"}, {Icon: "repeat", Now: "它是重复的，下一次照常提醒。"},
		}},
		"trash": {Title: "把 旧的、IMG_2041.HEIC、安装器.dmg 移到废纸篓", Icon: kit.SymDelete, Facts: []approvals.Fact{
			{Icon: kit.SymFolder, Now: "~/Downloads/旧的"}, {Icon: kit.SymFile, Now: "~/Downloads/IMG_2041.HEIC"},
			{Icon: kit.SymFile, Now: "~/Library/Mobile Documents/com~apple~CloudDocs/安装/一个名字特别长的文件夹/再套一层/安装器.dmg"},
		}},
	}
}

// 要改日历的卡片一行一项，看得到的和读屏念的都说清从什么改成什么。
func TestTheCardOfAnEventSaysWhatChanges(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	d.world.Asks(fake.Tokyo, changes()["move"])
	d.Advance(time.Second)
	for _, want := range []string{"改日历里的「周会」", "周二 10:00 到 11:00 → 周三 15:00 到 16:00", "没有 → 三楼小会议室", "还请了 3 个人"} {
		if !d.HasText(want) {
			t.Errorf("没写「%s」：%q", want, d.Texts())
		}
	}
	for _, want := range []string{"时间：从 周二 10:00 到 11:00 改成 周三 15:00 到 16:00", "日历：工作"} {
		if !slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Name == want }) {
			t.Errorf("读屏念不出「%s」", want)
		}
	}
	d.tidy(t)
}

// TestTourCalendar 把日历和提醒事项的每种样子都拍一张，给人看，不比对。
func TestTourCalendar(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		page := func(name string, k connectors.Diary, l connectors.Leave) *drawer {
			d := keeping(t, prefsSetup{dark: dark, h: 700}, k, l)
			d.SetSystemMenus(false)
			d.shoot(t, name+tag)
			return d
		}
		d := page("calendar-off", connectors.Calendar, "")
		d.do(t, calendarSwitch)
		d.shoot(t, "calendar-asking"+tag)
		page("calendar-unasked", connectors.Calendar, connectors.LeaveUnasked)
		page("calendar-none", connectors.Calendar, connectors.LeaveNone)
		page("calendar-add-only", connectors.Calendar, connectors.LeaveAddOnly)
		page("reminders-restricted", connectors.Reminders, connectors.LeaveRestricted)
		page("reminders-all", connectors.Reminders, connectors.LeaveAll)
		d = keeping(t, prefsSetup{dark: dark, h: 1300}, connectors.Calendar, connectors.LeaveAll)
		d.do(t, "更多")
		d.do(t, "逐个设置")
		d.shoot(t, "calendar-more"+tag)

		for name, leave := range map[string]connectors.Leave{"off": "", "barred": connectors.LeaveNone, "add-only": connectors.LeaveAddOnly, "ready": connectors.LeaveAll, "left-out": connectors.LeaveAll} {
			d := calm(t, setup{still: true, dark: dark}, fake.Tokyo)
			d.world.Offer(fake.Tokyo, string(connectors.Calendar))
			if leave != "" {
				d.world.Diary(connectors.Calendar, func(u *connectors.DiaryUse) { u.Leave = leave })
				if err := d.world.Services().Diaries.Set(connectors.Calendar, true); err != nil {
					t.Fatal(err)
				}
			}
			if name == "left-out" {
				sv := d.world.Services()
				if err := sv.Connectors.SetForWhale(sv.Diaries.Diary(connectors.Calendar).Connector, fake.Tokyo, false); err != nil {
					t.Fatal(err)
				}
			}
			d.Advance(time.Second)
			d.shoot(t, "offer-"+name+tag)
		}
		for name, r := range changes() {
			d := calm(t, setup{still: true, dark: dark}, fake.Tokyo)
			d.world.Asks(fake.Tokyo, r)
			d.Advance(time.Second)
			d.shoot(t, "approval-"+name+tag)
		}
	}
}

// 要移到废纸篓的那张卡片画得出来，每样占一行，写全在哪。
func TestTheCardAboutTheTrashListsWhereEachIs(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	d.world.Asks(fake.Tokyo, changes()["trash"])
	d.Advance(time.Second)
	for _, want := range []string{"把 旧的、IMG_2041.HEIC、安装器.dmg 移到废纸篓", "~/Downloads/旧的", "~/Downloads/IMG_2041.HEIC"} {
		if !d.HasText(want) {
			t.Errorf("没写「%s」：%q", want, d.Texts())
		}
	}
	d.tidy(t)
}

// TestTourBrowserOffer 把要用浏览器的那张卡片的每种样子都拍一张，给人看，不比对。
func TestTourBrowserOffer(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for tag, o := range map[string]setup{"-light": {still: true}, "-dark": {still: true, dark: true}, "-en": {still: true, lang: "en"}} {
		for _, name := range []string{"off", "left-out", "no-chrome", "ready"} {
			d := calm(t, o, fake.Tokyo)
			rack := d.world.Services().Connectors
			err := rack.SetBrowser(name != "off")
			switch i := slices.IndexFunc(rack.Connectors(), func(c connectors.Connector) bool { return c.Browser }); name {
			case "left-out":
				err = rack.SetForWhale(rack.Connectors()[i].ID, fake.Tokyo, false)
			case "no-chrome":
				d.world.LoseChrome()
			}
			if err != nil {
				t.Fatal(err)
			}
			d.world.Offer(fake.Tokyo, connectors.BrowserName)
			d.Advance(time.Second)
			d.shoot(t, "offer-browser-"+name+tag)
		}
	}
}
