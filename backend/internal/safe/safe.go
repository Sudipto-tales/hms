// Package safe starts background goroutines whose panics don't kill the program.
package safe

import (
	"log/slog"
	"runtime/debug"
)

func Go(name string, f func()) {
	go func() {
		defer func() {
			if p := recover(); p != nil {
				slog.Error("background panic", "task", name, "panic", p, "stack", string(debug.Stack()))
			}
		}()
		f()
	}()
}
