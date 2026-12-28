package fake

import (
	"slices"
	"time"

	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/tasks"
)

// prefs 是设置窗口里那几页要的、别处用不到的。
type prefs struct {
	quiet  bool // 系统不让弹通知
	old    bool // 系统太旧，操作不了电脑
	tidies map[int64][]memories.Tidy
}

// SilenceNotices 演示系统不让弹通知，AgeSystem 演示系统太旧。
func (w *World) SilenceNotices() { w.pref(func() { w.extras.prefs.quiet = true }) }
func (w *World) AgeSystem()      { w.pref(func() { w.extras.prefs.old = true }) }

// Bare 演示什么都还没有：没技能，没连接器，没交出文件夹，今天没花。
func (w *World) Bare() {
	w.pref(func() {
		w.extras.installed, w.extras.skills, w.extras.drafts, w.extras.foreign, w.folders, w.tasks = nil, nil, nil, nil, nil, nil
		w.extras.plugs = nil
	})
}

// Spend 演示今天又花了一笔，guessed 是其中估的。
func (w *World) Spend(whale int64, what string, spent, guessed int64) {
	w.pref(func() {
		w.tasks = append(w.tasks, tasks.Task{ID: w.id(), Whale: whale, Title: what, Phase: tasks.Failed, Spent: spent, Guessed: guessed, Started: w.now(), Ended: w.now()})
	})
}

func (w *World) pref(f func()) {
	w.mu.Lock()
	f()
	w.mu.Unlock()
	w.changed()
}

// OfferModels 换掉能选的模型，空的就是 DeepSeek Harness 还没起来过。
func (w *World) OfferModels(l models.List) { w.pref(func() { w.models = l }) }

type choice struct{ w *World }

func (c choice) List() models.List {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	return c.w.models
}

func (c choice) Choose(to models.Choice) error {
	c.w.pref(func() { c.w.models.Choice = to })
	return nil
}

func (c choice) Refresh() {}

func (c choice) Watch(fn func()) func() { return c.w.watch(fn) }

func (b bell) Blocked() bool {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return b.w.extras.prefs.quiet
}

func (b book) Tidies(whale int64) []memories.Tidy {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.extras.prefs.tidies[whale])
}

// UndoTidy 撤掉一次，它改的就都不在记录里了。
func (b book) UndoTidy(whale, id int64) error {
	b.w.mu.Lock()
	all := b.w.extras.prefs.tidies[whale]
	i := slices.IndexFunc(all, func(t memories.Tidy) bool { return t.ID == id })
	if i < 0 {
		b.w.mu.Unlock()
		return errNotFound
	}
	all = slices.Clone(all)
	all[i].Changes = nil
	b.w.extras.prefs.tidies[whale] = all
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}

func (w *World) seedPrefs(ago func(time.Duration) time.Time) {
	hour, day := time.Hour, 24*time.Hour
	levels := []models.Effort{{ID: "off", Name: "Off"}, {ID: "low", Name: "Low"}, {ID: "high", Name: "High"}, {ID: "max", Name: "Max"}}
	w.models = models.List{Default: "deepseek-flash", Models: []models.Model{
		{ID: "deepseek-flash", Name: "DeepSeek-V4.1-Flash", Efforts: levels, Effort: "high"},
		{ID: "deepseek-v4-pro", Name: "DeepSeek-V4-Pro", Efforts: levels, Effort: "high"},
	}}
	w.folders = []folders.Folder{
		{Path: "/Users/you/项目/航海图", Whales: []int64{Main, Release, Builds}},
		{Path: "/Users/you/文稿/对账/2026 年第四季度 流水与发票 Q4 statements", Whales: []int64{Accounts}},
		{Path: "/Volumes/Archive/笔记", Whales: []int64{Tokyo, Practice}},
	}
	w.extras.prefs.tidies = map[int64][]memories.Tidy{Main: {
		{ID: 1201, At: ago(3 * hour), Done: true, Note: "英文版 README 还差两张图。旧版本的支持截止日还没定，等回答。", Changes: []memories.Change{
			{Text: "README 里的数字必须来自测试报告，不写估计的", Was: "README 里的数字要准"},
			{Text: "文档站默认是英文"},
			{Text: "文档站默认是中文", Gone: true},
		}},
		{ID: 1202, At: ago(20 * hour), Note: ""},
		{ID: 1203, At: ago(3 * day), Done: true, Note: "周报已经发了，下周一要回头看限流的实测。"},
	}}
}
