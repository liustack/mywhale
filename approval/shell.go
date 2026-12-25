package approval

import (
	"bytes"
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Which commands take something away for good is a list of the common ones, in
// the forms that are certain. A command on it counts also when its target is in
// a variable, then what it hits is not known but that it does is. What is not on
// the list or cannot be parsed is not known, and the approval of it looks like
// any other. The list and the reasons are in docs/internals/architecture.md.

// word is one argument with its quotes gone. The parts that are not written in
// the command are one of the marks below, so that what is written around them
// can still be read: of="$DISK" is an output, whichever it is.
type word string

// Two characters that no text has: Unicode keeps them for use inside a program.
const (
	unknown word = "\uFDD0" // only known once the command runs
	before  word = "\uFDD1" // given by a step before it, by way of xargs or find
)

// told says that all of a word is written in the command.
func (w word) told() bool { return !strings.ContainsAny(string(w), string(unknown+before)) }

// cut is strings.CutPrefix.
func (w word) cut(prefix string) (word, bool) {
	rest, ok := strings.CutPrefix(string(w), prefix)
	return word(rest), ok
}

// lossOfCommand reads a command as bash would. It runs nothing.
func lossOfCommand(command string) Loss {
	var l Loss
	l.script(command)
	return l
}

// script adds what any of the commands in a script takes away, wherever in it
// they are.
func (l *Loss) script(src string) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	if err != nil {
		return
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			words := make([]word, len(call.Args))
			for i, a := range call.Args {
				words[i] = read(a.Parts)
			}
			l.command(words)
		}
		return true
	})
}

// command adds what one command takes away, or the one it runs.
func (l *Loss) command(words []word) {
	if len(words) == 0 || !words[0].told() {
		return
	}
	name, args := path.Base(string(words[0])), words[1:]
	switch name {
	case "sudo":
		_, rest, _ := options(args, "-u --user -g --group -h --host -p --prompt -C --close-from -D --chdir -R --chroot -T --command-timeout -U --other-user -r --role -t --type", true)
		l.command(assigned(rest))
	case "env":
		if o, rest, _ := options(args, "-u --unset -C --chdir -P -S --split-string", true); !o.any("-S", "--split-string") {
			l.command(assigned(rest))
		}
	case "command":
		if o, rest, _ := options(args, "", true); !o.any("-v", "-V") {
			l.command(rest)
		}
	case "exec":
		_, rest, _ := options(args, "-a", true)
		l.command(rest)
	case "nohup":
		_, rest, _ := options(args, "", true)
		l.command(rest)
	case "time":
		_, rest, _ := options(args, "-f --format -o --output", true)
		l.command(rest)
	case "nice":
		_, rest, _ := options(args, "-n --adjustment", true)
		l.command(rest)
	case "timeout":
		if _, rest, _ := options(args, "-k --kill-after -s --signal", true); len(rest) > 1 {
			l.command(rest[1:]) // after for how long
		}
	case "sh", "bash", "zsh", "dash", "ksh":
		if o, rest, _ := options(args, "-o -O --rcfile --init-file", true); o.any("-c") && len(rest) > 0 {
			l.script(string(rest[0])) // the marks in it are words of it, or part of one
		}
	case "xargs":
		l.xargs(args)
	case "find":
		l.find(args)
	case "git":
		l.git(args)
	case "rm", "rmdir", "unlink":
		if o, rest, _ := options(args, "", false); !o.any("--help", "--version") {
			l.add(LostFiles, rest, false)
		}
	case "shred":
		o, rest, _ := options(args, "-n --iterations -s --size --random-source", false)
		if o.any("--help", "--version") {
			return
		}
		kind := LostContent
		if o.any("-u", "--remove") {
			kind = LostFiles
		}
		l.add(kind, rest, false)
	case "truncate":
		// To any other size it may as well make a file larger.
		o, rest, _ := options(args, "-s --size -r --reference", false)
		if size := o["-s"] + o["--size"]; !o.any("--help", "--version") && size != "" && (strings.Trim(size, "0") == "" || size[0] == '-') {
			l.add(LostContent, rest, false)
		}
	case "dd":
		var out []word
		for _, w := range args {
			if to, ok := w.cut("of="); ok && !slices.Contains([]word{"/dev/null", "/dev/stdout", "/dev/stderr"}, to) {
				out = append(out, to)
			}
		}
		l.add(LostContent, out, false)
	}
}

