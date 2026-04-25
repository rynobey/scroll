.PHONY: build release test clean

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

clean:
	rm -f scroll
	rm -rf bin
