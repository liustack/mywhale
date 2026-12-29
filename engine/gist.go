package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// What a whale is told of a card that waits for the user, when it is in a
// session that did not put the card there. It has to be able to say what the
// card asks for, so this goes by the same arguments the card shows. It is
// short, and what looks like a password or a key stays out of it.

const (
	gistValue  = 80  // characters of one argument
	gistFields = 10  // arguments
	gistArgs   = 400 // characters of all of them, give or take the last one
	gistLine   = 200 // characters of a command, and of the reason
	leftOut    = "(left out)"
)

// AskText says what a card asks for, on one line.
func AskText(a Ask) string {
	if r := a.Routine; r != nil {
		return fmt.Sprintf("turning on your routine %q again, which was turned off after %d runs in a row failed", cut(oneLine(r.Title), gistValue), r.Times)
	}
	if l := a.Wake; l != nil && l.TaskID == 0 {
		return "letting you go on by yourself with what came in, which the app could not get you to"
	}
	if l := a.Wake; l != nil {
		return fmt.Sprintf("letting you go on by yourself from your long task #%d, %q, which the app could not get you to", l.TaskID, cut(oneLine(l.Title), gistValue))
	}
	why := cut(noSecrets(a.Text), gistLine)
	if a.Kind == askQuestion {
		return why
	}
	out := cut(oneLine(a.Tool), gistLine)
	if a.Connector != "" {
		out += fmt.Sprintf(" of %q,", cut(oneLine(a.Connector), gistValue))
	}
	switch does := doesText(a); {
	case a.Unseen:
		out += ", with arguments the app could not read"
	case does != "":
		out += " " + does
	default:
		out = strings.TrimSuffix(out, ",") + ", with no arguments"
	}
	// The reason of a proposal is one of its arguments.
	if why != "" && !strings.Contains(out, ": "+why) {
		out += ". " + why
	}
	return out
}

// doesText is what a call would do: for the tools of dsh the part that says
// most, as on the line of a call in the chat, and for all others the arguments
// by name, as nobody knows which of them counts.
func doesText(a Ask) string {
	if !viaConnector(a.Tool) {
		if s := gist(a.Args); s != "" {
			return cut(noSecrets(s), gistLine)
		}
		if s := patched(a.Args); s != "" {
			return cut(noSecrets(s), gistLine)
		}
	}
	return fieldsText(a.Args)
}

var patchHead = regexp.MustCompile(`(?m)^\*\*\* ((?:Add|Update|Delete) File: .+)$`)

// patched names the files a patch is about.
func patched(args json.RawMessage) string {
	var a struct{ Input string }
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	var files []string
	for _, m := range patchHead.FindAllStringSubmatch(a.Input, -1) {
		files = append(files, m[1])
	}
	return strings.Join(files, ", ")
}

type field struct {
	name  string
	value any
}

// fieldsOf gives the arguments in the order they were written.
func fieldsOf(args json.RawMessage) []field {
	d := json.NewDecoder(bytes.NewReader(args))
	d.UseNumber()
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []field
	for d.More() {
		name, err := d.Token()
		if err != nil {
			return nil
		}
		f := field{name: name.(string)}
		if d.Decode(&f.value) != nil {
			return nil
		}
		out = append(out, f)
	}
	return out
}

func fieldsText(args json.RawMessage) string {
	all := fieldsOf(args)
	// A form is often filled in with one argument that says which field it is
	// and another with what goes into it.
	named := -1
	for i, f := range all {
		if s, ok := f.value.(string); ok && utf8.RuneCountInString(s) <= gistValue && secretName.MatchString(s) {
			named = i
			break
		}
	}
	var b strings.Builder
	for i, f := range all {
		if i > 0 {
			b.WriteString(", ")
		}
		if i == gistFields || utf8.RuneCountInString(b.String()) > gistArgs {
			fmt.Fprintf(&b, "and %d more", len(all)-i)
			break
		}
		value := ""
		switch v := f.value.(type) {
		case string:
			value = cut(noSecrets(v), gistValue)
			if named >= 0 && named != i {
				value = leftOut
			}
		case []any:
			value = fmt.Sprintf("(a list of %d)", len(v))
		case map[string]any:
			value = fmt.Sprintf("(a group of %d)", len(v))
		default: // a number, a truth value or null
			value = cut(fmt.Sprint(v), gistValue)
			if v == nil {
				value = "null"
			}
		}
		if secretName.MatchString(f.name) {
			value = leftOut
		}
		b.WriteString(cut(oneLine(f.name), gistValue/2) + ": " + value)
	}
	return b.String()
}

const (
	secretWords = `(?:passw|passphrase|passcode|secret|token|credential|authori[sz]ation|cookie|(?:api|access|private)[-_ ]?key|密码|口令|密钥)` // i18n: 认出密码一类的字
	secretValue = `(?:"[^"]*"?|'[^']*'?|[^\s"'&;,]+)`
)

var (
	secretName = regexp.MustCompile(`(?i)` + secretWords)
	// secrets are the ways a password or a key is written in the middle of a
	// text, and what is put in its place.
	secrets = []struct {
		is *regexp.Regexp
		as string
	}{
		{regexp.MustCompile(`(?s)-----BEGIN .*`), leftOut},
		{regexp.MustCompile(`://[^/\s@]+@`), "://" + leftOut + "@"},
		{regexp.MustCompile(`(?i)([\w-]*` + secretWords + `[\w-]*["']?\s*(?:[:=：是为]\s*))(?:(?:bearer|basic)\s+)?` + secretValue), "${1}" + leftOut}, // i18n: 冒号和「是」后面跟着密码
		{regexp.MustCompile(`(?i)(--?[\w-]*` + secretWords + `[\w-]*\s+)` + secretValue), "${1}" + leftOut},
		{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[\w.+/=~-]{8,}`), "${1} " + leftOut},
		{regexp.MustCompile(`(\s(?:-u|--user)[ =]?["']?)[^\s:"']+:[^\s"']+`), "${1}" + leftOut},
		{regexp.MustCompile(`\b(?:(?:sk|pk|rk)[-_][\w-]{16,}|gh[pousr]_\w{16,}|github_pat_\w+|xox[a-z]-[\w-]+|AKIA[0-9A-Z]{12,}|AIza[\w-]{20,}|eyJ[\w-]+\.[\w.-]+)`), leftOut},
	}
)

// noSecrets gives a text on one line without what looks like a password or a
// key. It is made shorter by the caller, who must not cut before: half a key
// is not known for one.
func noSecrets(s string) string {
	const most = 4000 // characters looked at, far more than is ever shown
	s = oneLine(cut(s, most))
	for _, x := range secrets {
		s = x.is.ReplaceAllString(s, x.as)
	}
	return s
}
