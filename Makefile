.PHONY: test lint fmt check app release update-key test-update

test:
	go test -race ./...

lint:
	go vet ./...
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fmt:
	gofmt -w .

check: lint test

# What the release targets take from outside is at the top of
# release/release.sh, the steps are in docs/release.md.
export NO_UPLOAD UPLOAD_ONLY TRIAL

app:
	@./release/release.sh app

release:
	@./release/release.sh

# Once in the life of the app.
update-key:
	@if [ -s release/update-keys.pub ]; then echo "release/update-keys.pub is there already. A new key strands every installed app."; exit 1; fi
	@key="$$(go run ./release/feed keygen -keychain "$(UPDATE_KEYCHAIN)")" && echo "$$key" >release/update-keys.pub
	@echo "The secret key is in the keychain as mywhale-update-key. Back it up now (docs/release.md), then commit release/update-keys.pub."

# The update tests again, on apps signed with the Developer ID in the keychain.
test-update:
	@id="$${SIGN_IDENTITY:-$$(security find-identity -v -p codesigning | grep '"Developer ID Application: ' | awk '{print $$2}' | sort -u)}"; \
	if [ "$$(echo "$$id" | wc -w | tr -d ' ')" != 1 ]; then echo "Needs one Developer ID Application identity, or SIGN_IDENTITY=<its SHA-1>."; exit 1; fi; \
	MYWHALE_SIGN_IDENTITY="$$id" go test -count=1 ./update
