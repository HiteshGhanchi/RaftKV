//go:build js && wasm

// Command raftlab-wasm is the browser build of the engine. It exports one
// function, raftlabCall(request string) string, that runs a bridge request
// (JSON in, JSON out), then waits forever so the function stays callable.
//
// A wrapped Go function blocks the JavaScript event loop while it runs
// (syscall/js), so every request is synchronous; the page runs this in a Web
// Worker to keep the user interface responsive.
package main

import (
	"syscall/js"

	"raftlab/bridge"
)

func main() {
	b := bridge.New()
	js.Global().Set("raftlabCall", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) != 1 || args[0].Type() != js.TypeString {
			return `{"api":1,"error":"raftlabCall takes one JSON string"}`
		}
		return string(b.Handle([]byte(args[0].String())))
	}))
	if ready := js.Global().Get("raftlabReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}
