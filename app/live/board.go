package live

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/task"
)

// 长活。

type board struct{ l *Live }

// works 是界面看过的长活。列过的那几头鲸鱼，它们的全在。别的只有单独问过的那几件。
type works struct {
	got map[int64]tasks.Task
	of  map[int64][]int64 // 一头鲸鱼的，新的在前
}

func (b board) Tasks(whaleID int64) []tasks.Task {
	l := b.l
	if out, ok := l.listed(whaleID); ok {
		return out
	}
	l.turn.Lock()
	defer l.turn.Unlock()
	l.check("tasks", l.readTasks(whaleID))
	out, _ := l.listed(whaleID)
	return out
}

func (l *Live) listed(whaleID int64) ([]tasks.Task, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ids, ok := l.works.of[whaleID]
	out := make([]tasks.Task, len(ids))
	for i, id := range ids {
		out[i] = l.works.got[id]
	}
	return out, ok
}

func (b board) Task(id int64) (tasks.Task, bool) {
	l := b.l
	l.mu.Lock()
	k, ok := l.works.got[id]
	l.mu.Unlock()
	if ok || id == 0 {
		return k, ok
	}
	l.turn.Lock()
	defer l.turn.Unlock()
	k, err := l.taskNow(id)
	if !errors.Is(err, task.ErrNotFound) {
		l.check("task", err)
	}
	return k, err == nil
}

func (b board) Watch(fn func()) (stop func()) { return b.l.boardW.watch(fn) }

func (b board) Stop(id int64) error {
	defer b.l.now(dirt{tasks: map[int64]bool{id: true}})
	return b.l.using(func() error { return b.l.eng.StopTask(b.l.ctx, id) })
}

func (b board) Continue(id, limit int64) error {
	done, err := b.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	defer b.l.now(dirt{tasks: map[int64]bool{id: true}})
	return plain(b.l.eng.ContinueTask(b.l.ctx, id, limit))
}

// 引擎不会停在等你验收：做完就是做完，核对过没有写在阶段上。
var errNoReview = errors.New("它没在等你验收")

func (b board) Accept(int64) error { return errNoReview }
func (b board) Return(int64) error { return errNoReview }

// 下面几个都拿着 turn 叫。

// taskNow 给手上的那件，没有就读一次留着。
func (l *Live) taskNow(id int64) (tasks.Task, error) {
	l.mu.Lock()
	k, ok := l.works.got[id]
	l.mu.Unlock()
	if ok {
		return k, nil
	}
	err := l.readTask(id)
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.works.got[id], err
}

func (l *Live) readTask(id int64) error {
	k, err := l.eng.Task(l.ctx, id)
	if err != nil {
		return reading("长活", err)
	}
	l.putTask(k)
	return nil
}

func (l *Live) readTasks(whaleID int64) error {
	all, err := l.eng.Tasks(l.ctx, whaleID)
	if err != nil {
		return reading("长活", err)
	}
	ids := make([]int64, len(all))
	for i, k := range all {
		ids[i] = k.ID
		l.putTask(k)
	}
	l.mu.Lock()
	l.works.of[whaleID] = ids
	l.mu.Unlock()
	return nil
}

