package fake

import (
	"slices"

	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
)

// 把后台任务改过的文件放回原样。单子是摆好的，放回和撤销只在这个世界里算数，盘上什么都不动。

// Edited 说一个后台任务改过哪些文件，卡片上的数跟着它走。
func (w *World) Edited(id int64, r tasks.Round, changes ...tasks.Change) {
	r.Files, r.Back = 0, 0
	for _, c := range changes {
		r.Files += c.Files
	}
	w.mu.Lock()
	w.plans[id], w.put[id] = changes, nil
	w.mu.Unlock()
	w.Work(id, func(t *tasks.Task) { t.Changed, t.Rounds = r.Files, []tasks.Round{r} })
}

func (b board) PutBackPlan(id int64, _ int) ([]tasks.Change, error) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.plans[id]), nil
}

func (b board) PutBack(id int64, _ int, paths, over []string) (done tasks.PutBackDone, err error) {
	b.w.mu.Lock()
	var stay []tasks.Change
	for _, c := range b.w.plans[id] {
		switch {
		case !slices.Contains(paths, c.Path):
			stay = append(stay, c)
		case c.Unkept != "":
			done.Left, stay = append(done.Left, tasks.Left{Path: c.Path, Why: c.Unkept}), append(stay, c)
		case c.Since && !slices.Contains(over, c.Path):
			done.Left, stay = append(done.Left, tasks.Left{Path: c.Path, Why: locales.PutBackWhySince()}), append(stay, c)
		default:
			done.Files += c.Files
			b.w.put[id] = append(b.w.put[id], c)
		}
	}
	b.w.plans[id] = stay
	b.w.mu.Unlock()
	return done, b.move(id, func(t *tasks.Task) { t.Rounds = back(t.Rounds, done.Files) })
}

func (b board) UndoPutBack(id int64, _ int) (done tasks.PutBackDone, err error) {
	b.w.mu.Lock()
	for _, c := range b.w.put[id] {
		done.Files += c.Files
	}
	b.w.plans[id], b.w.put[id] = append(b.w.put[id], b.w.plans[id]...), nil
	b.w.mu.Unlock()
	return done, b.move(id, func(t *tasks.Task) { t.Rounds = back(t.Rounds, -done.Files) })
}

// back 是最近那一轮又放回了 n 个的样子。
func back(all []tasks.Round, n int) []tasks.Round {
	all = slices.Clone(all)
	all[0].Back += n
	return all
}
