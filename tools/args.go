package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/whale"
)

// Refusal is an error the model should read, one sentence saying what to do
// instead. A Backend returns it, wrapped or not. Any other error stays inside.
type Refusal string

func (r Refusal) Error() string { return string(r) }

func refuse(format string, a ...any) error { return Refusal(fmt.Sprintf(format, a...)) }

const internalError = "Internal error in the app. The call may or may not have taken effect, check before trying again."

// inTask is embedded in the arguments of tools a long task can call.
type inTask struct {
	TaskID int64 `json:"task_id"`
}

func (t inTask) task() int64 { return t.TaskID }

// add registers one tool. The first line of the description of an OnDemand one is
// all the model sees before it loads it, so it says when to think of the tool. The
// SDK is given the schema to show, the checking is done here so that the model gets
// messages it can act on.
func add[A any](s *Server, set Set, name, description string, schema map[string]any,
	run func(context.Context, Caller, A) (string, error)) {
	addSeen(s, set, name, description, schema, func(ctx context.Context, c Caller, a A) (string, []byte, error) {
		text, err := run(ctx, c, a)
		return text, nil, err
	})
}

// addSeen is add for a tool that also gives a picture, nil when there is none.
func addSeen[A any](s *Server, set Set, name, description string, schema map[string]any,
	run func(context.Context, Caller, A) (string, []byte, error)) {
	def := &mcp.Tool{Name: name, Description: description, InputSchema: schema}
	for _, k := range kindsOf(name) {
		v := s.services[route{k, set}]
		v.defs = append(v.defs, def)
		serve(s, v, def, run)
	}
}

// serve answers the calls of a tool. Whoever only looks gets through to run with
// nothing but what is known to change nothing, see Looks.
func serve[A any](s *Server, v *service, def *mcp.Tool, run func(context.Context, Caller, A) (string, []byte, error)) {
	name := def.Name
	v.mcp.AddTool(def,
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			from, ok := s.holder(req.Extra.Header)
			if !ok {
				return reply("This token was revoked.", true), nil
			}
			text, picture, err := func() (string, []byte, error) {
				var a A
				if err := decode(req.Params.Arguments, &a); err != nil {
					return "", nil, err
				}
				c := Caller{WhaleID: from.whale, Look: from.look}
				if t, ok := any(a).(interface{ task() int64 }); ok {
					if t.task() < 0 {
						return "", nil, refuse("task_id must be the number you were given for this long task.")
					}
					c.TaskID = t.task()
				}
				if c.Look && !Looks(name) {
					text, err := s.hold(ctx, c, name, req.Params.Arguments)
					return text, nil, err
				}
				return run(context.WithValue(ctx, argumentsKey{}, req.Params.Arguments), c, a)
			}()
			var refusal Refusal
			switch {
			case ctx.Err() != nil && errors.Is(err, ctx.Err()):
				return nil, err // given up by whoever called, who hears nothing more
			case err == nil:
				answer := reply(text, false)
				if len(picture) > 0 {
					answer.Content = append(answer.Content, &mcp.ImageContent{Data: picture, MIMEType: http.DetectContentType(picture)})
				}
				return answer, nil
			case errors.As(err, &refusal):
				return reply(string(refusal), true), nil
			}
			s.cfg.Log(fmt.Errorf("tools: %s for whale %d: %w", name, from.whale, err))
			return reply(internalError, true), nil
		})
}

func reply(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isError}
}

func decode(raw json.RawMessage, into any) error {
	if len(raw) == 0 {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	// A misspelled argument must not be dropped in silence.
	d.DisallowUnknownFields()
	err := d.Decode(into)
	var wrong *json.UnmarshalTypeError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &wrong):
		return refuse("%s has the wrong type, got a %s.", wrong.Field, wrong.Value)
	}
	if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return refuse("unknown argument %s.", field)
	}
	return refuse("the arguments are not a JSON object.")
}

// check gathers the first thing wrong with a call.
type check struct{ err error }

func (c *check) fail(format string, a ...any) {
	if c.err == nil {
		c.err = refuse(format, a...)
	}
}

