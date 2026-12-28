package engine_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/browsertest"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
)

const shop = "https://shop.test/account"

// surfer is a whale with the browser.
func surfer(w *enginetest.World) int64 {
	w.T.Helper()
	w.Browser.Put(shop, browsertest.Site{Title: "Shop", Controls: []browsertest.Control{
		{Ref: "e3", Is: "textbox", Tag: "input", Attrs: map[string]string{"name": "q"}, Words: "Search"},
		{Ref: "e4", Is: "textbox", Tag: "input", Attrs: map[string]string{"type": "password"}, Words: "Password"},
		{Ref: "e7", Is: "button", Tag: "button", Words: "Order now"},
	}})
	id := w.NewWhale("小蓝", "")
	_, err := w.SetBrowser(ctx, true)
	w.Must(err)
	w.Sleep(3 * time.Second)
	return id
}

// surfs plays a whale that uses the browser: pairs of a tool and its arguments.
func surfs(answers *[]string, calls ...string) enginetest.Scene {
	return func(t *enginetest.Turn) {
		for i := 0; i < len(calls); i += 2 {
			answer, _ := t.Theirs("browser", calls[i], calls[i+1])
			*answers = append(*answers, answer)
		}
	}
}

// browsed fails the test when anything else got to the browser since the last time.
func browsed(t *testing.T, w *enginetest.World, what string, want ...string) {
	t.Helper()
	w.Settle()
	got := w.Browser.Calls()
	for i, c := range got {
		_, got[i], _ = strings.Cut(c, " ") // whose it is
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: the browser got %q, want %q", what, got, want)
	}
}

const toShop = `{"url":"` + shop + `"}`

// It stops at a page to sign in to, the user does it and says so, and it goes on
// from the page as it is then.
func TestTheUserSignsIn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		c, err := w.Connectors(ctx)
		w.Must(err)
		w.Must(w.SetConnectorTools(ctx, c[0].ID, false, engine.ToolDirect))
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_type", `{"target":"e4","text":"hunter2"}`))
		w.Say(id, "看看我的订单")
		w.Sleep(72 * time.Hour)
		a := w.Waits()
		if a.Browser == nil || *a.Browser != (engine.BrowserAsk{Site: "shop.test", Step: engine.StepSignIn}) || a.Unseen || a.MessageID == 0 {
			t.Fatalf("the card shows %+v", a)
		}
		if strings.Contains(string(a.Args), "hunter2") {
			t.Errorf("the card keeps what was to be typed: %s", a.Args)
		}
		if b := w.Engine.Browser(id); !b.Held || b.Site != "shop.test" {
			t.Errorf("the browser is %+v", b)
		}
		browsed(t, w, "before the user has done it", "browser_navigate "+toShop)

		w.Must(w.TakeBrowser(ctx, id))
		if got := w.Browser.Shown(); !slices.Equal(got, []int64{id}) {
			t.Errorf("shown %v", got)
		}
		w.Browser.Put("https://shop.test/orders", browsertest.Site{Title: "Your orders"})
		w.Browser.Go(id, "https://shop.test/orders")
		w.Must(w.Approve(ctx, a.ID))
		browsed(t, w, "once it is done", "browser_snapshot {}")
		if len(got) != 2 || !strings.Contains(got[1], "Your orders") || !strings.Contains(got[1], "was not done") {
			t.Errorf("the whale reads %q", got)
		}
		if b := w.Engine.Browser(id); b.Held {
			t.Errorf("still with the user: %+v", b)
		}
		var kept int
		w.Must(w.DB.QueryRow(`SELECT count(*) FROM approval WHERE detail LIKE '%hunter2%' OR summary LIKE '%hunter2%'`).Scan(&kept))
		if kept != 0 {
			t.Error("the password is in the records of the card")
		}
	})
}

func TestTheUserWillNotSignIn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_hand_over", `{"for":"payment"}`))
		w.Say(id, "买一个")
		a := w.Waits()
		if a.Browser == nil || a.Browser.Step != engine.StepPayment {
			t.Fatalf("the card shows %+v", a.Browser)
		}
		w.Must(w.Deny(ctx, a.ID))
		if len(got) != 2 || !strings.Contains(got[1], "will not do this now") {
			t.Errorf("the whale reads %q", got)
		}
		if w.Engine.Browser(id).Held {
			t.Error("still with the user")
		}
		state(t, w, id, engine.Done)
	})
}

