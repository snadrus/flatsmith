//go:build js && wasm

package main

import (
	"syscall/js"

	"flatsmith/internal/job"
)

func main() {
	js.Global().Set("flatsmithDispatch", js.FuncOf(func(_ js.Value, args []js.Value) any {
		op, payload := "", ""
		if len(args) > 0 {
			op = args[0].String()
		}
		if len(args) > 1 {
			payload = args[1].String()
		}
		return job.Dispatch(op, payload)
	}))
	select {}
}