// xargs runs a command on what it is given by the step before.
func (l *Loss) xargs(args []word) {
	o, rest, _ := options(args, "-n --max-args -P --max-procs -L --max-lines -s --max-chars -I -J -R -S -E -d --delimiter -a --arg-file --process-slot-var", true)
	if len(rest) == 0 {
		return
	}
	if mark := o["-I"] + o["-J"]; mark != "" {
		l.command(marked(rest, mark))
		return
	}
	l.command(append(slices.Clone(rest), before))
}

// find deletes what it comes upon itself, or has another command do it.
func (l *Loss) find(args []word) {
	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && strings.Trim(string(args[0][1:]), "HLPEXdsx") == "" {
		args = args[1:]
	}
	in := slices.IndexFunc(args, func(w word) bool { return w != "" && strings.Contains("-(!", string(w[:1])) })
	if in < 0 {
		return
	}
	roots, tests := args[:in], args[in:]
	if in == 0 {
		roots = []word{"."}
	}
	for i := 0; i < len(tests); i++ {
		switch tests[i] {
		case "-delete":
			l.add(LostFound, roots, false)
		case "-exec", "-execdir", "-ok", "-okdir":
			from := i + 1
			for i++; i < len(tests) && tests[i] != ";" && (tests[i] != "+" || tests[i-1] != "{}"); i++ {
			}
			var does Loss
			does.command(marked(tests[from:i], "{}"))
			for _, x := range does.Things {
				if x.Kind == LostFiles && x.Targets == nil && !x.Unseen {
					l.add(LostFound, roots, false)
				} else {
					l.merge(x)
				}
			}
			l.More = l.More || does.More
		}
	}
}

func (l *Loss) git(args []word) {
	_, rest, _ := options(args, "-C -c --git-dir --work-tree --namespace --config-env", true)
	if len(rest) == 0 {
		return
	}
	args = rest[1:]
	if o, _, _ := options(args, "", false); o.any("--help") {
		return
	}
	switch rest[0] {
	case "clean":
		if o, in, _ := options(args, "-e --exclude", false); o.any("-f", "--force") && !o.any("-n", "--dry-run") {
			l.add(LostUntracked, in, len(in) == 0)
		}
	case "reset":
		if o, _, _ := options(args, "", false); o.any("--hard") {
			l.add(LostChanges, nil, true)
		}
	case "switch":
		if o, _, _ := options(args, "-c -C --create --force-create --orphan --conflict", false); o.any("-f", "--force", "--discard-changes") {
			l.add(LostChanges, nil, true)
		}
	case "checkout":
		l.checkout(args)
	case "restore":
		o, paths, _ := options(args, "-s --source --conflict --pathspec-from-file", false)
		if o.any("-p", "--patch") || o.any("-S", "--staged") && !o.any("-W", "--worktree") {
			return
		}
		l.add(LostChanges, listed(o, paths), false)
	case "rm": // without -f it refuses what git has no copy of
		if o, paths, _ := options(args, "--pathspec-from-file", false); o.any("-f", "--force") && !o.any("--cached", "-n", "--dry-run") {
			l.add(LostFiles, listed(o, paths), false)
		}
	case "stash":
		if len(args) > 0 && (args[0] == "drop" || args[0] == "clear") {
			l.add(LostStash, nil, true)
		}
	case "branch":
		if o, names, _ := options(args, "", false); o.any("-D") || o.any("-d", "--delete") && o.any("-f", "--force") {
			l.add(LostBranch, names, false)
		}
	case "push":
		l.push(args)
	}
}

// checkout drops changes when it is given files. A single name may be a branch
// as well as a file, and git tells them apart by looking, so that one is not
// known.
func (l *Loss) checkout(args []word) {
	o, rest, paths := options(args, "-b -B --orphan --conflict --pathspec-from-file", false)
	switch {
	case o.any("-p", "--patch"):
	case o.any("-f", "--force"):
		l.add(LostChanges, nil, true)
	case paths >= 0:
		l.add(LostChanges, rest[paths:], false)
	case o.any("-b", "-B", "--orphan", "-t", "--track", "--detach"):
	case o.any("--pathspec-from-file"):
		l.add(LostChanges, []word{unknown}, false)
	case len(rest) > 1: // the first may be the commit to take them from
		l.add(LostChanges, nil, true)
	case len(rest) == 1 && (rest[0] == "." || strings.HasPrefix(string(rest[0]), "./") || strings.HasPrefix(string(rest[0]), "../")):
		l.add(LostChanges, rest, false)
	}
}

