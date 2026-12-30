package app_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/locales"
)

const (
	flash = "DeepSeek-V4.1-Flash"
	pro   = "DeepSeek-V4-Pro"
)

// drops 点开写着 name 的弹出菜单，挑一项。items 是菜单里有哪几项。
func (d *desk) drops(t *testing.T, name, item string) (items []string) {
	t.Helper()
	d.tap(t, name)
	menu := d.SystemMenu()
	if menu == nil {
		t.Fatalf("「%s」没点开菜单", name)
	}
	for _, it := range menu.Items {
		if it.Label != "" {
			items = append(items, it.Label)
		}
	}
	if err := d.ChooseMenuItem(item); err != nil {
		t.Fatal(err)
	}
	d.Advance(settle)
	return items
}

func (d *desk) shows(t *testing.T, name string, want bool) {
	t.Helper()
	if _, ok := d.starts(name); ok != want {
		t.Errorf("「%s」在画面上是 %v，应当是 %v：%q", name, ok, want, d.Texts())
	}
}

// 设置里给所有鲸鱼选。想多深跟着换过去，换回平常的就等于没选过，所以默认换了它也跟着换。
func TestChoosingTheModelOfAllWhales(t *testing.T) {
	d := prefs(t, prefsSetup{pane: app.PaneGeneral, still: true})
	chosen := func(want models.Choice) {
		t.Helper()
		if got := d.world.Services().Models.List().Choice; got != want {
			t.Errorf("存的是 %+v，应当是 %+v", got, want)
		}
	}
	d.shows(t, "模型，"+flash, true)
	d.shows(t, "推理等级，High", true)
	if !d.HasText(locales.ModelFlashDetail()) {
		t.Errorf("没说它好在哪：%q", d.Texts())
	}
	if got := d.drops(t, "推理等级", "Max"); !slices.Equal(got, []string{"Off", "Low", "High", "Max"}) {
		t.Errorf("能选的几档是 %q", got)
	}
	chosen(models.Choice{Model: "deepseek-flash", Effort: "max"})
	if got := d.drops(t, "模型", pro); !slices.Equal(got, []string{flash, pro}) {
		t.Errorf("能选的模型是 %q", got)
	}
	chosen(models.Choice{Model: "deepseek-v4-pro", Effort: "max"})
	d.shows(t, "模型，"+pro, true)
	d.shows(t, "推理等级，Max", true)
	if !d.HasText(locales.ModelProDetail()) {
		t.Errorf("没说它贵：%q", d.Texts())
	}
	d.drops(t, "推理等级", "High")
	chosen(models.Choice{Model: "deepseek-v4-pro"})
	d.tidy(t)
}

// 只显示眼前这个模型有的档位，一档都没有就没有那一行。换过去它没有的那一档，用它平常的。
func TestOnlyTheEffortsAModelHas(t *testing.T) {
	d := prefs(t, prefsSetup{pane: app.PaneGeneral, still: true})
	l := d.world.Services().Models.List()
	l.Models = append(l.Models, models.Model{ID: "tiny", Name: "Tiny"}, models.Model{ID: "two", Name: "Two", Efforts: []models.Effort{{ID: "low", Name: "Low"}, {ID: "high", Name: "High"}}, Effort: "low"})
	l.Choice = models.Choice{Model: "deepseek-v4-pro", Effort: "max"}
	d.world.OfferModels(l)
	d.Advance(settle)
	d.drops(t, "模型", "Two")
	if got := d.drops(t, "推理等级，Low", "High"); !slices.Equal(got, []string{"Low", "High"}) {
		t.Errorf("能选的几档是 %q", got)
	}
	d.drops(t, "模型", "Tiny")
	d.shows(t, "推理等级", false)
	if got := d.world.Services().Models.List().Choice; got != (models.Choice{Model: "tiny"}) {
		t.Errorf("存的是 %+v", got)
	}
}

// DeepSeek Harness 还没起来过，不知道有哪些，就不摆出来。选的那个没了，写着用不了，能换别的。
func TestModelsThatAreNotThere(t *testing.T) {
	d := prefs(t, prefsSetup{pane: app.PaneGeneral, still: true})
	l := d.world.Services().Models.List()
	d.world.OfferModels(models.List{})
	d.Advance(settle)
	d.shows(t, "模型", false)
	l.Choice = models.Choice{Model: "deepseek-v3"}
	d.world.OfferModels(l)
	d.Advance(settle)
	d.shows(t, "模型，deepseek-v3", true)
	d.shows(t, "推理等级", false)
	if !d.HasText(locales.ModelGoneDetail()) {
		t.Errorf("没说用不了：%q", d.Texts())
	}
	d.drops(t, "模型", flash)
	d.shows(t, "推理等级，High", true)
}

