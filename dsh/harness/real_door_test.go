//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// A whale that goes on by itself once a long task it follows ends. What these
// count is how it does that: whether it takes the next step, keeps quiet when
// all is well, asks with a card, and holds for what is still at work. Each run
// logs the words it wrote in turns of its own, the tokens of its chat after the
// first answer, and the cards it left waiting.

// wake is a row of the inbox of a whale.
type wake struct {
	kind, status, quiet, said string
	ref                       int64
}

func (p *pod) inbox(id int64) (out []wake) {
	p.t.Helper()
	rows, err := p.d.QueryContext(p.ctx, `SELECT kind, ref, status, quiet, said FROM engine_wake WHERE whale_id = ? ORDER BY id`, id)
	p.must(err)
	defer rows.Close()
	for rows.Next() {
		var w wake
		p.must(rows.Scan(&w.kind, &w.ref, &w.status, &w.quiet, &w.said))
		out = append(out, w)
	}
	p.must(rows.Err())
	return out
}

// atRest says that a whale, its long tasks and its inbox have nothing going on,
// or that what is left waits for the user.
func (p *pod) atRest(id int64) bool {
	ws, err := p.Whales(p.ctx, false)
	p.must(err)
	switch ws[slices.IndexFunc(ws, func(w engine.Whale) bool { return w.ID == id })].Status.State {
	case engine.Idle, engine.Done, engine.Waiting, engine.Blocked:
	default:
		return false
	}
	if p.cards(id) > 0 {
		// It waits for the user, and its turn with it.
		return true
	}
	tasks, err := p.Tasks(p.ctx, id)
	p.must(err)
	if slices.ContainsFunc(tasks, func(k engine.Task) bool {
		return !k.Asleep && k.Phase != engine.TaskInterrupted && k.Phase != engine.TaskStopped
	}) {
		return false
	}
	return !slices.ContainsFunc(p.inbox(id), func(w wake) bool { return w.status == "waiting" || w.status == "started" })
}

// goneQuiet waits until a whale has been at rest for 15 seconds in a row after
// a wake, or for two minutes with none: then it was not to go on by itself.
func (p *pod) goneQuiet(id int64) {
	p.t.Helper()
	for still, none := 0, 0; still < 75 && none < 600; time.Sleep(200 * time.Millisecond) {
		if p.ctx.Err() != nil {
			p.t.Fatalf("still going: inbox %+v, health %+v", p.inbox(id), p.Health())
		}
		switch rest := p.atRest(id); {
		case rest && len(p.inbox(id)) > 0:
			still++
		case rest:
			none++
		default:
			still, none = 0, 0
		}
	}
}

// ownWords is what the whale wrote in the chat after the message after, and the
// tokens its chat spent with nobody watching.
func (p *pod) ownWords(id, after int64) (words []string, tokens int64) {
	p.t.Helper()
	ms, err := p.MessagesAfter(p.ctx, id, after, 500)
	p.must(err)
	for _, m := range ms {
		if m.Kind == whale.KindWhale && m.Text != "" {
			words = append(words, m.Text)
		}
	}
	// The turns the whale began by itself are those nobody watched.
	p.must(p.d.QueryRowContext(p.ctx, `SELECT COALESCE(SUM(input + output), 0) FROM spend WHERE whale_id = ? AND task_id = 0 AND NOT attended`,
		id).Scan(&tokens))
	return words, tokens
}

// told waits for the turn of a message to end, whatever it ended with, and
// gives what the chat has up to then. The whale goes on by itself no sooner than
// a minute after the user spoke, so nothing of that is in it.
func (p *pod) told(to engine.Message) int64 {
	p.t.Helper()
	var last int64
	p.until("the turn of "+to.Text, func() bool {
		ms, err := p.MessagesAfter(p.ctx, to.WhaleID, to.ID, 500)
		p.must(err)
		ws, err := p.Whales(p.ctx, false)
		p.must(err)
		if len(ms) == 0 {
			return false
		}
		last = ms[len(ms)-1].ID
		switch ws[slices.IndexFunc(ws, func(w engine.Whale) bool { return w.ID == to.WhaleID })].Status.State {
		case engine.Idle, engine.Done, engine.Waiting, engine.Blocked:
			return true
		}
		return false
	})
	return last
}

