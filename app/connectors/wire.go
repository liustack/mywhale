package connectors

import (
	"encoding/json"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/liustack/mywhale/locales"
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

var (
	errSeveral error = &unread{locales.ConnectorFormSeveral}
	errUnknown error = &unread{locales.ConnectorFormUnknown}
)

// unread 是粘进来的一段认不了的原因，要显示的时候才照界面的语言写成句子。
type unread struct{ say func() string }

func (e *unread) Error() string { return e.say() }

// holder 是文档里占位子的那一截，要用户换成自己的。
// i18n: 认说明里留着等人填的那一格
var holder = regexp.MustCompile(`(?i)\$\{[^}]*\}|<[^>]*>|\{\{?\w+\}?\}|\S*your\S*|\S*你的.*|\S*_here\b|\S*x{4,}\S*|\S*(\.{3}|…)$`)

// emptied 去掉占位子的那一截。占在最后的，前面照抄的几个字留给 before，
// 比如「Bearer <你的密钥>」：用户只会填密钥，Bearer 得替他写上。
func emptied(v string) (value, before string, held bool) {
	at := holder.FindStringIndex(v)
	switch {
	case at == nil:
		return v, "", false
	case at[1] == len(v):
		return "", v[:at[0]], true
	}
	return "", "", true
}

// runners 是文档里那种命令开头的程序。
var runners = []string{"npx", "bunx", "uvx", "uv", "pipx", "docker", "node", "python", "python3", "deno"}

// read 认粘进来的一段：一段配置，一个网址，或者一行命令。before 是各格里占位子前面照抄的字。
// 都不是就 ok 为假。
func read(text string) (d Definition, before map[string]string, ok bool, err error) {
	text = strings.TrimSpace(text)
	if rest, fenced := strings.CutPrefix(text, "```"); fenced { // 连着代码块的记号一起抄来的
		_, rest, _ = strings.Cut(rest, "\n")
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "```"))
	}
	if d, before, ok, err = pasted(text); ok {
		return d, before, ok, err
	}
	w := words(text)
	if strings.Contains(text, "\n") || len(w) == 0 {
		return d, nil, false, nil
	}
	if u, err := url.Parse(text); err == nil && len(w) == 1 && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		parts := slices.DeleteFunc(strings.Split(u.Hostname(), "."), func(p string) bool { return p == "www" || p == "mcp" || p == "api" })
		return Definition{Title: strings.Join(parts[:min(1, len(parts))], ""), Transport: Web, URL: text}, nil, true, nil
	}
	if len(w) > 1 && slices.Contains(runners, w[0]) {
		title := ""
		if i := slices.IndexFunc(w[1:], func(a string) bool { return !strings.HasPrefix(a, "-") && a != "run" }); i >= 0 {
			title, _, _ = strings.Cut(path.Base(w[i+1]), "@")
		}
		return Definition{Title: title, Transport: Program, Command: w[0], Args: w[1:]}, nil, true, nil
	}
	return d, nil, false, nil
}

// lenient 把文档里常见的写法改成规矩的 JSON：弯引号，最后一项后面多出来的逗号。
func lenient(text string) string {
	text = strings.NewReplacer("“", `"`, "”", `"`).Replace(text)
	return extraComma.ReplaceAllString(text, "$1")
}

var extraComma = regexp.MustCompile(`,(\s*[}\]])`)

// server 是各家文档里给的那种配置里的一个。
type server struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	ServerURL string            `json:"serverUrl"`
	Headers   map[string]string `json:"headers"`
}

// pasted 认各家文档里给的 JSON 配置。不是配置就 ok 为假，照普通的字粘进去。
// 照原样认不出，再当它是写得不规矩的认一遍。
func pasted(text string) (d Definition, before map[string]string, ok bool, err error) {
	if d, before, ok, err = strict(text); ok {
		return d, before, ok, err
	}
	return strict(lenient(text))
}

func strict(text string) (d Definition, before map[string]string, ok bool, err error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "{") {
		if !strings.HasPrefix(text, `"`) {
			return d, nil, false, nil
		}
		text = "{" + strings.TrimSuffix(text, ",") + "}" // 只抄了中间那一段
	}
	var whole map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &whole) != nil {
		return d, nil, false, nil
	}
	for _, k := range []string{"mcpServers", "servers"} {
		if in, has := whole[k]; has {
			whole = nil
			if json.Unmarshal(in, &whole) != nil {
				return d, nil, false, nil
			}
		}
	}
	var one server
	name := ""
	if json.Unmarshal([]byte(text), &one) != nil || one.Command == "" && one.URL == "" && one.ServerURL == "" {
		if len(whole) > 1 {
			return d, nil, true, errSeveral
		}
		for k, v := range whole {
			one = server{}
			if name = k; json.Unmarshal(v, &one) != nil {
				return d, nil, false, nil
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
		return d, nil, false, nil
	}
	if shortName.MatchString(name) {
		d.Name = name
	}
	before = map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(given)) {
		v, lead, held := emptied(given[k])
		if held {
			before[k] = lead
		}
		d.Values = append(d.Values, Value{Name: k, Value: v, Secret: secretive(k)})
	}
	return d, before, true, nil
}
