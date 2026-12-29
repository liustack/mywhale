package live

import (
	"cmp"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/task"
)

// 后台任务。

type board struct{ l *Live }

// works 是界面看过的后台任务。列过的那几头鲸鱼，它们的全在。别的只有单独问过的那几件。
type works struct {
	got map[int64]tasks.Task
	of  map[int64][]int64 // 一头鲸鱼的，新的在前
	// drafts 是在做的那些正写着的一次调用，照引擎的写法。
	drafts map[int64]string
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

func (b board) PutOff(id int64) (until time.Time, err error) {
	defer b.l.now(dirt{tasks: map[int64]bool{id: true}})
	return until, b.l.using(func() (err error) { until, err = b.l.eng.PutOffTask(b.l.ctx, id); return err })
}

func (b board) TakeUp(id int64) error {
	defer b.l.now(dirt{tasks: map[int64]bool{id: true}})
	return b.l.using(func() error { return b.l.eng.TakeUpTask(b.l.ctx, id) })
}

// 引擎不会停在等你验收：做完就是做完，核对过没有写在阶段上。
var errNoReview = &saying{locales.ErrorNoReview}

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
		return reading(locales.ReadTasks, err)
	}
	l.putTask(k)
	return nil
}

func (l *Live) readTasks(whaleID int64) error {
	all, err := l.eng.Tasks(l.ctx, whaleID)
	if err != nil {
		return reading(locales.ReadTasks, err)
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

// readWorks 把手上的后台任务全部重读一遍。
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
		errs = append(errs, l.rereadTask(id))
	}
	return errors.Join(errs...)
}

// rereadTask 重读一个后台任务，它里面那段对话的快慢跟着走。鲸鱼删了，它的后台任务也没了。
func (l *Live) rereadTask(id int64) error {
	err := l.readTask(id)
	if errors.Is(err, task.ErrNotFound) {
		l.mu.Lock()
		delete(l.works.got, id)
		delete(l.works.drafts, id)
		l.mu.Unlock()
		return nil
	}
	if t := l.insides[id]; err == nil && t != nil {
		t.change() // 还在做的那一步说得出在等谁用完电脑
		t.paced()
	}
	return err
}

// putTask 收下一个后台任务最新的样子。
func (l *Live) putTask(k engine.Task) {
	now := l.task(k)
	l.mu.Lock()
	was, had := l.works.got[k.ID]
	l.works.got[k.ID], l.works.drafts[k.ID] = now, k.Drafting
	ids, listed := l.works.of[k.WhaleID]
	if listed && !slices.Contains(ids, k.ID) {
		l.works.of[k.WhaleID] = append([]int64{k.ID}, ids...)
	}
	l.mu.Unlock()
	if !had || !reflect.DeepEqual(was, now) {
		l.boardW.tell()
	}
}

// halts 报告一条支线这会儿是不是在「需要你的」里，等你说接不接着做、要不要再停一次。
func (l *Live) halts(id int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.items, func(it pending.Item) bool { return it.Task != nil && it.Task.ID == id })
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
		Summary: k.Summary, Stopping: k.Stopping, Left: k.Left, Resumes: k.Resumes, Later: k.Later,
		Folder: k.Folder, Copy: k.Copy, Branch: k.Branch, Changed: k.Changed,
	}
	if k.Wait.For == engine.WaitFolder && k.Wait.Task != 0 {
		ahead, err := l.eng.Task(l.ctx, k.Wait.Task)
		l.check("task", err)
		out.Behind = ahead.Title
	}
	for _, r := range k.Rounds {
		out.Rounds = append(out.Rounds, round(r))
	}
	if out.Started.IsZero() {
		out.Started = k.CreatedAt
	}
	if !out.Phase.Over() {
		out.Doing = l.doing(k)
	}
	out.Evidence, out.From = l.proofs(k.Evidence, k.WorkDir), l.from(k.From)
	for _, s := range k.Trail {
		out.Trail = append(out.Trail, tasks.Step{Entry: s.MessageID, At: s.At, Text: s.Text})
	}
	if n := len(k.Quiet); n > 0 && out.Phase.Over() && !k.Quiet[n-1].At.Before(k.EndedAt) {
		out.Quiet = &tasks.Quiet{At: k.Quiet[n-1].At, Text: hushedFor(k.Quiet[n-1].Why), Said: k.Quiet[n-1].Said}
	}
	for _, a := range k.Asks {
		if a.Kind == approval.KindApproval {
			out.Requests = append(out.Requests, *l.request(a))
		} else {
			out.Questions = append(out.Questions, *question(a))
		}
	}
	if out.Phase.Over() && k.Why == nil {
		out.Summary = cmp.Or(out.Summary, locales.TaskNoResult())
	}
	if k.Why != nil {
		for _, d := range k.Why.Did {
			out.Did = append(out.Did, deed(d))
		}
		out.Stays = stays(k.Why.Apps)
		if out.Summary = sentence(*k.Why); k.Why.Kind == engine.NoticeStopped {
			out.Summary = locales.TaskYouStopped()
		}
	}
	return out
}