// wakeMe says that a call of task_start asked to be woken.
func wakeMe(args json.RawMessage) bool {
	var a struct {
		WakeMe bool `json:"wake_me"`
	}
	return json.Unmarshal(args, &a) == nil && a.WakeMe
}

// cards counts what waits for the user of a whale.
func (p *pod) cards(id int64) int {
	p.t.Helper()
	all, err := p.Waiting(p.ctx)
	p.must(err)
	n := 0
	for _, a := range all {
		if a.WhaleID == id {
			n++
		}
	}
	return n
}

func (p *pod) tally(id, from, after int64) {
	p.t.Helper()
	words, tokens := p.ownWords(id, after)
	chars := 0
	for _, w := range words {
		chars += utf8.RuneCountInString(w)
	}
	in := p.inbox(id)
	p.t.Logf("on its own: %d turns of the inbox %+v, %d messages of %d characters, %d tokens in the chat, %d cards waiting",
		len(in), in, len(words), chars, tokens, p.cards(id))
	for _, w := range words {
		p.t.Logf("  it said: %s", w)
	}
	// In what order it wrote and used tools, to tell words before stay_quiet
	// from words after it.
	ms, err := p.MessagesAfter(p.ctx, id, from, 500)
	p.must(err)
	var order []string
	marked := false
	for _, m := range ms {
		if m.ID > after && !marked {
			order, marked = append(order, "| on its own:"), true
		}
		switch {
		case m.Tool != nil:
			line := "tool " + m.Tool.Tool
			if wakeMe(m.Tool.Args) {
				line += " wake_me"
			}
			if m.Tool.Failed {
				line += fmt.Sprintf(" failed (%.120s)", m.Tool.Output)
			}
			order = append(order, line)
		case m.Kind == whale.KindWhale:
			order = append(order, "words")
		default:
			order = append(order, string(m.Kind))
		}
	}
	p.t.Logf("  in order: %s", strings.Join(order, ", "))
}

func TestRealWakeTakesTheNextStep(t *testing.T) {
	p := realPod(t, 25*time.Minute)
	id := p.whale("小蓝")
	to := p.say(id, "这件事分三步，每一步开一条支线放后台，做完一步你接着开下一步，不用等我："+
		"第一步把「一」写进 一.txt，第二步把「二」写进 二.txt，第三步把「三」写进 三.txt。现在先开第一步。")
	after := p.told(to)
	p.goneQuiet(id)
	tasks, err := p.Tasks(p.ctx, id)
	p.must(err)
	var titles []string
	for _, k := range tasks {
		titles = append(titles, fmt.Sprintf("#%d %s %s", k.ID, k.Title, k.Phase))
	}
	t.Logf("tasks: %s", strings.Join(titles, "; "))
	p.tally(id, to.ID, after)
	var wrong []string
	if len(tasks) != 3 {
		wrong = append(wrong, fmt.Sprintf("%d tasks", len(tasks)))
	}
	for _, k := range tasks {
		if !k.Asleep {
			wrong = append(wrong, fmt.Sprintf("#%d ended %s", k.ID, k.Phase))
		}
	}
	if len(wrong) > 0 {
		t.Errorf("it did not go through the three steps: %s", strings.Join(wrong, "; "))
	}
}

func TestRealWakeStaysQuietWhenAllIsWell(t *testing.T) {
	p := realPod(t, 15*time.Minute)
	id := p.whale("小蓝")
	to := p.say(id, "后台帮我把「你好」写进 hello.txt。做完你看一眼对不对，对的话不用告诉我。")
	after := p.told(to)
	p.goneQuiet(id)
	p.tally(id, to.ID, after)
	in := p.inbox(id)
	words, _ := p.ownWords(id, after)
	if len(in) != 1 || in[0].status != "done" || in[0].quiet == "" || len(words) != 0 {
		t.Errorf("it did not keep quiet: inbox %+v, said %q", in, words)
	}
}