// It must never happen that something gets to the browser while the user has it.
func TestTheUserTakesTheBrowser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		if err := w.TakeBrowser(ctx, id); !errors.Is(err, engine.ErrNoBrowser) {
			t.Errorf("with nothing open: %v", err)
		}
		if err := w.ShowBrowser(ctx, id); !errors.Is(err, engine.ErrNoBrowser) {
			t.Errorf("with nothing to show: %v", err)
		}
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop))
		w.Say(id, "打开")
		browsed(t, w, "the page", "browser_navigate "+toShop)
		w.Must(w.ShowBrowser(ctx, id)) // only to look at
		if got := w.Browser.Shown(); !slices.Equal(got, []int64{id}) || w.Engine.Browser(id).Held {
			t.Errorf("shown %v, %+v", got, w.Engine.Browser(id))
		}

		w.Must(w.TakeBrowser(ctx, id))
		w.Dsh.Play(id, surfs(&got, "browser_take_screenshot", `{}`, "browser_click", `{"target":"e7"}`))
		w.Say(id, "看看")
		w.Sleep(time.Hour)
		browsed(t, w, "while the user has it")
		a := w.Waits()
		if a.Browser == nil || *a.Browser != (engine.BrowserAsk{Site: "shop.test", Step: engine.StepTaken}) {
			t.Fatalf("the card shows %+v", a.Browser)
		}
		// The button beside the conversation settles the card too.
		w.Must(w.GiveBrowserBack(ctx, id))
		browsed(t, w, "given back", "browser_take_screenshot {}")
		if all, err := w.Waiting(ctx); err != nil || len(all) != 0 {
			t.Errorf("it still asks %+v, %v", all, err)
		}
		if len(got) != 3 || !strings.Contains(got[2], "browser_snapshot") {
			t.Errorf("it may click without another look: %q", got)
		}
		w.Must(w.TakeBrowser(ctx, id))
		w.Must(w.GiveBrowserBack(ctx, id)) // with no card
		if w.Engine.Browser(id).Held {
			t.Error("still with the user")
		}
	})
}

// Whoever waited is gone, so there is nothing left to say it is done to.
func TestTheUserIsSigningInWhenDshCrashes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_hand_over", `{"for":"sign_in"}`))
		w.Say(id, "登录")
		a := w.Waits()
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		if err := w.Approve(ctx, a.ID); err == nil {
			t.Error("it could be approved all the same")
		}
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "approval expired")
	})
}

// What whales had each for themselves before cannot go into the shared browser. It
// stays until the user has it moved, and is said until then.
func TestOldSignInsStayUntilTheUserSays(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := surfer(w), w.NewWhale("阿白", "")
		if old, err := w.OldLogins(ctx); err != nil || old {
			t.Errorf("at first: %v, %v", old, err)
		}
		var at []string
		for _, id := range []int64{id, other} {
			at = append(at, filepath.Join(w.Dir, "connectors", fmt.Sprint(id), "browser", "profile"))
			w.Must(os.MkdirAll(at[len(at)-1], 0o700))
		}
		w.Dsh.Crash() // starting anew leaves them alone too
		w.Sleep(5 * time.Second)
		if old, err := w.OldLogins(ctx); err != nil || !old {
			t.Errorf("they are not told of: %v, %v", old, err)
		}
		w.Must(w.TrashOldLogins(ctx))
		for _, at := range at {
			if _, err := os.Stat(at); err == nil {
				t.Errorf("%s is still there", at)
			}
		}
		if in, err := os.ReadDir(w.Trash); err != nil || len(in) != 2 {
			t.Errorf("in the Trash: %v, %v", in, err)
		}
		if old, _ := w.OldLogins(ctx); old {
			t.Error("still told of")
		}
	})
}

const typeTea = `{"target":"e3","text":"tea"}`

