package engine_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// A whale in a new session is asked what it wants approved. It has to know what
// is on every card that waits, whoever of it put the card there.
func TestANewSessionKnowsWhatWaitsForTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		dir := real(t)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"name": "东京之行", "duty": "三月底去东京五天", "message": "排五天行程"})
			turn.Ours("folder_request", args{"path": dir, "reason": "发票在那里"})
		})
		w.Say(id, "三月底想去东京")
		var got []string
		w.StartTask(id, "记账", writes(&got))
		w.Must(w.ClearHead(ctx, id))
		w.Say(id, "你要我批的是什么")
		contains(t, "what it is told", lastTold(w, id),
			"waiting for the user's approval: whale_propose name: 东京之行, duty: 三月底去东京五天, message: 排五天行程\n",
			"waiting for the user's approval: folder_request "+dir+". 发票在那里\n",
			`waiting for the user's approval for your long task #1: mcp__ledger__write of "账本", amount: 5, to: 阿白`)
	})
}

func approvalOf(tool, args, why string) engine.Ask {
	return engine.Ask{Kind: approval.KindApproval, Tool: tool, Args: json.RawMessage(args), Unseen: args == "", Text: why}
}

func TestWhatIsSaidOfACardIsPinned(t *testing.T) {
	ledger := func(args string) engine.Ask {
		a := approvalOf("mcp__ledger__write", args, "")
		a.Connector = "账本"
		return a
	}
	long, err := json.Marshal(map[string]string{"content": strings.Repeat("很长的一段\n", 200), "file_path": "周报.md"})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, a := range []engine.Ask{
		approvalOf("bash", `{"command":"rm -r build","description":"x"}`, "清理"),
		approvalOf("write", string(long), "写周报"),
		approvalOf("edit", `{"file_path":"/a/b.go","old_string":"x","new_string":"y"}`, ""),
		approvalOf("apply_patch", `{"input":"*** Begin Patch\n*** Update File: a.go\n-x\n+*** Add File: no.go\n*** Delete File: b c.go\n*** End Patch\n"}`, "改两处"),
		approvalOf("bash", "", "清理"),
		approvalOf(engine.AskNewWhale, `{"name":"阿白","duty":"管账","message":"管账"}`, "管账"),
		approvalOf(engine.AskFolder, `{"path":"/a/发票"}`, "发票在那里"),
		approvalOf(engine.AskSkill, `{"draft_id":3,"improves":2,"title":"周报","name":"weekly-report","description":"写周报时用","body":"`+strings.Repeat("先列要点。", 60)+`","files":[{"path":"a","text":"b"}]}`, "写周报时用"),
		ledger(`{"to":"阿白","amount":5.50,"paid":true,"note":null,"lines":[{"a":1},{"b":2}],"more":{"x":1}}`),
		ledger(`{}`),
		ledger(`{"a":"1","b":"2","c":"3","d":"4","e":"5","f":"6","g":"7","h":"8","i":"9","j":"10","k":"11","l":"12"}`),
		{Kind: approval.KindApproval, Tool: engine.AskRoutine, Routine: &engine.StoppedRoutine{ID: 4, Title: "比价", Times: 3}},
		{Kind: approval.KindQuestion, Tool: "ask_user_question", Text: "支持到\n什么时候？"},
	} {
		b.WriteString(engine.AskText(a) + "\n")
	}
	pinned(t, "asks.txt", b.String())
}

// It must never happen that a key or a password gets into what a whale is told
// about a card.
func TestWhatIsSaidOfACardHoldsNoSecret(t *testing.T) {
	const hush = "hunter2-Xk93"
	for _, args := range []string{
		`{"password":"` + hush + `","user":"me"}`,
		`{"apiKey":"` + hush + `"}`,
		`{"x-api-key":"` + hush + `"}`,
		`{"clientSecret":"` + hush + `"}`,
		`{"headers":{"Authorization":"Bearer ` + hush + `"}}`,
		`{"fields":[{"name":"Password","value":"` + hush + `"}]}`,
		`{"element":"Password field","ref":"e5","text":"` + hush + `"}`,
		`{"element":"密码","text":"` + hush + `"}`,
		`{"url":"https://me:` + hush + `@example.com/a"}`,
		`{"url":"https://example.com/a?access_token=` + hush + `&b=1"}`,
		`{"note":"token: ` + hush + ` for the build"}`,
		`{"command":"curl -H 'Authorization: Bearer ` + hush + `' https://example.com"}`,
		`{"command":"curl -u me:` + hush + ` https://example.com"}`,
		`{"command":"mysql --password=` + hush + ` -e x"}`,
		`{"command":"mysql --password ` + hush + ` -e x"}`,
		`{"command":"DB_PASSWORD='` + hush + `' ./run"}`,
		`{"command":"export OPENAI_API_KEY=\"` + hush + `\""}`,
		`{"command":"login sk-` + hush + `aaaaaaaaaaaaaaaa"}`,
		`{"command":"login ghp_hunter2Xk93aaaaaaaaaaaaaaaaaaaa"}`,
	} {
		for _, tool := range []string{"bash", "mcp__x__y"} {
			got := engine.AskText(approvalOf(tool, args, "x password: "+hush))
			if strings.Contains(got, "hunter2") {
				t.Errorf("%s %s\nis told as %s", tool, args, got)
			}
		}
	}
	if got := engine.AskText(approvalOf("bash", `{"command":"grep -rn token src/ && make build"}`, "")); got != "bash grep -rn token src/ && make build" {
		t.Errorf("a plain command is told as %s", got)
	}
}

func TestWhatIsSaidOfCardsIsShort(t *testing.T) {
	args := map[string]string{}
	for _, k := range "abcdefghijklmnopqrstuvwxyz" {
		args[strings.Repeat(string(k), 90)] = strings.Repeat("长", 5000)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	text := engine.AskText(approvalOf("mcp__x__y", string(raw), strings.Repeat("因为", 5000)))
	if n := utf8.RuneCountInString(text); n > 1000 {
		t.Errorf("%d characters about one card: %s", n, text)
	}
	many := make([]engine.OpenItem, 50)
	for i := range many {
		many[i] = engine.OpenItem{Kind: "x", Text: strings.Repeat("长", 5000)}
	}
	note := engine.NoteText(engine.Note{Renewed: true, Open: many}, zone)
	if n := utf8.RuneCountInString(note); n > 21_000 || !strings.Contains(note, "- 30 more are left out") {
		t.Errorf("%d characters about 50 cards", n)
	}
}
