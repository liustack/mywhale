package connector

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/liustack/mywhale/tools/toolname"
)

// Transport is how a server is reached.
type Transport string

const (
	Stdio Transport = "stdio" // a program on this computer
	HTTP  Transport = "http"  // streamable HTTP
	// Own is a server inside this application, see Config.Own. Only a Builtin
	// has it, and goes by its key there.
	Own Transport = "own"
)

// Dir in an argument stands for a folder of the connector's own, one for each
// whale.
const Dir = "{dir}"

// Value is an environment variable of a program, or a header of a request.
type Value struct {
	Name string
	// Value of a secret is empty when it comes from the store. Empty on the
	// way in, it means the one already there.
	Value  string
	Secret bool
}

// Definition says how to reach a server.
type Definition struct {
	// Name is part of what the model calls the tools by, in lower case
	// letters, digits and hyphens.
	Name  string
	Title string // for the user, in any language

	Transport Transport
	Command   string // Stdio. Found on the PATH, or a full path
	Args      []string
	URL       string // HTTP

	Values []Value
}

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	envPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	headerPattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
)

func (d Definition) clean() Definition {
	d.Name = strings.TrimSpace(d.Name)
	d.Title = strings.Join(strings.Fields(d.Title), " ")
	d.Command = strings.TrimSpace(d.Command)
	d.URL = strings.TrimSpace(d.URL)
	d.Args, d.Values = slices.Clone(d.Args), slices.Clone(d.Values)
	return d
}

// Check tells whether the definition can be used, without trying it.
func (d Definition) Check() error {
	d = d.clean()
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrDefinition, fmt.Sprintf(format, args...))
	}
	if len(d.Name) > 32 || !namePattern.MatchString(d.Name) || toolname.Reserved(d.Name) {
		return bad("name %q must be lower case letters, digits and single hyphens, at most 32, and not one of ours", d.Name)
	}
	if d.Title == "" {
		return bad("no title")
	}
	// Whoever writes ${NAME} counts on something being put in its place, and
	// nothing is.
	open := append([]string{d.Command, d.URL}, d.Args...)
	for _, v := range d.Values {
		if !v.Secret {
			open = append(open, v.Value)
		}
	}
	for _, s := range open {
		if strings.Contains(s, "${") {
			return bad("%q holds ${", s)
		}
		if strings.ContainsRune(s, 0) {
			return bad("%q holds a zero byte", s)
		}
	}
	switch d.Transport {
	case Stdio:
		if d.Command == "" || d.URL != "" {
			return bad("a program needs a command and no address")
		}
		for _, a := range d.Args {
			if flag, _, _ := strings.Cut(a, "="); strings.HasPrefix(flag, "-") && secretName(flag) {
				return fmt.Errorf("%w: argument %s", ErrPlainSecret, flag)
			}
		}
	case HTTP:
		if d.Command != "" || len(d.Args) > 0 {
			return bad("an address takes no command")
		}
		if err := d.checkURL(); err != nil {
			return err
		}
	case Own:
		if d.Command != "" || len(d.Args) > 0 || d.URL != "" || len(d.Values) > 0 {
			return bad("one of ours takes nothing")
		}
	default:
		return bad("unknown transport %q", d.Transport)
	}
	return d.checkValues()
}

func (d Definition) checkURL() error {
	u, err := url.Parse(d.URL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("%w: %q is no web address", ErrDefinition, d.URL)
	}
	if u.User != nil {
		return fmt.Errorf("%w: the address has a user name in it", ErrPlainSecret)
	}
	for name := range u.Query() {
		if secretName(name) {
			return fmt.Errorf("%w: %s in the address", ErrPlainSecret, name)
		}
	}
	if u.Scheme == "http" && !loopback(u.Hostname()) && slices.ContainsFunc(d.Values, func(v Value) bool { return v.Secret }) {
		return ErrInsecure
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func (d Definition) checkValues() error {
	seen := map[string]bool{}
	for _, v := range d.Values {
		pattern, key := envPattern, v.Name
		if d.Transport == HTTP {
			pattern, key = headerPattern, strings.ToLower(v.Name)
			if strings.ContainsAny(v.Value, "\r\n") {
				return fmt.Errorf("%w: header %s has more than one line", ErrDefinition, v.Name)
			}
		}
		switch {
		case !pattern.MatchString(v.Name):
			return fmt.Errorf("%w: %q cannot be the name of a value", ErrDefinition, v.Name)
		case seen[key]:
			return fmt.Errorf("%w: %s is there twice", ErrDefinition, v.Name)
		case strings.ContainsRune(v.Value, 0):
			return fmt.Errorf("%w: %s holds a zero byte", ErrDefinition, v.Name)
		case !v.Secret && secretName(v.Name):
			return fmt.Errorf("%w: %s", ErrPlainSecret, v.Name)
		}
		seen[key] = true
	}
	return nil
}

// secretName says whether a name is that of a secret, going by its last word:
// API_KEY and apiKey are, token-limit is not.
func secretName(name string) bool {
	var b strings.Builder
	var last rune
	for _, r := range name {
		if unicode.IsUpper(r) && unicode.IsLower(last) || !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			b.WriteByte(' ')
		}
		b.WriteRune(unicode.ToLower(r))
		last = r
	}
	words := strings.FieldsFunc(b.String(), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return false
	}
	switch words[len(words)-1] {
	case "key", "apikey", "token", "secret", "password", "passwd", "authorization", "cookie":
		return true
	}
	return false
}