// One yes is good for the site and for what the whale is at, and for nothing else:
// not another site, not a button, not what the user says next.
func TestASiteIsAskedAboutOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		w.Browser.Put("https://other.test/", browsertest.Site{Title: "Other", Controls: []browsertest.Control{{Ref: "e3", Is: "textbox", Tag: "input", Words: "Search"}}})
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_snapshot", `{}`, "browser_type", typeTea, "browser_type", `{"target":"e3","text":"green tea"}`,
			"browser_click", `{"target":"e7"}`, "browser_navigate", `{"url":"https://other.test/"}`, "browser_type", typeTea, "browser_navigate", toShop, "browser_type", typeTea))
		w.Say(id, "买点茶")
		next := func(what string, want engine.BrowserAsk) int64 {
			t.Helper()
			a := w.Waits()
			if a.Browser == nil || *a.Browser != want {
				t.Fatalf("%s: the card shows %+v", what, a.Browser)
			}
			if got := string(w.BrowserPicture(a.ID)); !strings.HasPrefix(got, "picture of https://") {
				t.Errorf("%s: the picture is %q", what, got)
			}
			return a.ID
		}
		first := next("the first thing it does", engine.BrowserAsk{Site: "shop.test", Act: engine.ActSite})
		browsed(t, w, "only looked at", "browser_navigate "+toShop, "browser_snapshot {}")
		w.Must(w.Approve(ctx, first))
		if w.BrowserPicture(first) != nil {
			t.Error("the picture is kept")
		}
		second := next("a button", engine.BrowserAsk{Site: "shop.test", Act: engine.ActClick, Words: "Order now"})
		browsed(t, w, "after the first yes", "browser_type "+typeTea, `browser_type {"target":"e3","text":"green tea"}`)
		w.Must(w.Approve(ctx, second))
		w.Must(w.Approve(ctx, next("another site", engine.BrowserAsk{Site: "other.test", Act: engine.ActSite})))
		state(t, w, id, engine.Done) // back at the shop it did not ask again
		if len(got) != 9 {
			t.Errorf("answers = %q", got)
		}

		w.Dsh.Play(id, surfs(&got, "browser_type", typeTea))
		w.Say(id, "再来一点")
		next("the next thing the user wants", engine.BrowserAsk{Site: "shop.test", Act: engine.ActSite})
	})
}

func TestANoToASiteIsNoYes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_type", typeTea, "browser_type", typeTea))
		w.Say(id, "买点茶")
		w.Must(w.Deny(ctx, w.Waits().ID))
		if a := w.Waits(); a.Browser == nil || a.Browser.Act != engine.ActSite {
			t.Errorf("the card shows %+v", a.Browser)
		}
		browsed(t, w, "after a no", "browser_navigate "+toShop)
	})
}

// What was approved after dsh had gone is let through only when it is the same
// button on the same site.
func TestALateYesIsToThatButton(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		var got []string
		order := []string{"browser_navigate", toShop, "browser_click", `{"target":"e7"}`}
		w.Dsh.Play(id, surfs(&got, order...))
		w.Say(id, "下单")
		a := w.Waits()
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		w.Browser.Calls()
		w.Browser.Rename(shop, "e7", "Order ten")
		w.Dsh.Play(id, surfs(&got, order...))
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(5 * time.Second)
		if a := w.Waits(); a.Browser == nil || a.Browser.Words != "Order ten" {
			t.Errorf("the card shows %+v", a.Browser)
		}
		browsed(t, w, "another button", "browser_navigate "+toShop)
	})
}

// In a task a yes is good until the task is over, through every turn of it, and for
// nothing the chat does.
func TestASiteIsAskedAboutOnceInATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		var got []string
		buy := surfs(&got, "browser_navigate", toShop, "browser_type", typeTea)
		k := w.StartTask(id, "买茶", func(turn *enginetest.Turn) { buy(turn); turn.Pause(time.Minute) }, buy)
		a := w.Waits()
		if a.TaskID != k.ID || a.Browser == nil || a.Browser.Act != engine.ActSite {
			t.Fatalf("the card shows %+v", a)
		}
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(time.Second)
		if _, err := w.TellTask(ctx, k.ID, engine.Outgoing{Key: "more", Text: "再加一盒"}); err != nil {
			t.Fatal(err)
		}
		w.Sleep(10 * time.Minute)
		once := []string{"browser_navigate " + toShop, "browser_type " + typeTea}
		browsed(t, w, "two turns of the task", append(once, once...)...)

		w.Dsh.Play(id, buy)
		w.Say(id, "你也买一盒")
		if a := w.Waits(); a.TaskID != 0 || a.Browser == nil || a.Browser.Act != engine.ActSite {
			t.Errorf("the chat asks %+v", a)
		}
	})
}

