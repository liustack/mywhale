package approval_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/liustack/mywhale/approval"
)

// lossOf reads a command the way an approval of it does. It is only read, none
// of these is ever run.
func lossOf(t *testing.T, command string) approval.Loss {
	t.Helper()
	args, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	return approval.LossOf("bash", args)
}

// say writes a loss on one line: kind target target; kind; +.
func say(l approval.Loss) string {
	var parts []string
	for _, x := range l.Things {
		parts = append(parts, strings.TrimSpace(string(x.Kind)+" "+strings.Join(x.Targets, " ")))
	}
	if l.More {
		parts = append(parts, "+")
	}
	return strings.Join(parts, "; ")
}

// Every sort of command has ones that take something away for good, and ones
// that look like it and do not, or of which it cannot be told. Those are "".
func TestWhatACommandTakesAway(t *testing.T) {
	for name, cases := range map[string][][2]string{
		"rm": {
			{`rm notes.md`, "files notes.md"},
			{`rm -rf build`, "files build"},
			{`rm -r -f -- -odd build/ dist`, "files -odd build/ dist"},
			{`rm build -rf`, "files build"},
			{`rm 'a b' "c d" e\ f ~/x *.log {a,b}.txt`, "files a b c d e f ~/x *.log {a,b}.txt"},
			{`/bin/rm x`, "files x"},
			{`\rm x`, "files x"},
			{`"rm" x`, "files x"},
			{`FOO=1 rm x`, "files x"},
			{`rm x 2>/dev/null`, "files x"},
			{`rm --help`, ""},
			{`rm`, ""},
			{`echo rm -rf build`, ""},
			{`echo "rm -rf build"`, ""},
			{`# rm -rf build`, ""},
			{`grep -rn 'rm -rf' .`, ""},
			{`rmx build`, ""},
			{`npm run rm`, ""},
		},
		"rmdir and unlink": {
			{`rmdir old`, "files old"},
			{`rmdir -p a/b`, "files a/b"},
			{`unlink link`, "files link"},
			{`mkdir old`, ""},
			{`ln -s a link`, ""},
		},
		"find": {
			{`find . -name '*.log' -delete`, "found ."},
			{`find .cache/build -mtime +30 -delete`, "found .cache/build"},
			{`find a b -type f -delete`, "found a b"},
			{`find -L a -delete`, "found a"},
			{`find -name x -delete`, "found ."},
			{`find a \( -name x -o -name y \) -delete`, "found a"},
			{`find a -name "$P" -delete`, "found a"},
			{`find a -type d -name node_modules -exec rm -rf {} +`, "found a"},
			{`find a -name '*.tmp' -exec rm {} \;`, "found a"},
			{`find a -name '*.tmp' -exec rm {} ';' -print`, "found a"},
			{`find a -execdir sudo rm -f -- {} +`, "found a"},
			{`find a -name x -exec rm -rf build \;`, "files build"},
			{`find . -name '*.log'`, ""},
			{`find . -name '*.log' -exec cat {} \;`, ""},
			{`find . -exec grep -l delete {} +`, ""},
			{`find "$DIR" -delete`, ""},
			{`find a "$DIR" -delete`, "found a; +"},
		},
		"git clean": {
			{`git clean -fdx`, "untracked"},
			{`git clean -d --force`, "untracked"},
			{`git clean -fd -e keep build docs`, "untracked build docs"},
			{`git -C ../site -c a.b=c clean -f`, "untracked"},
			{`git clean -nfd`, ""},
			{`git clean -fd --dry-run`, ""},
			{`git clean -d`, ""},
			{`git clean -fd "$DIR"`, ""},
		},
		"git reset": {
			{`git reset --hard`, "changes"},
			{`git reset --hard origin/main`, "changes"},
			{`git reset --hard "$REF"`, "changes"},
			{`git reset`, ""},
			{`git reset --soft HEAD~1`, ""},
			{`git reset -- a.md`, ""},
		},
		"git checkout": {
			{`git checkout -- a.md b.md`, "changes a.md b.md"},
			{`git checkout HEAD~1 -- a.md`, "changes a.md"},
			{`git checkout "$REF" -- a.md`, "changes a.md"},
			{`git checkout .`, "changes ."},
			{`git checkout ./docs`, "changes ./docs"},
			{`git checkout HEAD a.md`, "changes"},
			{`git checkout -f main`, "changes"},
			{`git switch --discard-changes main`, "changes"},
			{`git checkout main`, ""},
			{`git checkout a.md`, ""}, // a branch may be called that
			{`git checkout -b new main`, ""},
			{`git checkout "$X"`, ""},
			{`git checkout "$X" a.md`, ""},
			{`git checkout --`, ""},
			{`git checkout -- "$X"`, ""},
			{`git switch main`, ""},
		},
		"git restore": {
			{`git restore a.md`, "changes a.md"},
			{`git restore .`, "changes ."},
			{`git restore -s HEAD~2 a.md`, "changes a.md"},
			{`git restore --staged --worktree a.md`, "changes a.md"},
			{`git restore -SW a.md`, "changes a.md"},
			{`git restore --staged a.md`, ""},
			{`git restore -S .`, ""},
		},
		"git rm and stash": {
			{`git rm -rf old`, "files old"},
			{`git stash drop`, "stash"},
			{`git stash drop stash@{1}`, "stash"},
			{`git stash clear`, "stash"},
			{`git rm old`, ""},
			{`git rm -f --cached old`, ""},
			{`git stash`, ""},
			{`git stash pop`, ""},
		},
		"git branch": {
			{`git branch -D old older`, "branch old older"},
			{`git branch --delete --force old`, "branch old"},
			{`git branch -df old`, "branch old"},
			{`git branch -d old`, ""}, // refuses what is not merged
			{`git branch -f old HEAD`, ""},
			{`git branch`, ""},
		},
		"git push": {
			{`git push --force`, "remote"},
			{`git push -f origin main`, "remote main"},
			{`git push -uf origin HEAD:refs/heads/main`, "remote main"},
			{`git push --force-with-lease=main:abc origin main`, "remote main"},
			{`git push origin +main dev`, "remote main"},
			{`git push origin --delete old`, "remote_branch old"},
			{`git push origin :old`, "remote_branch old"},
			{`git push`, ""},
			{`git push -u origin main`, ""},
			{`git push origin a:b`, ""},
			{`git push -nf origin main`, ""},
			{`git push -f origin "$BRANCH"`, ""},
		},
		"truncate, shred and dd": {
			{`truncate -s 0 app.log`, "content app.log"},
			{`truncate --size=0 a b`, "content a b"},
			{`truncate -s -1K a`, "content a"},
			{`shred -n 3 key`, "content key"},
			{`shred -zu key`, "files key"},
			{`dd if=/dev/zero of=disk.img bs=1m`, "content disk.img"},
			{`dd if=a of=/dev/disk4`, "content /dev/disk4"},
			{`truncate -s 10G disk.img`, ""}, // makes it larger as well as smaller
			{`truncate -s +1K a`, ""},
			{`truncate -s "$N" a`, ""},
			{`dd if=a of=/dev/null`, ""},
			{`dd if=a`, ""},
			{`dd of="$X"`, ""},
		},
		"wrapped": {
			{`sudo rm -rf /opt/x`, "files /opt/x"},
			{`sudo -n -u admin X=1 rm x`, "files x"},
			{`sudo --user=admin rm x`, "files x"},
			{`env -i A=b rm x`, "files x"},
			{`env -u A rm x`, "files x"},
			{`command rm x`, "files x"},
			{`exec rm x`, "files x"},
			{`nohup rm x &`, "files x"},
			{`time rm x`, "files x"},
			{`nice -n 10 rm x`, "files x"},
			{`timeout -k 5 30s rm x`, "files x"},
			{`sh -c 'rm -rf build'`, "files build"},
			{`bash -lc "cd a && rm -rf build"`, "files build"},
			{`bash -euo pipefail -c 'rm x'`, "files x"},
			{`sudo sh -c 'env A=b rm x'`, "files x"},
			{`sudo ls`, ""},
			{`command -v rm`, ""},
			{`sh clean.sh`, ""},
			{`sh -c "$SCRIPT"`, ""},
			{`sh -c 'rm "$1"' _ x`, ""},
			{`env`, ""},
			{`sudo`, ""},
			{`timeout 5`, ""},
		},
		"xargs": {
			{`find . -name '*.log' | xargs rm`, "files"},
			{`find . -name '*.log' -print0 | xargs -0 rm -f`, "files"},
			{`ls | xargs -n 1 -P4 rm -rf`, "files"},
			{`ls | xargs -I{} rm -rf {}/build`, "files"},
			{`ls | xargs -I % sh -c 'rm %'`, ""},
			{`git branch --merged | xargs git branch -D`, "branch"},
			{`git ls-files -m | xargs git checkout --`, "changes"},
			{`ls | xargs rm -rf build`, "files build; +"},
			{`ls | xargs cat`, ""},
			{`ls | xargs`, ""},
		},
		"put together": {
			{`npm run build && rm -rf tmp`, "files tmp"},
			{`cd a; rm x; rm y x`, "files x y"},
			{`test -d a || rm a`, "files a"},
			{`git reset --hard && git clean -fd`, "changes; untracked"},
			{`(cd a && rm x)`, "files x"},
			{`{ rm x; }`, "files x"},
			{`if true; then rm x; fi`, "files x"},
			{`for d in a b; do rm x; done`, "files x"},
			{`echo "$(rm x)"`, "files x"},
			{"rm x \\\n  y", "files x y"},
			{"ls\nrm x\n", "files x"},
			{`cat <<'E' | wc` + "\nrm -rf build\nE\n", ""},
		},
		"not to be told": {
			{`rm -rf "$DIR"`, ""},
			{`rm -rf $DIR/build`, ""},
			{`rm -rf "$(cat list)"`, ""},
			{`rm $'a\tb'`, ""},
			{`for f in *.log; do rm "$f"; done`, ""},
			{`$RM x`, ""},
			{`rm -rf build "$DIR"`, "files build; +"},
			{`rm -rf build && rm -rf "$DIR"`, "files build; +"},
			{`rm -rf "$DIR" && rm -rf build`, "files build; +"},
			{`rm -rf 'build`, ""},
			{`rm -rf build &&`, ""},
			{``, ""},
		},
		"not on the list": {
			{`mv a b`, ""},
			{`cp a b`, ""},
			{`echo hi > a`, ""},
			{`: > a`, ""},
			{`sed -i '' s/a/b/ x`, ""},
			{`python3 -c 'import shutil; shutil.rmtree("x")'`, ""},
			{`ssh host 'rm -rf x'`, ""},
			{`rsync -a --delete a/ b/`, ""},
			{`trash x`, ""},
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, c := range cases {
				if got := say(lossOf(t, c[0])); got != c[1] {
					t.Errorf("%s\n got %q\nwant %q", c[0], got, c[1])
				}
			}
		})
	}
}

