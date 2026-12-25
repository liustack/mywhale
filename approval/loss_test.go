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

// say writes a loss on one line: kind target target; kind; +. A kind of which
// it cannot be told what is hit has a question mark.
func say(l approval.Loss) string {
	var parts []string
	for _, x := range l.Things {
		part := strings.TrimSpace(string(x.Kind) + " " + strings.Join(x.Targets, " "))
		if x.Unseen {
			part += " ?"
		}
		parts = append(parts, part)
	}
	if l.More {
		parts = append(parts, "+")
	}
	return strings.Join(parts, "; ")
}

// Every sort of command has ones that take something away for good, and ones
// that look like it and do not, or of which it cannot be told. Those are "".
// What is certain to take something away says so, also when it cannot be told
// what: see "deletes, but not told what".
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
			{`rm -rf --help "$DIR"`, ""},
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
			{`find "$DIR" -delete`, "files ?"},
			{`find $DIRS -name x -exec rm {} +`, "files ?"},
			{`find a "$DIR" -delete`, "found a; +"},
			{`find a -exec rm "$OUT/{}" \;`, "files ?"},
			{`find a -exec sh -c 'rm -f {}' \;`, "found a"},
			{`find a -exec sh -c 'rm -f "$1"' _ {} \;`, "files ?"},
			{`find "$DIR" -name '*.log'`, ""},
			{`find "$DIR" -exec cat {} +`, ""},
			{`find . -exec "$DO" {} +`, ""},
			{`find . "$DO"`, ""},
		},
		"git clean": {
			{`git clean -fdx`, "untracked"},
			{`git clean -d --force`, "untracked"},
			{`git clean -fd -e keep build docs`, "untracked build docs"},
			{`git -C ../site -c a.b=c clean -f`, "untracked"},
			{`git clean -nfd`, ""},
			{`git clean -fd --dry-run`, ""},
			{`git clean -d`, ""},
			{`git clean -fd "$DIR"`, "untracked ?"},
			{`git clean -fd build "$DIR"`, "untracked build; +"},
			{`git -C "$REPO" clean -fd`, "untracked"},
			{`git -C"$REPO" clean -fd`, "untracked"},
			{`git --git-dir="$REPO/.git" clean -fd`, "untracked"},
			{`git clean -nd "$DIR"`, ""},
			{`git clean "$DIR"`, ""},
			{`git clean $FLAGS`, ""},
			{`git clean -fd --help`, ""},
		},
		"git reset": {
			{`git reset --hard`, "changes"},
			{`git reset --hard origin/main`, "changes"},
			{`git reset --hard "$REF"`, "changes"},
			{`git reset`, ""},
			{`git reset --soft HEAD~1`, ""},
			{`git reset -- a.md`, ""},
			{`git reset "$REF"`, ""},
			{`git reset --hard --help`, ""},
			{`git "$DO" --hard`, ""},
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
			{`git checkout "$X"`, ""}, // so may that
			{`git checkout "$X" || git checkout -b "$X"`, ""},
			{`git checkout --track "origin/$X"`, ""},
			{`git checkout "$X" a.md`, "changes"},
			{`git checkout --`, ""},
			{`git checkout -- "$X"`, "changes ?"},
			{`git checkout -- $(git diff --name-only)`, "changes ?"},
			{`git checkout "./$X"`, "changes ?"},
			{`git checkout --pathspec-from-file=list`, "changes ?"},
			{`git checkout -f "$X"`, "changes"},
			{`git switch main`, ""},
		},
		"git restore": {
			{`git restore a.md`, "changes a.md"},
			{`git restore .`, "changes ."},
			{`git restore -s HEAD~2 a.md`, "changes a.md"},
			{`git restore --staged --worktree a.md`, "changes a.md"},
			{`git restore -SW a.md`, "changes a.md"},
			{`git restore "$X"`, "changes ?"},
			{`git restore --source="$REF" a.md`, "changes a.md"},
			{`git restore --pathspec-from-file list`, "changes ?"},
			{`git restore --staged "$X"`, ""},
			{`git restore --staged a.md`, ""},
			{`git restore -S .`, ""},
		},
		"git rm and stash": {
			{`git rm -rf old`, "files old"},
			{`git stash drop`, "stash"},
			{`git stash drop stash@{1}`, "stash"},
			{`git stash clear`, "stash"},
			{`git rm -f "$OLD"`, "files ?"},
			{`git rm -f --pathspec-from-file=list`, "files ?"},
			{`git stash drop "$N"`, "stash"},
			{`git rm "$OLD"`, ""},
			{`git rm -nf "$OLD"`, ""},
			{`git rm old`, ""},
			{`git rm -f --cached old`, ""},
			{`git stash`, ""},
			{`git stash pop`, ""},
		},
		"git branch": {
			{`git branch -D old older`, "branch old older"},
			{`git branch --delete --force old`, "branch old"},
			{`git branch -df old`, "branch old"},
			{`git branch -D "$OLD"`, "branch ?"},
			{`git branch -D $(git branch --merged)`, "branch ?"},
			{`git branch -d "$OLD"`, ""},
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
			{`git push -f origin "$BRANCH"`, "remote ?"},
			{`git push -f "$REMOTE" main`, "remote main"},
			{`git push --force-with-lease="$BRANCH:$SHA" origin main`, "remote main"},
			{`git push origin "+$BRANCH"`, "remote ?"},
			{`git push origin "+HEAD:refs/heads/$BRANCH"`, "remote ?"},
			{`git push origin --delete "$BRANCH"`, "remote_branch ?"},
			{`git push origin ":$BRANCH"`, "remote_branch ?"},
			{`git push origin "$BRANCH"`, ""},
			{`git push origin "HEAD:$BRANCH"`, ""},
			{`git push -nf origin "$BRANCH"`, ""},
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
			{`truncate -s 0 "$LOG"`, "content ?"},
			{`shred "$KEY"`, "content ?"},
			{`shred -u "$KEY"`, "files ?"},
			{`dd if=/dev/zero of="$DISK"`, "content ?"},
			{`dd if="$DISK" of=/dev/null`, ""},
			{`shred --help "$KEY"`, ""},
			{`truncate -s 0 --help`, ""},
			{`truncate --size="$N" a`, ""},
			{`truncate -s"$N" a`, ""},
			{`truncate -s "$N" a`, ""},
			{`dd if=a of=/dev/null`, ""},
			{`dd if=a`, ""},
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
			{`sh -c "$DO x"`, ""},
			{`sh -c "echo '$X'"`, ""},
			{`sh -c 'rm "$1"' _ x`, "files ?"},
			{`sh -c "rm -rf $DIR"`, "files ?"},
			{`sh -c "rm -rf '$DIR'"`, "files ?"},
			{`bash -c "cd $DIR && rm -rf build"`, "files build"},
			{`sudo rm -rf "$DIR"`, "files ?"},
			{`sudo -u"$ME" rm -rf x`, "files x"},
			{`sudo --user="$ME" rm -rf x`, "files x"},
			{`env "PATH=$PATH" rm x`, "files x"},
			{`timeout "$N" rm "$X"`, "files ?"},
			{`command -v "$X"`, ""},
			{`env`, ""},
			{`sudo`, ""},
			{`timeout 5`, ""},
		},
		"xargs": {
			{`find . -name '*.log' | xargs rm`, "files"},
			{`find . -name '*.log' -print0 | xargs -0 rm -f`, "files"},
			{`ls | xargs -n 1 -P4 rm -rf`, "files"},
			{`ls | xargs -I{} rm -rf {}/build`, "files"},
			{`ls | xargs -I % sh -c 'rm %'`, "files"},
			{`ls | xargs sh -c 'rm "$@"' _`, "files ?"},
			{`ls | xargs -P"$(nproc)" rm`, "files"},
			{`ls | xargs rm "$X"`, "files; +"},
			{`ls | xargs "$DO"`, ""},
			{`ls | xargs echo rm`, ""},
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
		"deletes, but not told what": {
			{`rm -rf "$DIR"`, "files ?"},
			{`rm -rf $DIR/build`, "files ?"},
			{`rm -rf "${DIR:?}/"*`, "files ?"},
			{`rm -rf "$(cat list)"`, "files ?"},
			{"rm `cat list`", "files ?"},
			{`rm $(cat list)`, "files ?"},
			{`rm <(ls)`, "files ?"},
			{`rm "${files[@]}"`, "files ?"},
			{`rm $'a\tb'`, "files ?"},
			{`for f in *.log; do rm "$f"; done`, "files ?"},
			{`while read -r f; do rm "$f"; done < list`, "files ?"},
			{`if [ -d "$DIR" ]; then rm -rf "$DIR"; fi`, "files ?"},
			{`clean() { rm -rf "$1"; }; clean build`, "files ?"},
			{`(cd "$DIR" && rm -rf "$OLD")`, "files ?"},
			{`case $1 in clean) rm -rf "$DIR";; esac`, "files ?"},
			{`X=$(rm "$F")`, "files ?"},
			{`rm -rf "$A" && rm -rf "$B"`, "files ?"},
			{`rm -rf build "$DIR"`, "files build; +"},
			{`rm -rf build && rm -rf "$DIR"`, "files build; +"},
			{`rm -rf "$DIR" && rm -rf build`, "files build; +"},
			{`rm "$X"; ls | xargs rm`, "files; +"},
			{`rm "$X"; find a -delete`, "files ?; found a"},
			{`rm -rf build; git checkout -- "$X"`, "files build; changes ?"},
		},
		"not to be told": {
			{`$RM x`, ""},
			{`"$BIN/rm" "$X"`, ""},
			{`$DO -rf "$DIR"`, ""},
			{`rm -rf 'build`, ""},
			{`rm -rf build &&`, ""},
			{`rm -rf "$DIR" )`, ""},
			{``, ""},
		},
		"only words": {
			{`echo "rm -rf $DIR"`, ""},
			{`echo rm -rf "$DIR"`, ""},
			{`# rm -rf "$DIR"`, ""},
			{`ls # then rm -rf "$DIR"`, ""},
			{`grep -rn "rm -rf $DIR" .`, ""},
			{`git commit -m "rm -rf $DIR"`, ""},
			{`man rm "$X"`, ""},
			{"cat > clean.sh <<'E'\nrm -rf \"$DIR\"\nE\n", ""},
			{"cat > clean.sh <<E\nrm -rf $DIR\nE\n", ""},
		},
		// As they are written in real scripts and answers.
		"in real life": {
			{`rm -rf dist build .next node_modules/.cache && npm run build`, "files dist build .next node_modules/.cache"},
			{`BUILD_DIR="$(pwd)/build"; rm -rf "$BUILD_DIR" && mkdir -p "$BUILD_DIR" && cmake -B "$BUILD_DIR"`, "files ?"},
			{`find . -name node_modules -type d -prune -exec rm -rf '{}' +`, "found ."},
			{`find . -type d -name __pycache__ -print0 | xargs -0 rm -rf`, "files"},
			{`rm -rf "$HOME/Library/Developer/Xcode/DerivedData"/*`, "files ?"},
			{`rm -rf "$(go env GOCACHE)"`, "files ?"},
			{`rm -rf ~/.cache/pip`, "files ~/.cache/pip"},
			{`find "$LOG_DIR" -name '*.log' -mtime +7 -delete`, "files ?"},
			{`find /var/log/app -type f -mtime +"$DAYS" -exec rm -f {} \;`, "found /var/log/app"},
			{`ls -t backups/*.tar.gz | tail -n +6 | xargs rm -f`, "files"},
			{`for d in $(ls -d releases/* | head -n -5); do echo "removing $d"; rm -rf "$d"; done`, "files ?"},
			{`git fetch origin && git reset --hard "origin/$(git branch --show-current)" && git clean -fdx`, "changes; untracked"},
			{`git branch --merged main | grep -v main | while read b; do git branch -D "$b"; done`, "branch ?"},
			{`cd "$(git rev-parse --show-toplevel)" && git checkout -- . && git stash drop`, "changes .; stash"},
			{`set -euo pipefail; tmp=$(mktemp -d); tar xf a.tgz -C "$tmp"; rm -rf "$tmp"`, "files ?"},
			{`[ -n "$LOG" ] && truncate -s 0 "$LOG"`, "content ?"},
			{`npm run clean && make clean`, ""},
			{`find "$LOG_DIR" -name '*.log' -mtime +7 -print`, ""},
			{`git clean -ndx "$DIR" && git status --short`, ""},
			{`docker run --rm -v "$PWD:/src" node npm test`, ""},
			{`git fetch --prune && git checkout "$BRANCH" && git pull --rebase`, ""},
		},
		"not on the list": {
			{`mv a b`, ""},
			{`cp a b`, ""},
			{`echo hi > a`, ""},
			{`: > a`, ""},
			{`sed -i '' s/a/b/ x`, ""},
			{`python3 -c 'import shutil; shutil.rmtree("x")'`, ""},
			{`python3 -c "import os; os.remove('$X')"`, ""},
			{`ssh host 'rm -rf x'`, ""},
			{`ssh host "rm -rf $DIR"`, ""},
			{`sh clean.sh "$DIR"`, ""},
			{`eval "rm -rf $DIR"`, ""},
			{`trap 'rm -rf "$TMP"' EXIT`, ""},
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