// 右栏里平常只多一行收着的「高级」。给一头另选以后，别的不动，再来时摊开着，能跟回设置里的。
func TestOneWhaleWithItsOwnModel(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Accounts}, still: true})
	d.shows(t, "模型", false)
	d.tap(t, "高级")
	d.shows(t, "模型，和设置里一样", true)
	d.shows(t, "推理等级", false)
	if got := d.drops(t, "模型", pro); !slices.Equal(got, []string{"和设置里一样", flash, pro}) {
		t.Errorf("能选的是 %q", got)
	}
	d.drops(t, "推理等级，High", "Low")
	for _, k := range d.pod() {
		want := models.Choice{}
		if k.ID == fake.Accounts {
			want = models.Choice{Model: "deepseek-v4-pro", Effort: "low"}
		}
		if k.Model != want {
			t.Errorf("「%s」的模型是 %+v，应当是 %+v", k.Name, k.Model, want)
		}
	}
	d.tidy(t)

	d.win.Go(fake.Main)
	d.Advance(settle)
	d.shows(t, "模型", false)
	d.win.Go(fake.Accounts)
	d.Advance(settle)
	d.drops(t, "模型，"+pro, "和设置里一样")
	d.shows(t, "推理等级", false)
	if got := d.whale(fake.Accounts).Model; got != (models.Choice{}) {
		t.Errorf("跟回去以后存的是 %+v", got)
	}
}

// 选的模型用不了，那一行就是一张菜单，列账号能用的，就地换。自己选过的换它自己的，跟着设置的换设置里那个，
// 哪儿都不用去。
func TestAnotherModelRightThere(t *testing.T) {
	var to []app.Pane
	d := openWith(t, setup{saved: app.Saved{Whale: fake.Accounts}, still: true}, func(w *app.Window) { w.Settings = func(p app.Pane) { to = append(to, p) } })
	d.world.SetProblem(health.ModelGone)
	d.Advance(settle)
	if got := d.drops(t, locales.HealthChooseModel(), pro); !slices.Equal(got, []string{flash, pro}) {
		t.Errorf("能换的是 %q", got)
	}
	if got := d.world.Services().Models.List().Choice; got != (models.Choice{Model: "deepseek-v4-pro"}) {
		t.Errorf("设置里存的是 %+v", got)
	}
	if got := d.whale(fake.Accounts).Model; got != (models.Choice{}) {
		t.Errorf("跟着设置的那头另存了 %+v", got)
	}
	if err := d.world.Services().Whales.SetModel(fake.Accounts, models.Choice{Model: "deepseek-v3", Effort: "max"}); err != nil {
		t.Fatal(err)
	}
	d.world.SetProblem(health.ModelGone)
	d.Advance(settle)
	d.drops(t, locales.HealthChooseModel(), flash)
	if got := d.whale(fake.Accounts).Model; got != (models.Choice{Model: "deepseek-flash", Effort: "max"}) {
		t.Errorf("自己选过的那头存的是 %+v", got)
	}
	if len(to) != 0 {
		t.Errorf("去了设置：%q", to)
	}
	d.shows(t, "高级", true)
	d.shows(t, "模型", false) // 右栏也没打开
	d.tidy(t)
}

// 给人看的：设置里那一组，右栏的「高级」收着、摊开、点开菜单。菜单由窗口自己画，真的是系统的菜单。
func TestModelLooks(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, dark := range []bool{false, true} {
			tag := lang + map[bool]string{false: "-light", true: "-dark"}[dark]
			t.Run(tag, func(t *testing.T) {
				var locale string
				if lang == "en" {
					locale = "en"
					apptest.In(t, locale)
				}
				p := prefs(t, prefsSetup{pane: app.PaneGeneral, still: true, dark: dark, lang: locale, updates: true, finder: &app.FinderMenu{On: true}})
				p.shoot(t, "model-settings-"+tag)
				if err := p.world.Services().Models.Choose(models.Choice{Model: "deepseek-v4-pro", Effort: "max"}); err != nil {
					t.Fatal(err)
				}
				p.Advance(settle)
				p.fitted()
				p.shoot(t, "model-settings-pro-"+tag)
				p.SetSystemMenus(false)
				p.tap(t, locales.ModelTitle())
				p.shoot(t, "model-settings-menu-"+tag)

				d := open(t, setup{saved: app.Saved{Whale: fake.Accounts}, still: true, dark: dark, lang: locale})
				d.shoot(t, "model-whale-shut-"+tag)
				d.tap(t, locales.HandAdvanced())
				d.shoot(t, "model-whale-"+tag)
				d.drops(t, locales.ModelTitle(), pro)
				d.shoot(t, "model-whale-pro-"+tag)
				d.SetSystemMenus(false)
				d.tap(t, locales.EffortTitle())
				d.shoot(t, "model-whale-menu-"+tag)
				d.press(0, ui.KeyEscape)
				d.world.SetProblem(health.ModelGone)
				d.Advance(settle)
				d.shoot(t, "model-gone-"+tag)
				d.tap(t, locales.HealthChooseModel())
				d.shoot(t, "model-gone-menu-"+tag)
			})
		}
	}
}