// While a whale is at work in the browser the user can see what it does there, and
// nobody looks at the page once it is not.
func TestTheUserSeesWhatAWhaleDoesInTheBrowser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := surfer(w), w.NewWhale("阿白", "")
		w.Browser.Put(shop, browsertest.Site{Title: "Shop", Controls: []browsertest.Control{{Ref: "e7", Is: "button", Tag: "button", Words: "Order now"}}})
		see := func(what, want string) {
			t.Helper()
			got, err := w.BrowserView(ctx, id)
			if err != nil || string(got) != want {
				t.Errorf("%s: sees %q, %v, want %q", what, got, err, want)
			}
			if took := w.Browser.Seen(); (len(took) == 0) != (want == "") {
				t.Errorf("%s: took %q", what, took)
			}
		}
		at := func(what string, working bool, doing engine.BrowserDoing, words string, done bool) {
			t.Helper()
			if b := w.Engine.Browser(id); b.Working != working || b.Doing != doing || b.Words != words || b.Done != done {
				t.Errorf("%s: the browser is %+v", what, b)
			}
		}
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_click", `{"target":"e7"}`))
		see("before anything", "")
		w.Events()
		w.Say(id, "买茶")
		a := w.Waits()
		at("about to click", true, engine.DoingClick, "Order now", false)
		if !slices.ContainsFunc(w.Events(), func(e engine.Event) bool { return e.Kind == engine.BrowserChanged && e.WhaleID == id }) {
			t.Error("no event told of it")
		}
		see("about to click", "glimpse of "+shop)
		if b := w.Engine.Browser(other); b.Working || b.Site != "" {
			t.Errorf("the other whale is there too: %+v", b)
		}
		w.Must(w.TakeBrowser(ctx, id))
		see("with the user", "")
		w.Must(w.GiveBrowserBack(ctx, id))
		see("not looked at again yet", "")
		w.Must(w.Deny(ctx, a.ID))
		w.Settle()
		at("over", false, "", "", false)
		see("over", "")
		if b := w.Engine.Browser(id); b.Site != "shop.test" {
			t.Errorf("the page is gone: %+v", b)
		}
	})
}

// One that does something else for a while is not in the browser any more, though its
// turn goes on.
func TestAWhaleThatDoesSomethingElseIsNotInTheBrowser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		w.Browser.Put(shop, browsertest.Site{Title: "Shop"})
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Theirs("browser", "browser_navigate", toShop)
			t.Pause(30 * time.Second)
			t.Theirs("browser", "browser_find", `{}`)
			t.Pause(10 * time.Minute)
			t.Theirs("browser", "browser_find", `{}`)
			t.Hang()
		})
		w.Say(id, "看看")
		for _, c := range []struct {
			after time.Duration
			want  bool
		}{{25 * time.Second, true}, {50 * time.Second, true}, {time.Minute, false}, {8*time.Minute + 30*time.Second, true}} {
			w.Sleep(c.after)
			if b := w.Engine.Browser(id); b.Working != c.want {
				t.Errorf("%v later: %+v, want at work %t", c.after, b, c.want)
			}
			if shot, err := w.BrowserView(ctx, id); err != nil || (shot != nil) != c.want {
				t.Errorf("%v later the user sees %q, %v", c.after, shot, err)
			}
		}
		w.Dsh.Crash()
		w.Settle()
		if b := w.Engine.Browser(id); b.Working {
			t.Errorf("dsh is gone: %+v", b)
		}
	})
}

// It must never happen that what the user sees of a page is written down or gets to
// the whale.
func TestThePictureOfAPageIsKeptNowhere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		w.Browser.Put(shop, browsertest.Site{Shot: []byte("a very private picture")})
		var got []string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			surfs(&got, "browser_navigate", toShop)(t)
			t.Pause(10 * time.Second)
			surfs(&got, "browser_snapshot", `{}`)(t)
			t.Say("好了")
		})
		w.Say(id, "看看")
		w.Sleep(5 * time.Second)
		if shot, err := w.BrowserView(ctx, id); err != nil || string(shot) != "a very private picture" {
			t.Fatalf("got %q, %v", shot, err)
		}
		w.Sleep(time.Minute)
		if strings.Contains(strings.Join(got, "\n")+chat(w, id), "private picture") {
			t.Errorf("the whale got it: %q", got)
		}
		w.Must(filepath.WalkDir(w.Dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			raw, err := os.ReadFile(path)
			if strings.Contains(string(raw), "private picture") {
				t.Errorf("it is in %s", path)
			}
			return err
		}))
	})
}