// A file deleted with a tool is lost in the same way.
func TestWhatAPatchTakesAway(t *testing.T) {
	patch := "*** Begin Patch\n*** Add File: new.md\n+*** Delete File: words.md\n*** Delete File: old.md\n*** Delete File: a b.md\n*** End Patch\n"
	args, err := json.Marshal(map[string]string{"input": patch})
	if err != nil {
		t.Fatal(err)
	}
	want := approval.Loss{Things: []approval.Lost{{Kind: approval.LostFiles, Targets: []string{"old.md", "a b.md"}}}}
	if got := approval.LossOf("apply_patch", args); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestNoLossIsClaimedOfOtherCalls(t *testing.T) {
	for tool, args := range map[string]string{
		"write": `{"file_path":"rm","content":"rm -rf build"}`, "mcp__shell__bash": `{"command":"rm x"}`, "bash": `["rm x"]`,
		"apply_patch": `{"input":"*** Begin Patch\n*** Update File: a\n-*** Delete File: b\n*** End Patch\n"}`,
	} {
		if got := approval.LossOf(tool, json.RawMessage(args)); !got.None() || got.More {
			t.Errorf("%s %s: %+v", tool, args, got)
		}
	}
	if got := approval.LossOf("bash", nil); !got.None() {
		t.Errorf("without arguments: %+v", got)
	}
}
