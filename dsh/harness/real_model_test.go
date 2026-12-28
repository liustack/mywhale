//go:build dsh

package harness_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
)

// The user chooses another model in the middle of a chat. The same session goes
// on with it, it thinks as much as it was told to, and the books name it.
func TestRealModelIsTheOneChosen(t *testing.T) {
	cfg, root := login(t)
	p := newPod(t, 5*time.Minute, harness.New(cfg), root)
	id := p.whale("小蓝")

	m := p.say(id, "记住数字 7421，先只回一个字：好")
	p.answer(m)
	var list engine.Models
	p.until("the models are known", func() bool {
		var err error
		list, err = p.Models(p.ctx)
		p.must(err)
		return len(list.Models) > 0
	})
	t.Logf("models: %+v", list.Models)
	other := slices.IndexFunc(list.Models, func(m engine.Model) bool { return m.ID != list.Default })
	if other < 0 {
		t.Skip("the account has only one model")
	}
	pick := engine.ModelChoice{ID: list.Models[other].ID, Effort: "off"}
	p.must(p.SetModel(p.ctx, pick))

	events := p.Subscribe()
	defer events.Close()
	m = p.say(id, "不用工具，只回我刚才说的数字。")
	if _, text := p.answer(m); !strings.Contains(text, "7421") {
		t.Errorf("%s said %q", pick.ID, text)
	}
	events.Close()
	for {
		e, ok := events.Next(p.ctx)
		if !ok {
			break
		}
		if e.Kind == engine.ThoughtGrew {
			t.Fatalf("%s thought, though it was told not to: %q", pick.ID, e.Text)
		}
	}

	rows, err := p.d.Query(`SELECT model, count(*), sum(input), sum(cached), sum(output) FROM spend GROUP BY model ORDER BY min(id)`)
	p.must(err)
	defer rows.Close()
	var models []string
	for rows.Next() {
		var model string
		var steps, in, cached, out int64
		p.must(rows.Scan(&model, &steps, &in, &cached, &out))
		t.Logf("%s: %d steps, %d in, %d of it cached, %d out", model, steps, in, cached, out)
		models = append(models, model)
	}
	if want := []string{list.Default, pick.ID}; !slices.Equal(models, want) {
		t.Errorf("the books name %q, want %q", models, want)
	}
	var sessions int
	p.must(p.d.QueryRow(`SELECT count(*) FROM segments`).Scan(&sessions))
	if sessions != 1 {
		t.Errorf("it took %d sessions, want one", sessions)
	}
}
