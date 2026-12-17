.PHONY: test build wasm samples serve

test:
	go test ./...

build:
	go build -o bin/flatsmith ./cmd/flatsmith

wasm:
	GOOS=js GOARCH=wasm go build -o public/flatsmith.wasm ./cmd/flatsmith-wasm
	cp "$$(go env GOROOT)/misc/wasm/wasm_exec.js" public/wasm_exec.js

samples:
	go run ./cmd/flatsmith export-samples --dir samples

serve: build
	./bin/flatsmith serve --addr 127.0.0.1:8787