// text trims *v and checks its length in characters.
func (c *check) text(name string, v *string, max int, required bool) {
	*v = strings.TrimSpace(*v)
	switch n := utf8.RuneCountInString(*v); {
	case n == 0 && required:
		c.fail("%s is required.", name)
	case n > max:
		c.fail("%s is too long: %d characters, the limit is %d.", name, n, max)
	}
}

// codename trims *v and checks how wide it is, see whale.NameWidth.
func (c *check) codename(name string, v *string, required bool) {
	c.text(name, v, MaxName, required)
	if n := whale.NameWidth(*v); c.err == nil && n > MaxName {
		c.fail("%s is too long: %d columns, the limit is %d, a Chinese, Japanese or Korean character taking 2. Make it shorter.", name, n, MaxName)
	}
}

// strings checks a list of short texts: how many there are, and the length of
// each in characters. Blanks are dropped downstream, so they do not fail here.
func (c *check) strings(name string, v []string, max, maxEach int) {
	if len(v) > max {
		c.fail("%s has %d items, the most is %d.", name, len(v), max)
		return
	}
	for _, s := range v {
		if n := utf8.RuneCountInString(strings.TrimSpace(s)); n > maxEach {
			c.fail("each of %s is too long: %d characters, the limit is %d.", name, n, maxEach)
			return
		}
	}
}

// phrasings checks other ways of saying what is searched for, and gives them
// trimmed, without blanks.
func (c *check) phrasings(name string, v []string, max, maxEach int) []string {
	c.strings(name, v, max, maxEach)
	var out []string
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c *check) oneOf(name, v string, allowed []string) {
	switch {
	case v == "":
		c.fail("%s is required.", name)
	case !slices.Contains(allowed, v):
		c.fail("%s must be one of %s.", name, strings.Join(allowed, ", "))
	}
}

// id checks the number of something that must be given.
func (c *check) id(name string, v int64) {
	switch {
	case v == 0:
		c.fail("%s is required.", name)
	case v < 0:
		c.fail("%s must be a positive number.", name)
	}
}

// optional checks a number where 0 means not given.
func (c *check) optional(name string, v int64) {
	if v < 0 {
		c.fail("%s must be a positive number.", name)
	}
}

// count applies the default to 0 and keeps the rest within 1 and max.
func (c *check) count(name string, v *int, def, max int) {
	if *v == 0 {
		*v = def
	}
	if *v < 1 || *v > max {
		c.fail("%s must be between 1 and %d.", name, max)
	}
}

func (c *check) path(name string, v *string, required bool) {
	c.text(name, v, MaxPath, required)
	if *v != "" && !filepath.IsAbs(*v) {
		c.fail("%s must be an absolute path starting with /, got %q.", name, *v)
	}
}

// The helpers below write the JSON schema the model sees.

type props = map[string]any

func object(p props, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": p, "additionalProperties": false}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func str(description string, max int) map[string]any {
	return map[string]any{"type": "string", "description": description, "maxLength": max}
}

func choice(description string, allowed []string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": allowed}
}

func number(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func boolean(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func list(description string, items map[string]any, max int) map[string]any {
	return map[string]any{"type": "array", "description": description, "items": items, "maxItems": max}
}

// alsoArg is the other ways of saying what a search is for.
func alsoArg() map[string]any {
	return list("Up to "+fmt.Sprint(MaxAlso)+" other ways of saying it, each a few keywords, searched as well. "+
		"Use it when you cannot tell which words were used: a synonym, the everyday word for a term, the other language. "+
		"Each needs a word that query does not have: one that only repeats words of query adds nothing. "+
		// i18n: told to the model, not shown: 的 and 了 are the Chinese words that find nearly everything.
		"Only words that tell something: a word like 的, 了, the or of finds nearly everything. "+
		"A result with all the words of one of these but not of query is marked "+someWords+".",
		map[string]any{"type": "string", "maxLength": MaxQuery}, MaxAlso)
}

func memoryArg() map[string]any {
	return number("Only if you do this because of something you remember and the user did not just ask for it: the number of that memory. " +
		"The user is shown it as the reason.")
}

func taskArg() map[string]any {
	return number("Only inside a long task: the task number you were given. Leave it out in the main chat.")
}
