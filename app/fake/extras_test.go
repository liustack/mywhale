package fake_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
)

func steps(w *fake.World, n int) {
	for range n {
		w.Step()
	}
}

func TestConnectorsShowEveryState(t *testing.T) {
	w := world(t)
	sv := w.Services()
	trials, states := map[connectors.Trial]bool{}, map[connectors.State]bool{}
	for _, c := range sv.Connectors.Connectors() {
		trials[c.Trial] = true
	}
	for _, k := range sv.Whales.Whales() {
		for _, u := range sv.Connectors.OfWhale(k.ID) {
			states[u.State] = true
		}
	}
	if len(trials) < 3 || !states[connectors.Ready] || !states[connectors.Held] || !states[connectors.Lost] || !states[connectors.Partly] || !states[connectors.Waiting] || !states[connectors.Off] {
		t.Errorf("试连 %v，在鲸鱼那里 %v", trials, states)
	}
	id, err := sv.Connectors.Add(connectors.Definition{Title: "新的", Transport: connectors.Web, URL: "https://bad.example.com", Values: []connectors.Value{{Name: "K", Value: "sk-1", Secret: true}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	steps(w, 100)
	for _, c := range sv.Connectors.Connectors() {
		if c.ID == id && c.Trial != connectors.Broken {
			t.Errorf("连不上的是 %+v", c)
		}
	}
	if strings.Contains(fmt.Sprintf("%+v", sv.Connectors.Connectors()), "sk-1") {
		t.Error("密钥又给出来了")
	}
	w.LoseChrome()
	if b := sv.Connectors.Browser(fake.Tokyo); !b.On || !b.NoChrome || b.State != connectors.Held {
		t.Errorf("没装 Chrome 是 %+v", b)
	}
	if err := sv.Computer.Set(true); err != nil {
		t.Fatal(err)
	}
	if u := sv.Computer.Computer(); !u.On || !u.Pending {
		t.Errorf("刚打开是 %+v", u)
	}
	steps(w, 100)
	if err := errors.Join(sv.Computer.LetWhale(fake.Tokyo, false), sv.Computer.Allow(computer.Control, "")); err != nil {
		t.Fatal(err)
	}
	steps(w, 100)
	if u := sv.Computer.Computer(); u.Pending || u.Has(fake.Tokyo) || !u.Has(fake.Main) || u.Control != computer.All || u.Screen != computer.None {
		t.Errorf("过一会儿是 %+v", u)
	}
}