func (l *Loss) push(args []word) {
	o, rest, _ := options(args, "-o --push-option --repo --receive-pack --exec", false)
	if o.any("-n", "--dry-run") {
		return
	}
	force := o.any("-f", "--force", "--force-with-lease")
	if len(rest) < 2 { // the first is where to
		if force {
			l.add(LostRemote, nil, true)
		}
		return
	}
	if o.any("-d", "--delete") {
		l.add(LostRemoteBranch, rest[1:], false)
		return
	}
	for _, ref := range rest[1:] {
		name, plus := ref.cut("+")
		from, to, split := strings.Cut(string(name), ":")
		if !split {
			to = from
		}
		to = strings.TrimPrefix(to, "refs/heads/")
		switch {
		case split && from == "" && to != "":
			l.add(LostRemoteBranch, []word{word(to)}, false)
		case force || plus:
			l.add(LostRemote, []word{word(to)}, false)
		}
	}
}

// listed adds the files that git reads from a list, if it is told to.
func listed(o given, paths []word) []word {
	if o.any("--pathspec-from-file") {
		return append(paths, unknown)
	}
	return paths
}

// given are the options of a command, each with its value if it takes one. A
// value that is not told is empty.
type given map[string]string

func (g given) any(names ...string) bool {
	return slices.ContainsFunc(names, func(n string) bool { _, ok := g[n]; return ok })
}

// options takes the options out of args. valued are those that take a value.
// With first it ends at the first word that is none, as the command to run
// begins there. dashes is where in rest the words after "--" begin, or -1.
func options(args []word, valued string, first bool) (o given, rest []word, dashes int) {
	o, dashes = given{}, -1
	takes := strings.Fields(valued)
	for i := 0; i < len(args); i++ {
		w := args[i]
		value := func(w word) string {
			if !w.told() {
				return ""
			}
			return string(w)
		}
		next := func() string { // the next word
			if i++; i < len(args) {
				return value(args[i])
			}
			return ""
		}
		switch name, has, eq := strings.Cut(string(w), "="); {
		case len(w) < 2 || w[0] != '-' || !word(name).told() && w[1] == '-':
			if first {
				return o, args[i:], dashes
			}
			rest = append(rest, w)
		case w == "--":
			dashes = len(rest)
			return o, append(rest, args[i+1:]...), dashes
		case w[1] == '-':
			if o[name] = value(word(has)); !eq && slices.Contains(takes, name) {
				o[name] = next()
			}
		default: // -abc is -a -b -c, up to one that takes the rest as its value
			for j := 1; j < len(w); j++ {
				name := string("-" + w[j:j+1])
				if o[name] = ""; !slices.Contains(takes, name) {
					continue
				}
				if o[name] = value(w[j+1:]); j+1 == len(w) {
					o[name] = next()
				}
				break
			}
		}
	}
	return o, rest, dashes
}

// assigned leaves out the variables set in front of a command.
func assigned(words []word) []word {
	for len(words) > 0 && strings.Contains(string(words[0]), "=") {
		words = words[1:]
	}
	return words
}

// marked puts what the step before gives in the place of mark.
func marked(words []word, mark string) []word {
	out := slices.Clone(words)
	for i, w := range out {
		out[i] = word(strings.ReplaceAll(string(w), mark, string(before)))
	}
	return out
}

// read is what a word stands for once its quotes are gone. Patterns stay as
// they are written.
func read(parts []syntax.WordPart) word {
	var b strings.Builder
	for _, p := range parts {
		switch p := p.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, ""))
		case *syntax.SglQuoted:
			if p.Dollar && strings.Contains(p.Value, `\`) {
				b.WriteString(string(unknown))
			} else {
				b.WriteString(p.Value)
			}
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				if lit, ok := q.(*syntax.Lit); ok {
					b.WriteString(unescape(lit.Value, "$`\"\\\n"))
				} else {
					b.WriteString(string(unknown))
				}
			}
		case *syntax.ExtGlob:
			var src bytes.Buffer
			if syntax.NewPrinter().Print(&src, p) != nil {
				src.WriteString(string(unknown))
			}
			b.Write(src.Bytes())
		default:
			b.WriteString(string(unknown))
		}
	}
	return word(b.String())
}

// unescape drops the backslashes in front of the characters in only, or of any
// when that is empty.
func unescape(s, only string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (only == "" || strings.IndexByte(only, s[i+1]) >= 0) {
			if i++; s[i] == '\n' {
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