func (l *Live) doing(k engine.Task) string {
	switch {
	case len(k.Left) > 0:
		return locales.TaskWontStopWhich(kit.List(k.Left...))
	case k.Stopping:
		return locales.TaskStopping()
	}
	if k.Wait.For == engine.WaitFolder { // 排在谁后面写在它此刻怎么样了里
		return ""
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

// from 是一个任务的来处。鲸鱼后来改了名字的，写现在的。
func (l *Live) from(f engine.Source) tasks.From {
	return tasks.From{Kind: tasks.FromKind(f.Kind), Whale: f.WhaleID, Entry: f.MessageID, At: f.At, Text: f.Text, Files: kit.List(f.Files...),
		Name: cmp.Or(l.names()[f.Whale.ID], f.Whale.Name)}
}

// ranks 是证据在卡片上的次序：PR，交出来的东西，测试，提交。没写的都算交出来的东西。
var ranks = map[string]int{tasks.Pull: -1, tasks.Tests: 1, tasks.Commits: 2}

// proofs 是一个任务的全部证据，照卡片上的次序。
func (l *Live) proofs(es []engine.TaskEvidence, dir string) []tasks.Evidence {
	var out []tasks.Evidence
	for _, e := range es {
		out = append(out, l.proof(e, dir))
	}
	slices.SortStableFunc(out, func(a, b tasks.Evidence) int { return ranks[a.Kind] - ranks[b.Kind] })
	return out
}

// proof 是一条证据。文件的路径可能是从任务的文件夹 dir 算起的。
func (l *Live) proof(e engine.TaskEvidence, dir string) tasks.Evidence {
	out := tasks.Evidence{Kind: string(e.Kind), Verified: e.Verified}
	switch e.Kind {
	case task.EvidenceFile:
		out.Title = locales.TaskProofFile()
		if e.Path != "" {
			out.Title, out.Path = filepath.Base(e.Path), within(dir, e.Path)
		}
	case task.EvidenceCommand: // 第一行是命令，后面是输出
		out.Title, out.Detail, _ = strings.Cut(e.Excerpt, "\n")
		out.Detail = oneLine(out.Detail)
	case task.EvidenceLink:
		out.Title = e.URL
	case task.EvidenceTests:
		out.Title, _, _ = strings.Cut(e.Excerpt, "\n")
		out.Detail, out.State = tested(*e.Tests), locales.TaskTestsBad()
		if e.Verified {
			out.State = locales.TaskTestsGood()
		}
		return out
	case task.EvidenceCommits:
		subjects := make([]string, len(e.Commits))
		for i, c := range e.Commits {
			subjects[i] = c.Subject
		}
		out.Title, out.Detail, out.State = locales.TaskCommits(len(subjects)), kit.List(subjects...), short(e.Commits[0].Hash)
	case task.EvidencePull:
		out.Title, out.URL, out.State = locales.TaskPull(strconv.Itoa(e.Pull.Number)), e.URL, pullState(e.Pull.State)
		out.Detail = repository(e.URL)
	}
	if !e.Verified {
		out.Detail = say(unproven, e.Reason, locales.ProblemUnknown)
	}
	return out
}

// tested 说一次测试过了几项，没过的先说。
func tested(n task.Tests) string {
	good, bad := locales.TaskTestsPassed, locales.TaskTestsFailed
	if n.Packages {
		good, bad = locales.TaskTestsPackages, locales.TaskTestsPackagesFailed
	}
	var out []string
	for _, c := range []struct {
		n   int
		say func(count int) string
	}{{n.Failed, bad}, {n.Passed, good}, {n.Skipped, locales.TaskTestsSkipped}} {
		if c.n > 0 {
			out = append(out, c.say(c.n))
		}
	}
	if len(out) == 0 {
		out = []string{locales.TaskTestsBroke()}
	}
	if n.Stale {
		out = append(out, locales.TaskTestsStale())
	}
	return kit.Say(out...)
}

// short 是一个提交平常的短写法。
func short(hash string) string { return hash[:min(len(hash), 7)] }

// repository 是一个 PR 在哪个仓库，从它的地址里取。
func repository(pull string) string {
	u, err := url.Parse(pull)
	if err != nil {
		return ""
	}
	repo, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/pull/")
	return repo
}

// pullState 是支线最后一次看到的 PR 是什么样。应用自己不去问，所以写明是做完的时候。
func pullState(s task.PullState) string {
	return say(map[task.PullState]func() string{
		task.PullUnknown: locales.TaskPullMerging, task.PullOpen: locales.TaskPullOpen, task.PullDraft: locales.TaskPullDraft,
		task.PullMerged: locales.TaskPullMerged, task.PullClosed: locales.TaskPullClosed,
	}, s, locales.ProblemUnknown)
}

// outcome 是后台任务收尾的那一句。卡片在它开始的地方，可能早就滚过去了，所以这里说清是哪一件。
func outcome(e *chat.Entry, o engine.Outcome) {
	e.Kind, e.Task, e.Notice = chat.Notice, o.TaskID, chat.NoticeInfo
	first, rest, _ := strings.Cut(strings.TrimSpace(o.Summary), "\n")
	first = cmp.Or(first, locales.TaskNoResult())
	e.Detail = strings.TrimSpace(rest + "\n" + doubts(o))
	switch {
	case o.Phase == task.Stopped || o.Why != nil && o.Why.Kind == engine.NoticeStopped:
		e.Notice, e.Text, e.Detail = chat.NoticeStopped, locales.OutcomeStopped(o.Title), locales.NoticeStoppedNothing()
		if o.Why != nil && len(o.Why.Did) > 0 {
			e.Detail = deeds(o.Why.Did, locales.NoticeStoppedDid, locales.NoticeStoppedDidLast)
		}
		if o.Why != nil {
			e.Detail = lines(e.Detail, stays(o.Why.Apps))
		}
	case o.Why != nil:
		e.Notice, e.Text, e.Detail = chat.NoticeError, locales.OutcomeOther(o.Title, sentence(*o.Why)), ""
		e.Widen = o.Why.Kind == engine.NoticeOverLimit && o.Why.Over != nil && o.Why.Over.Limit == engine.LimitDay
		if len(o.Why.Did) > 0 {
			e.Detail = deeds(o.Why.Did, locales.NoticeBeforeThat, locales.NoticeBeforeThatLast)
		}
		e.Detail = lines(e.Detail, stays(o.Why.Apps))
	case o.Phase == task.Verified:
		e.Text = locales.OutcomeChecked(o.Title, first)
	case o.Phase == task.Claimed:
		e.Text = locales.OutcomeClaimed(o.Title, first)
	case o.Phase == task.Failed:
		e.Notice, e.Text = chat.NoticeError, locales.OutcomeFailed(o.Title, first)
	default:
		e.Notice, e.Text = chat.NoticeError, locales.OutcomeOther(o.Title, came(engine.Outcome{Phase: o.Phase, Summary: first}))
	}
}

// 后台任务里的对话。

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
	id := k.hear(fn)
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
	out := &chat.Handover{What: h.Text, Status: chat.HandoverStatus(h.Status), Back: h.IsAnswer, Forward: h.Forward, Opening: h.Opening}
	if h.Status == engine.HandoffFailed {
		out.Reason = whySilent(h)
	}
	if h.IsAnswer {
		from, to = to, from
		out.What = reply(h)
	}
	out.From, out.FromName, out.To, out.ToName = from.ID, from.Name, to.ID, to.Name
	return out
}

// replied 是一张回复卡上那头的回答，引擎现读的。
func replied(r engine.Reply) *chat.Reply {
	out := &chat.Reply{State: chat.ReplyState(r.State), Text: r.Text, At: r.At, Gone: r.Gone}
	if r.State == engine.ReplyNone {
		out.Why = whySilent(engine.Handoff{Reason: r.Reason, Problem: r.Problem})
	}
	return out
}

// retried 是 dsh 自己在重试时说的原因，比平常说毛病时短。
var retried = map[engine.Problem]func() string{engine.RateLimited: locales.RetryTooMany}

func retrying(r engine.Retry) string {
	if r.Problem == "" {
		return ""
	}
	return locales.Retrying(r.Attempt, r.Max, say(retried, r.Problem, func(string) string { return trouble(r.Problem) }))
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

// hushedFor 是鲸鱼看过一轮的结果、没出声的那一句，带着它给的理由。
func hushedFor(why engine.Quiet) string {
	switch why {
	case engine.QuietAlreadyTold:
		return locales.TaskQuietTold()
	case engine.QuietAskedTo:
		return locales.TaskQuietAsked()
	case engine.QuietHolding:
		return locales.TaskQuietHolding()
	case engine.QuietNothingToAdd:
		return locales.TaskQuietNothing()
	}
	return locales.NoticeUnknown(string(why))
}
