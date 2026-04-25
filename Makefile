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

# licenses regenerates ./third_party/ — one LICENSE file per
# module scroll's main binary actually links against. Bundled
# into every release archive by .github/workflows/release.yml.
# Run locally whenever go.mod changes if you want to inspect.
#
# Implemented as a shell loop over `go list -deps` rather than
# google/go-licenses because go-licenses currently fails on
# Go 1.25 stdlib introspection (upstream issue #128).
licenses:
	@rm -rf third_party && mkdir -p third_party
	@go list -deps -f '{{if .Module}}{{.Module.Path}}|{{.Module.Dir}}{{end}}' . \
	  | sort -u \
	  | grep -v '^github.com/rynobey/scroll|' \
	  | while IFS='|' read -r modpath moddir; do \
	      [ -z "$$modpath" ] && continue; \
	      lic=$$(ls "$$moddir"/LICENSE "$$moddir"/LICENSE.txt "$$moddir"/LICENSE.md "$$moddir"/COPYING "$$moddir"/COPYING.txt "$$moddir"/COPYING.md 2>/dev/null | head -1); \
	      if [ -z "$$lic" ]; then \
	        echo "WARN: no license file found for $$modpath" >&2; \
	        continue; \
	      fi; \
	      mkdir -p "third_party/$$modpath"; \
	      cp "$$lic" "third_party/$$modpath/$$(basename $$lic)"; \
	    done
	@count=$$(find third_party -mindepth 2 -type f | wc -l); \
	 echo "wrote $$count license files to third_party/"

clean:
	rm -f scroll
	rm -rf bin third_party
