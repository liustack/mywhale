.PHONY: test test-dsh lint fmt check

test:
	go test -race ./...

# Runs the installed dsh with your DeepSeek login. Needs network, costs tokens.
test-dsh:
	go vet -tags dsh ./dsh
	go test -tags dsh -count=1 -v -run '^TestReal' ./dsh

lint:
	go vet ./...
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fmt:
	gofmt -w .

check: lint test
