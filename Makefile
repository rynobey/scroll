.PHONY: build release test clean

build:
	go build -o scroll .

test:
	go test ./...

release:
	mkdir -p bin
	GOOS=linux GOARCH=amd64 go build -o bin/scroll-linux-amd64 .
	GOOS=linux GOARCH=arm64 go build -o bin/scroll-linux-arm64 .

clean:
	rm -f scroll
	rm -rf bin