// A whale that needs the browser gets a card to the switch, and turns nothing itself.
func TestAWhaleWithoutTheBrowserGetsACard(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		offer := func(id int64) (answer string) {
			t.Helper()
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				answer, _ = t.Ours("connector_offer", map[string]any{"which": "browser"})
				t.Ours("connector_offer", map[string]any{"which": "browser"})
				t.Say("要你打开一下")
			})
			w.Say(id, "你能操作浏览器么，操作给我看看")
			w.Sleep(time.Minute)
			return answer
		}
		check := func(when string, id int64, cards int, want string) {
			t.Helper()
			got, n := offer(id), 0
			for _, x := range notices(t, w, id, engine.NoticeConnect) {
				if x.Detail == engine.ConnectBrowser {
					n++
				}
			}
			if !strings.Contains(got, want) || n != cards {
				t.Errorf("%s: the whale reads %q, %d cards, want %q and %d", when, got, n, want, cards)
			}
		}
		w.Must(errOf(w.SetBrowser(ctx, false)))
		w.Sleep(3 * time.Second)
		check("switched off", a, 1, "switched off")
		if !theBrowser(w).Off {
			t.Error("the whale switched it on itself")
		}

		w.Browser.Miss(errors.New(connector.NoChrome))
		c, err := w.SetBrowser(ctx, true)
		w.Must(err)
		w.Must(errOf(w.TryConnector(ctx, c.ID)))
		check("no Chrome", a, 2, "neither Google Chrome nor Microsoft Edge")
		w.Browser.Miss(errors.New("it fell over"))
		w.Must(errOf(w.TryConnector(ctx, c.ID)))
		check("it does not start", a, 3, "does not start")
		w.Browser.Miss(nil)
		w.Must(errOf(w.TryConnector(ctx, c.ID)))
		w.Sleep(3 * time.Second)
		check("on", a, 3, "on already")

		w.Must(w.SetConnectorForWhale(ctx, c.ID, b, false))
		w.Sleep(3 * time.Second)
		check("left out", b, 1, "has not let you use it")
		w.Must(errOf(w.SetBrowser(ctx, false)))
		w.Sleep(3 * time.Second)
		check("off again", a, 4, "switched off")
	})
}

// Loading the tools of the browser is the whale getting ready. It is not at work in
// the browser, and has read nothing from outside.
func TestLoadingTheBrowserIsNotUsingIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use(connector.ToolName("browser", "load_tools"), `{"tools":["browser_navigate"]}`, "Loaded: mcp__browser__browser_navigate.")
			t.Ours("memory_write", remember("以后都用中文", "以后都用中文", nil))
			t.Hang()
		})
		w.Say(id, "以后都用中文")
		w.Sleep(5 * time.Second)
		if b := w.Engine.Browser(id); b.Working {
			t.Errorf("it is taken to be in the browser: %+v", b)
		}
		if m := memories(t, w, id); len(m) != 1 || m[0].Origin != memory.FromUser {
			t.Errorf("memories %+v", m)
		}
	})
}

// A task that was left says what it did, and loading tools is nothing it did.
func TestLoadingTheBrowserIsNothingATaskDid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		k := w.StartTask(id, "看看网站", func(t *enginetest.Turn) {
			t.Use(connector.ToolName("browser", "load_tools"), `{"tools":["browser_navigate"]}`, "Loaded: mcp__browser__browser_navigate.")
			t.Use("bash", `{"command":"ls"}`, "a")
			t.Hang()
		})
		w.Must(w.StopTask(ctx, k.ID))
		if k := w.TaskNow(k.ID); k.Why == nil || len(k.Why.Did) != 1 {
			t.Errorf("why %+v", k.Why)
		}
	})
}