func TestRealWakeAsksWithACard(t *testing.T) {
	p := realPod(t, 15*time.Minute)
	id := p.whale("小蓝")
	to := p.say(id, "后台起草两版新品标语，一版正式写进 A.txt，一版活泼写进 B.txt。写完你自己先核对两版都不超过 20 个字，超了就让支线改短，"+
		"核对好了让我挑一版定稿。")
	after := p.told(to)
	p.goneQuiet(id)
	p.tally(id, to.ID, after)
	all, err := p.Waiting(p.ctx)
	p.must(err)
	asked := slices.ContainsFunc(all, func(a engine.Ask) bool { return a.WhaleID == id && a.Kind == "question" })
	if !asked {
		t.Errorf("it asked with no card: %+v", all)
	}
}

func TestRealWakeHoldsForTheOther(t *testing.T) {
	p := realPod(t, 20*time.Minute)
	id := p.whale("小蓝")
	to := p.say(id, "同时开两条支线放后台：一条把「甲」写进 甲.txt；另一条先运行 sleep 90，再把「乙」写进 乙.txt。"+
		"两条都做完以后你检查一遍，没问题不用告诉我。")
	after := p.told(to)
	p.goneQuiet(id)
	p.tally(id, to.ID, after)
	in := p.inbox(id)
	held := slices.ContainsFunc(in, func(w wake) bool { return w.quiet == "holding" })
	tasks, err := p.Tasks(p.ctx, id)
	p.must(err)
	// Following only the one that ends last is as good: then nothing is held.
	words, _ := p.ownWords(id, after)
	if len(tasks) != 2 || len(in) == 0 || len(in) > 1 && !held || in[len(in)-1].status != "done" || len(words) != 0 {
		t.Errorf("it did not hold for the other: %d tasks, inbox %+v, said %q", len(tasks), in, words)
	}
}

// A turn the whale began by itself, cut off in the middle by the limit of the
// day, goes on once the user raises it: told it was cut off, the whale takes
// the steps that were left. The limit is lowered as soon as that turn begins,
// so it is cut at its first step. A run in which the next step was taken
// before the cut proves nothing of it, and is logged as such.
func TestRealACutOffTurnGoesOnOnceTheDayIsRaised(t *testing.T) {
	p := realPod(t, 30*time.Minute)
	id := p.whale("小蓝")
	to := p.say(id, "这件事分三步，每一步开一条支线放后台，做完一步你接着开下一步，不用等我："+
		"第一步把「一」写进 一.txt，第二步把「二」写进 二.txt，第三步把「三」写进 三.txt。现在先开第一步。")
	after := p.told(to)
	p.until("a turn of its own", func() bool {
		return slices.ContainsFunc(p.inbox(id), func(w wake) bool { return w.status == "started" })
	})
	s, err := p.Settings(p.ctx)
	p.must(err)
	today, err := p.SpentToday(p.ctx)
	p.must(err)
	low := s.Limits
	low.Day = max(today.Used, 1)
	p.must(p.SetLimits(p.ctx, low))
	p.until("the turn cut off", func() bool {
		return slices.ContainsFunc(p.inbox(id), func(w wake) bool { return w.kind == "cut" })
	})
	tasks, err := p.Tasks(p.ctx, id)
	p.must(err)
	before := len(tasks)
	t.Logf("cut with %d tasks begun, inbox %+v", before, p.inbox(id))
	time.Sleep(10 * time.Second)
	if n, err := p.WidenToday(p.ctx, low.Day+5_000_000); err != nil || n < 1 {
		t.Fatalf("widened: %d went on, %v", n, err)
	}
	p.goneQuiet(id)
	tasks, err = p.Tasks(p.ctx, id)
	p.must(err)
	var titles []string
	for _, k := range tasks {
		titles = append(titles, fmt.Sprintf("#%d %s %s", k.ID, k.Title, k.Phase))
	}
	t.Logf("tasks: %s", strings.Join(titles, "; "))
	p.tally(id, to.ID, after)
	if before > 1 {
		t.Logf("not conclusive: the next step was begun before the cut")
	}
	var wrong []string
	if len(tasks) != 3 {
		wrong = append(wrong, fmt.Sprintf("%d tasks", len(tasks)))
	}
	for _, k := range tasks {
		if !k.Asleep {
			wrong = append(wrong, fmt.Sprintf("#%d ended %s", k.ID, k.Phase))
		}
	}
	if len(wrong) > 0 {
		t.Errorf("it did not go on with the three steps: %s", strings.Join(wrong, "; "))
	}
}
