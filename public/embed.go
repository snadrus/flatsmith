// Package public is the web UI embedded in the flatsmith binary.
package public

import "embed"

// Files is the browser app. The WebAssembly build is served only by a static host;
// the Go server runs the nest natively and does not embed the wasm module.
//
//go:embed index.html app.css app.js
var Files embed.FS
