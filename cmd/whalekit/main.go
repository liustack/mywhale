// The commands for whales. The program is called mywhale where they run it, in
// Contents/Helpers of the application, which puts that folder first on the PATH of
// dsh. What belongs here and what is a tool is in docs/internals/decisions.md.
//
// A command writes only into the working folder of its whale, uses no network,
// never waits for input, and has nothing of the interface in it, so that it starts
// at once.
package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/liustack/mywhale/page/build"
	"github.com/liustack/mywhale/whale/workdir"
)

// version is set by release/release.sh.
var version = "dev"

// How a command ends. A program of Go that crashes ends with 2 as well, so 2 says
// nothing of the work. 11 is kept for what is not decided yet and 12 for what could
// not be looked at. 1, 126, 127 and from 128 on are taken by shells and dsh.
const (
	done    = 0
	misused = 2
	wrong   = 10
)

//go:embed guide.txt
var guide string

// command is one of the commands. run gives what to print.
type command struct {
	name  string // with the words before it
	args  string
	about string
	count int // of args
	run   func(args []string) (said string, code int)
}

func commands() []command {
	return []command{
		{"guide", "", "What there is and when to use it.", 0, func([]string) (string, int) { return guide, done }},
		{"page guide", "", "How to make a web page for the user: the libraries that come along, examples, what goes wrong most.", 0,
			func([]string) (string, int) { return build.Guide(), done }},
		{"page build", "<page.html> <finished.html>", "Puts a page and everything it uses into one .html file, which has to be in your working folder. A finished.html that is there is replaced. Nothing is written when anything is missing.\nExample: mywhale page build globe.html out/globe.html", 2, pageBuild},
	}
}

func pageBuild(args []string) (string, int) {
	cwd, err := os.Getwd()
	if err != nil {
		return "The folder this runs in is gone. Change into your working folder and run it again.\n", wrong
	}
	own, err := workdir.Find(os.Getenv(workdir.Env), cwd)
	if err != nil {
		return "Not built, nothing was written. This does not run in your working folder, so it is not known where it may write. Change into that folder and run it again.\n", wrong
	}
	said, ok := build.File(args[0], args[1], own)
	if !ok {
		return said, wrong
	}
	return said, done
}

func main() {
	said, code := run(os.Args[1:])
	os.Stdout.Write(plain(said))
	os.Exit(code)
}

func run(args []string) (said string, code int) {
	asks := func(a string) bool { return a == "--help" || a == "-h" || a == "help" }
	switch {
	case len(args) == 0:
		return usage(""), misused
	case len(args) == 1 && asks(args[0]):
		return usage(""), done
	case len(args) == 1 && args[0] == "--version":
		return "mywhale " + version + "\n", done
	}
	for _, c := range commands() {
		words := strings.Fields(c.name)
		if len(args) < len(words) || strings.Join(args[:len(words)], " ") != c.name {
			continue
		}
		rest := args[len(words):]
		for _, a := range rest {
			if asks(a) {
				return c.help(), done
			}
			if strings.HasPrefix(a, "-") {
				return fmt.Sprintf("There is no option %s.\n%s", a, c.help()), misused
			}
		}
		if len(rest) != c.count {
			return fmt.Sprintf("This takes %d arguments, not %d.\n%s", c.count, len(rest), c.help()), misused
		}
		return c.run(rest)
	}
	if of := usage(args[0]); of != "" {
		if len(args) == 1 || len(args) == 2 && asks(args[1]) {
			return of, map[bool]int{true: done, false: misused}[len(args) == 2]
		}
	}
	return fmt.Sprintf("There is no command %q.\n%s", strings.Join(args, " "), usage("")), misused
}

func (c command) help() string {
	return strings.TrimSpace("mywhale "+c.name+" "+c.args) + "\n" + c.about + "\n"
}

// usage lists the commands, or those that begin with a word, "" when there are
// none.
func usage(group string) string {
	var b strings.Builder
	for _, c := range commands() {
		if group == "" || strings.HasPrefix(c.name, group+" ") {
			first, _, _ := strings.Cut(c.about, "\n")
			fmt.Fprintf(&b, "%s\n    %s\n", strings.TrimSpace("mywhale "+c.name+" "+c.args), first)
		}
	}
	return b.String()
}

// taken are words by which dsh takes a command for one its sandbox kept from
// something. It then asks the user to let the whale do more. We never print them,
// wherever they come from, be it the name of a file.
var taken = regexp.MustCompile(`(?i)permission denied|read-only file system`)

func plain(said string) []byte {
	return bytes.TrimLeft(taken.ReplaceAll([]byte(said), []byte("not possible here")), "\n")
}
