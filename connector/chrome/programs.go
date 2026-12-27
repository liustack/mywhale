package chrome

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/connector"
)

// Installed is where the browsers a whale can use are, the first there is wins.
// Both are built from the same source and take the same orders.
var Installed = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
}

// Desktop is the desktop application of DeepSeek Harness, which has a Node.js in it
// for those who have no other.
const Desktop = "/Applications/DeepSeek Harness.app/Contents/MacOS/DeepSeek Harness"

// leastNode is what Playwright asks for.
const leastNode = 20

// browser finds the browser to use.
func (b *Browser) browser() (string, error) {
	for _, at := range b.cfg.Programs {
		if _, err := exec.LookPath(at); err == nil {
			return at, nil
		}
	}
	return "", errors.New(connector.NoChrome)
}

// node is a Node.js that is new enough.
type node struct {
	program string
	env     []string // what it needs besides
}

// node finds one: on the PATH first, where dsh has its own from, then in the
// desktop application.
func (b *Browser) node(ctx context.Context) (node, error) {
	var all []node
	for dir := range strings.SplitSeq(b.cfg.Getenv("PATH"), ":") {
		if !filepath.IsAbs(dir) {
			continue
		}
		if at, err := exec.LookPath(filepath.Join(dir, "node")); err == nil {
			all = append(all, node{program: at})
		}
	}
	for _, at := range b.cfg.Desktops {
		if _, err := exec.LookPath(at); err == nil {
			all = append(all, node{program: at, env: []string{"ELECTRON_RUN_AS_NODE=1"}})
		}
	}
	for _, n := range all {
		if n.major(ctx, b.env()) >= leastNode {
			return n, nil
		}
	}
	return node{}, errors.New(connector.NoNode)
}

// major asks it for its version. One that does not say is as good as none.
func (n node) major(ctx context.Context, env []string) int {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, n.program, "-p", "process.versions.node")
	cmd.Env = append(env, n.env...)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(out)), ".")
	major, err := strconv.Atoi(first)
	if err != nil {
		return 0
	}
	return major
}

// env is what the programs are started with. Only these: a key the user has in the
// environment is none of their business, and a proxy or an option for Node.js would
// change what they do.
func (b *Browser) env() []string {
	var out []string
	for _, name := range []string{"HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "PATH"} {
		if v := b.cfg.Getenv(name); v != "" {
			out = append(out, name+"="+v)
		}
	}
	return out
}

func getenv(name string) string { return os.Getenv(name) }
