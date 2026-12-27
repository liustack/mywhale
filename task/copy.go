package task

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Repo says whether a folder is the top of a git checkout. It only looks for
// .git, and runs nothing: on a Mac without the developer tools, running git
// offers to install them.
func Repo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// MakeCopy checks the last commit of the repository at repo out in dest, a
// folder that is not there yet, on a new branch: a git worktree. What is not
// committed in repo is not in the copy.
func MakeCopy(ctx context.Context, repo, dest, branch string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "worktree", "add", "-b", branch, dest, "HEAD")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("task: copy of %s: %w: %s", repo, err, strings.TrimSpace(out.String()))
	}
	return nil
}
