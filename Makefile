.PHONY: docs check-docs check-drafts helpers computer calendar test test-dsh test-page test-browser test-memory generate lint fmt check app release update-key test-update

# Lists the docs with what each is for and when to read it.
docs:
	@scripts/docs-list.sh

check-docs:
	@scripts/docs-list.sh --check

# Checked-in files must not point at the draft folder, which is not checked in.
check-drafts:
	@scripts/check-drafts.sh

# The commands whales run (cmd/whalekit), where the application looks for them when
# it is not packed. Run it again after a change of them.
helpers:
	CGO_ENABLED=0 go build -trimpath -o build/helpers/mywhale ./cmd/whalekit

# "MyWhale Computer Use.app" (cmd/computer), next to the command above. Needs the
# dsh it is made for, and a minute or two the first time.
computer:
	cmd/computer/build.sh build/helpers
	scripts/sign-helper.sh "build/helpers/MyWhale Computer Use.app"

# "MyWhale Calendar and Reminders.app" (cmd/calendar), in the same place. Needs
# nothing but Xcode.
calendar:
	cmd/calendar/build.sh build/helpers
	scripts/sign-helper.sh "build/helpers/MyWhale Calendar and Reminders.app" cmd/calendar/entitlements.plist

# The window tests alone take 11 to 12 minutes with the race detector on a quiet
# machine, and go test gives a package ten minutes unless told. On a machine busy
# with other work they and the engine tests have run past 25 minutes, so the limit
# is there to catch a test that hangs, not to say how long they should take.
test:
	go test -race -timeout 45m ./...

# Runs the installed dsh with your DeepSeek login. Needs network, costs tokens.
# The output is kept in a file, whose path is printed.
test-dsh:
	go vet -tags dsh ./dsh ./dsh/harness
	scripts/logged.sh test-dsh go test -tags dsh -count=1 -p 1 -timeout 150m -v -run '^TestReal' ./dsh ./dsh/harness

# Opens pages for real, in windows nobody sees, and counts at a target on this
# computer what gets out of them. Needs a display that is awake, takes three
# minutes, and does not come to the front: it ends itself if it ever does.
test-page:
	go vet -tags page ./page/view
	scripts/logged.sh test-page go test -tags page -count=1 -timeout 10m -v ./page/view

# Whether we read the controls of real pages right. Needs Google Chrome, opens no
# window.
test-browser:
	go vet -tags browser ./connector/chrome
	scripts/logged.sh test-browser go test -tags browser -count=1 -timeout 5m -v -run '^TestReal' ./connector/chrome

# Whether a whale still knows 20 agreements after three compactions and a new
# session. Before a release. As test-dsh, and takes a few minutes.
test-memory:
	go vet -tags "dsh memory" ./dsh/harness
	scripts/logged.sh test-memory go test -tags "dsh memory" -count=1 -timeout 60m -v -run '^TestMemory' ./dsh/harness

# After any change in locales/*.json: writes locales/catalog_gen.go, the functions
# the code takes its words from. The tests fail while the two disagree.
generate:
	go tool mygo generate

lint:
	go vet ./...
	go vet -tags demo ./cmd/...
	go vet -tags page ./page/...
	go vet -tags dsh ./dsh/...
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fmt:
	gofmt -w .

check: check-docs check-drafts lint test

# What the release targets take from outside is at the top of
# release/release.sh, the steps are in docs/internals/release.md.
export NO_UPLOAD UPLOAD_ONLY TRIAL

app:
	@./release/release.sh app

release:
	@./release/release.sh

# Once in the life of the app.
update-key:
	@if [ -s release/update-keys.pub ]; then echo "release/update-keys.pub is there already. A new key strands every installed app."; exit 1; fi
	@key="$$(go run ./release/feed keygen -keychain "$(UPDATE_KEYCHAIN)")" && echo "$$key" >release/update-keys.pub
	@echo "The secret key is in the keychain as mywhale-update-key. Back it up now (docs/internals/release.md), then commit release/update-keys.pub."

# The update tests again, on apps signed with the Developer ID in the keychain.
test-update:
	@id="$${SIGN_IDENTITY:-$$(security find-identity -v -p codesigning | grep '"Developer ID Application: ' | awk '{print $$2}' | sort -u)}"; \
	if [ "$$(echo "$$id" | wc -w | tr -d ' ')" != 1 ]; then echo "Needs one Developer ID Application identity, or SIGN_IDENTITY=<its SHA-1>."; exit 1; fi; \
	MYWHALE_SIGN_IDENTITY="$$id" go test -count=1 ./update
