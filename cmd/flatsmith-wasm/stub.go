//go:build !js

package main

// stub keeps `go test ./...` and `go build` working on native targets.
// The browser build is `GOOS=js GOARCH=wasm`.
func main() {}
