package connector_test

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/connector"
)

func TestCreateKeepsTheSecretOutOfTheDatabase(t *testing.T) {
	f := newFixture(t)
	c := f.create(local("notes", "ok"))
	got, err := f.s.Connector(ctx, c.ID)
	must(t, err)
	want := local("notes", "ok")
	want.Values[1].Value = "" // never handed out
	if !reflect.DeepEqual(got.Definition, want) || !reflect.DeepEqual(got, c) || !got.Everyone || got.Ready() {
		t.Fatalf("got %+v", got)
	}
	if s := f.keys.secrets(); !slices.Equal(s, []string{"s3cret"}) {
		t.Fatalf("keychain holds %v", s)
	}
	must(t, f.db.Close())
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(f.path + suffix)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "s3cret") {
			t.Fatalf("the secret is in %s%s", f.path, suffix)
		}
	}
}

func TestDefinitionRules(t *testing.T) {
	f := newFixture(t)
	values := func(vs ...connector.Value) func(*connector.Definition) {
		return func(d *connector.Definition) { d.Values = vs }
	}
	type change = func(*connector.Definition)
	for name, c := range map[string]struct {
		base   connector.Definition
		change change
		want   error
	}{
		"name in capitals":     {local("a", "ok"), func(d *connector.Definition) { d.Name = "Notes" }, connector.ErrDefinition},
		"name with underscore": {local("a", "ok"), func(d *connector.Definition) { d.Name = "a__b" }, connector.ErrDefinition},
		"name too long":        {local("a", "ok"), func(d *connector.Definition) { d.Name = strings.Repeat("a", 33) }, connector.ErrDefinition},
		"our own name":         {local("a", "ok"), func(d *connector.Definition) { d.Name = "mywhale" }, connector.ErrDefinition},
		"our other name":       {local("a", "ok"), func(d *connector.Definition) { d.Name = "mywhale-kit" }, connector.ErrDefinition},
		"no title":             {local("a", "ok"), func(d *connector.Definition) { d.Title = " " }, connector.ErrDefinition},
		"no transport":         {local("a", "ok"), func(d *connector.Definition) { d.Transport = "sse" }, connector.ErrDefinition},
		"no command":           {local("a", "ok"), func(d *connector.Definition) { d.Command = "" }, connector.ErrDefinition},
		"command with url":     {local("a", "ok"), func(d *connector.Definition) { d.URL = "https://x.dev" }, connector.ErrDefinition},
		"url with command":     {remote("a", "https://x.dev"), func(d *connector.Definition) { d.Command = "x" }, connector.ErrDefinition},
		"no url":               {remote("a", ""), nil, connector.ErrDefinition},
		"url of a file":        {remote("a", "file:///etc/passwd"), nil, connector.ErrDefinition},
		"bad env name":         {local("a", "ok"), values(connector.Value{Name: "A B", Value: "x"}), connector.ErrDefinition},
		"bad header name":      {remote("a", "https://x.dev"), values(connector.Value{Name: "A:", Value: "x"}), connector.ErrDefinition},
		"header of two lines":  {remote("a", "https://x.dev"), values(connector.Value{Name: "A", Value: "x\r\nB: y", Secret: true}), connector.ErrDefinition},
		"value twice":          {remote("a", "https://x.dev"), values(connector.Value{Name: "A", Value: "x"}, connector.Value{Name: "a", Value: "y"}), connector.ErrDefinition},
		// Nothing is put in place of these.
		"template in argument": {local("a", "ok"), func(d *connector.Definition) { d.Args = []string{"${credential:DEEPSEEK_API_KEY}"} }, connector.ErrDefinition},
		"template in url":      {remote("a", "https://x.dev/${credential:DEEPSEEK_API_KEY}"), nil, connector.ErrDefinition},
		"template in value":    {local("a", "ok"), values(connector.Value{Name: "A", Value: "${credential:X}"}), connector.ErrDefinition},
		"secret not given":     {local("a", "ok"), values(connector.Value{Name: "A", Secret: true}), connector.ErrSecretNotFound},
		"key in the open":      {local("a", "ok"), values(connector.Value{Name: "GITHUB_TOKEN", Value: "x"}), connector.ErrPlainSecret},
		"header in the open":   {remote("a", "https://x.dev"), values(connector.Value{Name: "X-Api-Key", Value: "x"}), connector.ErrPlainSecret},
		"key as argument":      {local("a", "ok"), func(d *connector.Definition) { d.Args = []string{"--api-key", "x"} }, connector.ErrPlainSecret},
		"key as argument, =":   {local("a", "ok"), func(d *connector.Definition) { d.Args = []string{"--token=x"} }, connector.ErrPlainSecret},
		"key in the url":       {remote("a", "https://x.dev/mcp?apiKey=x"), nil, connector.ErrPlainSecret},
		"password in the url":  {remote("a", "https://me:pw@x.dev/mcp"), nil, connector.ErrPlainSecret},
		"secret in the clear":  {remote("a", "http://x.dev/mcp"), nil, connector.ErrInsecure},
	} {
		if c.change != nil {
			c.change(&c.base)
		}
		if _, err := f.s.Create(ctx, connector.New{Definition: c.base}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	cs, err := f.s.List(ctx)
	must(t, err)
	if len(cs) != 0 || len(f.keys.keys) != 0 {
		t.Fatalf("left behind: %v, keys %v", cs, f.keys.keys)
	}
	for _, d := range []connector.Definition{
		{Name: "a", Title: "a", Transport: connector.HTTP, URL: "http://nas.local/mcp"},
		remote("b", "http://127.0.0.1:9/mcp"), remote("c", "http://localhost/mcp"),
		{Name: "d", Title: "d", Transport: connector.Stdio, Command: "npx", Args: []string{"--token-limit", "5", "$HOME"}},
	} {
		f.create(d)
	}
}

func TestUpdateKeepsOrReplacesTheSecret(t *testing.T) {
	f := newFixture(t)
	f.create(local("other", "ok"))
	c := f.create(local("notes", "ok"))
	d := c.Definition // the secret comes back empty: keep it
	d.Title, d.Values[0].Value = "笔记", "silent"
	c, err := f.s.Update(ctx, c.ID, d)
	must(t, err)
	if c.Title != "笔记" || c.Values[0].Value != "silent" || len(f.keys.keys) != 2 {
		t.Fatalf("got %+v, %d keys", c, len(f.keys.keys))
	}
	d.Values[1].Value = "new"
	_, err = f.s.Update(ctx, c.ID, d)
	must(t, err)
	if s := f.keys.secrets(); !slices.Equal(s, []string{"new", "s3cret"}) {
		t.Fatalf("keychain holds %v", s)
	}
	d.Values = append(d.Values[:1:1], connector.Value{Name: "OTHER_TOKEN", Secret: true})
	_, err = f.s.Update(ctx, c.ID, d)
	wantErr(t, err, connector.ErrSecretNotFound)
	d.Values = nil
	_, err = f.s.Update(ctx, c.ID, d)
	must(t, err)
	if s := f.keys.secrets(); !slices.Equal(s, []string{"s3cret"}) {
		t.Fatalf("keychain holds %v", s)
	}
	d.Name = "other"
	_, err = f.s.Update(ctx, c.ID, d)
	wantErr(t, err, connector.ErrNameTaken)
	d.Name = "free"
	_, err = f.s.Update(ctx, 99, d)
	wantErr(t, err, connector.ErrNotFound)
}

func TestKeychainTrouble(t *testing.T) {
	f := newFixture(t)
	c := f.create(local("notes", "ok"))
	locked := errors.New("locked")
	f.keys.fail = locked
	_, err := f.s.Create(ctx, connector.New{Definition: local("b", "ok")})
	wantErr(t, err, locked)
	if cs, _ := f.s.List(ctx); len(cs) != 1 {
		t.Fatalf("%d connectors, want 1: one has no key", len(cs))
	}
	// It is gone, but its key is not, and that is said.
	err = f.s.Delete(ctx, c.ID)
	wantErr(t, err, connector.ErrSecretLeft)
	wantErr(t, err, locked)
	if cs, _ := f.s.List(ctx); len(cs) != 0 {
		t.Fatal("still there")
	}
	f.keys.fail = nil
	must(t, f.s.Sweep(ctx))
	if len(f.keys.keys) != 0 {
		t.Fatalf("keychain still holds %v", f.keys.keys)
	}
	wantErr(t, f.s.Delete(ctx, c.ID), connector.ErrNotFound)
}