// readWorks 把手上的长活全部重读一遍。
func (l *Live) readWorks() error {
	l.mu.Lock()
	var ids, owners []int64
	for id := range l.works.got {
		ids = append(ids, id)
	}
	for id := range l.works.of {
		owners = append(owners, id)
	}
	l.mu.Unlock()
	var errs []error
	for _, id := range owners {
		errs = append(errs, l.readTasks(id))
	}
	for _, id := range ids {
		err := l.readTask(id)
		if errors.Is(err, task.ErrNotFound) { // 鲸鱼删了，它的长活也没了
			l.mu.Lock()
			delete(l.works.got, id)
			l.mu.Unlock()
			continue
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// putTask 收下一件长活最新的样子。
func (l *Live) putTask(k engine.Task) {
	now := l.task(k)
	l.mu.Lock()
	was, had := l.works.got[k.ID]
	l.works.got[k.ID] = now
	ids, listed := l.works.of[k.WhaleID]
	if listed && !slices.Contains(ids, k.ID) {
		l.works.of[k.WhaleID] = append([]int64{k.ID}, ids...)
	}
	l.mu.Unlock()
	if !had || !reflect.DeepEqual(was, now) {
		l.boardW.tell()
	}
}

func (l *Live) cardOf(id int64) (int64, error) {
	if card := l.cards[id]; card != 0 {
		return card, nil
	}
	k, err := l.eng.Task(l.ctx, id)
	if err == nil && k.CardID != 0 {
		l.cards[id] = k.CardID
	}
	return k.CardID, err
}

func (l *Live) task(k engine.Task) tasks.Task {
	out := tasks.Task{
		ID: k.ID, Whale: k.WhaleID, Card: k.CardID, Title: k.Title, Brief: k.Brief, Phase: tasks.Phase(k.Phase),
		Origin:   tasks.Origin{Entry: k.Origin.MessageID, Routine: k.Origin.RoutineID, Handover: k.Origin.HandoffID},
		Progress: -1, // 引擎说不准做到几成，也不分步
		Spent:    k.Tokens, Guessed: k.Guessed, Limit: k.TokenLimit, Started: k.StartedAt, Ended: k.EndedAt,
		Summary: k.Summary, Stopping: k.Stopping, Left: k.Left, Resumes: k.Resumes,
	}
	if out.Started.IsZero() {
		out.Started = k.CreatedAt
	}
	if !out.Phase.Over() {
		out.Doing = l.doing(k)
	}
	for _, e := range k.Evidence {
		out.Evidence = append(out.Evidence, l.proof(e))
	}
	for _, a := range k.Asks {
		if a.Kind == approval.KindApproval {
			out.Requests = append(out.Requests, *l.request(a))
		} else {
			out.Questions = append(out.Questions, *question(a))
		}
	}
	if k.Why != nil {
		for _, d := range k.Why.Did {
			out.Did = append(out.Did, deed(d))
		}
		if out.Summary = k.Why.Sentence(); k.Why.Kind == engine.NoticeStopped {
			out.Summary = "你让它停了"
		}
	}
	return out
}

func (l *Live) doing(k engine.Task) string {
	switch {
	case len(k.Left) > 0:
		return "停不掉，还在跑：" + strings.Join(k.Left, "、")
	case k.Stopping:
		return "正在停"
	}
	if s := waiting(k.WhaleID, k.Wait, l.names()); s != "" {
		return s
	}
	if s := retrying(k.Retry); s != "" {
		return s
	}
	return k.Note
}

func (l *Live) names() map[int64]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	names := make(map[int64]string, len(l.all))
	for _, w := range l.all {
		names[w.ID] = w.Name
	}
	return names
}

// unproven 是一条证据为什么没核对上。
var unproven = map[task.Reason]string{
	task.ReasonNoPath: "没说是哪个文件", task.ReasonRelative: "没说文件在哪", task.ReasonMissing: "没找到这个文件",
	task.ReasonUnreadable: "文件读不了", task.ReasonNotFile: "不是文件", task.ReasonOld: "开工前就有了，没改过",
	task.ReasonNoResult: "记录里没有这条命令，或者输出不一样", task.ReasonLink: "链接没去核对",
}

func (l *Live) proof(e engine.TaskEvidence) tasks.Evidence {
	out := tasks.Evidence{Kind: string(e.Kind), Verified: e.Verified}
	switch e.Kind {
	case task.EvidenceFile:
		out.Title, out.Detail = "文件", l.short(e.Path)
		if e.Path != "" {
			out.Title = filepath.Base(e.Path)
		}
	case task.EvidenceCommand: // 第一行是命令，后面是输出
		out.Title, out.Detail, _ = strings.Cut(e.Excerpt, "\n")
		out.Detail = oneLine(out.Detail)
	case task.EvidenceLink:
		out.Title = e.URL
	}
	if !e.Verified {
		out.Detail = cmp.Or(unproven[e.Reason], string(e.Reason))
	}
	return out
}

// outcome 是长活收尾的那一句。卡片在它开始的地方，可能早就滚过去了，所以这里说清是哪一件。
func outcome(e *chat.Entry, m engine.Message) {
	e.Kind, e.Task, e.Notice = chat.Notice, m.Task.ID, chat.NoticeInfo
	text, rest, _ := strings.Cut(m.Text, "\n")
	e.Text, e.Detail = "「"+m.Task.Title+"」"+text, rest
	if n := m.Notice; n != nil {
		e.Notice = chat.NoticeError
		if len(n.Did) > 0 {
			e.Detail = "已经做了：" + deeds(n.Did)
		}
		if n.Kind == engine.NoticeStopped {
			e.Notice, e.Text, e.Detail = chat.NoticeStopped, "「"+m.Task.Title+"」已停", "停之前还没动手"
			if len(n.Did) > 0 {
				e.Detail = "停之前：" + deeds(n.Did)
			}
		}
	} else if strings.HasPrefix(text, "没做成") {
		e.Notice = chat.NoticeError
	}
}

// 长活里的对话。

func (t talks) Inside(taskID int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	l := t.l
	l.turn.Lock()
	defer l.turn.Unlock()
	k := l.insides[taskID]
	if k == nil {
		of, err := l.taskNow(taskID)
		if err != nil {
			l.check("inside", err)
			return nil, chat.Resting, func() {}
		}
		k = l.newInside(of)
	}
	now, err := k.page(0, n)
	l.check("inside", err)
	l.insides[taskID] = k
	k.next++
	id := k.next
	k.fns[id] = fn
	return now, k.pace, func() {
		l.turn.Lock()
		defer l.turn.Unlock()
		delete(k.fns, id)
		if len(k.fns) == 0 && l.insides[taskID] == k {
			delete(l.insides, taskID)
		}
	}
}

func (t talks) InsideEntries(taskID, before int64, n int) []chat.Entry {
	l := t.l
	l.turn.Lock()
	defer l.turn.Unlock()
	k := l.insides[taskID]
	if k == nil {
		of, err := l.taskNow(taskID)
		if err != nil {
			l.check("inside", err)
			return nil
		}
		k = l.newInside(of) // 没人在看，读完就扔
	}
	page, err := k.page(before, n)
	l.check("inside", err)
	return page
}

// 鲸鱼之间的交接。

func handover(h engine.Handoff) *chat.Handover {
	from, to := h.From, h.To
	out := &chat.Handover{What: h.Text, Status: chat.HandoverStatus(h.Status), Reason: h.Reason, Back: h.IsAnswer}
	if h.IsAnswer {
		from, to = to, from
		out.What = h.Answer
	}
	out.From, out.FromName, out.To, out.ToName = from.ID, from.Name, to.ID, to.Name
	return out
}

func retrying(r engine.Retry) string {
	if r.Problem == "" {
		return ""
	}
	return fmt.Sprintf("%s，在重试（%d/%d）", cmp.Or(retried[r.Problem], "模型出错了"), r.Attempt, r.Max)
}

// daily 在换了一天以后把产物重读一遍，今天的变成了这周的。电脑会睡，计时器不准，所以隔一小时看一眼。
func (l *Live) daily() {
	day := l.Now().YearDay()
	for {
		now := l.Now()
		y, m, d := now.Date()
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(min(time.Hour, time.Date(y, m, d+1, 0, 0, 1, 0, now.Location()).Sub(now))):
		}
		if today := l.Now().YearDay(); today != day {
			day = today
			l.turn.Lock()
			l.check("artifacts", l.files.refresh(func(int64) bool { return true }))
			l.turn.Unlock()
		}
	}
}
