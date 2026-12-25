package connectors

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// words 把一行命令拆成一格一格，引号里的空格不拆，反斜杠让后面那个字照原样。
func words(line string) []string {
	var out []string
	var now strings.Builder
	var quote rune
	in, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			now.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, in = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			now.WriteRune(r)
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if in {
				out = append(out, now.String())
				now.Reset()
				in = false
			}
		default:
			now.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, now.String())
	}
	return out
}

// line 是 words 倒过来：拆开还是原来那几格。
func line(command string, args []string) string {
	if command == "" && len(args) == 0 {
		return ""
	}
	out := make([]string, 0, len(args)+1)
	for _, a := range append([]string{command}, args...) {
		if a == "" || strings.ContainsAny(a, " \t\n'\"\\") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out = append(out, a)
	}
	return strings.Join(out, " ")
}

var secretWords = regexp.MustCompile(`(?i)key|token|secret|passw|authorization|cookie`)

// secretive 报告一格的名称像不像密钥，像就先替你勾上。
func secretive(name string) bool { return secretWords.MatchString(name) }

var shortName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var errSeveral = errors.New("这段配置里不止一个连接器，一次贴一个")

// server 是各家文档里给的那种配置里的一个。
type server struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	ServerURL string            `json:"serverUrl"`
	Headers   map[string]string `json:"headers"`
}

// pasted 认各家文档里给的 JSON 配置。不是配置就 ok 为假，照普通的字贴进去。
func pasted(text string) (d Definition, ok bool, err error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "{") {
		if !strings.HasPrefix(text, `"`) {
			return d, false, nil
		}
		text = "{" + strings.TrimSuffix(text, ",") + "}" // 只抄了中间那一段
	}
	var whole map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &whole) != nil {
		return d, false, nil
	}
	for _, k := range []string{"mcpServers", "servers"} {
		if in, has := whole[k]; has {
			whole = nil
			if json.Unmarshal(in, &whole) != nil {
				return d, false, nil
			}
		}
	}
	var one server
	name := ""
	if json.Unmarshal([]byte(text), &one) != nil || one.Command == "" && one.URL == "" && one.ServerURL == "" {
		if len(whole) > 1 {
			return d, true, errSeveral
		}
		for k, v := range whole {
			one = server{}
			if name = k; json.Unmarshal(v, &one) != nil {
				return d, false, nil
			}
		}
	}
	if one.URL == "" {
		one.URL = one.ServerURL
	}
	d = Definition{Title: name, Transport: Web, URL: one.URL}
	given := one.Headers
	switch {
	case one.Command != "":
		d.Transport, d.URL, d.Command, d.Args, given = Program, "", one.Command, one.Args, one.Env
	case one.URL == "":
		return d, false, nil
	}
	if shortName.MatchString(name) {
		d.Name = name
	}
	for _, k := range slices.Sorted(maps.Keys(given)) {
		v := given[k]
		if strings.Contains(v, "${") || strings.ContainsAny(v, "<>") || strings.Contains(strings.ToUpper(v), "YOUR") {
			v = "" // 文档里占位子的，要你自己填
		}
		d.Values = append(d.Values, Value{Name: k, Value: v, Secret: secretive(k)})
	}
	return d, true, nil
}
