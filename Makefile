.PHONY: build release test licenses clean

build:
	go build -o scroll .

test:
	go test ./...

release:
	mkdir -p bin
	GOOS=linux  GOARCH=amd64 go build -o bin/scroll-linux-amd64 .
	GOOS=linux  GOARCH=arm64 go build -o bin/scroll-linux-arm64 .
	GOOS=darwin GOARCH=amd64 go build -o bin/scroll-darwin-amd64 .
	GOOS=darwin GOARCH=arm64 go build -o bin/scroll-darwin-arm64 .

# licenses regenerates ./third_party/ — one LICENSE file per module
# scroll's main binary actually links against. Bundled into every
# release archive by .github/workflows/release.yml. Run locally
# whenever go.mod changes if you want to inspect the output.
licenses:
	go install github.com/google/go-licenses@latest
	go-licenses save . --save_path=./third_party --force --ignore github.com/rynobey/scroll

clean:
	rm -f scroll
	rm -rf bin third_party
