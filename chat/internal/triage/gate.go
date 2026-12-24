package triage

import (
	"context"
	"sync"
)

// The gate is fail-closed: with no configured gate, MaybeUrgency is a no-op.
// cmd/server wires config.TriageActive here; tests leave it nil by default.
var (
	gateMu sync.RWMutex
	gateFn func() bool
)

// SetGate installs the runtime gate function (normally cfg.TriageActive).
// Passing nil closes the gate.
func SetGate(fn func() bool) {
	gateMu.Lock()
	gateFn = fn
	gateMu.Unlock()
}

// GateOpen reports whether the current runtime gate is open.
func GateOpen() bool {
	gateMu.RLock()
	fn := gateFn
	gateMu.RUnlock()
	return fn != nil && fn()
}

// MaybeUrgency is the single entry point for the chat hook. It receives only
// closed categories; never raw content. It is a no-op (ok=false) when the gate
// is closed, the context is done, or no categories were observed, so the
// keyword fallback stays byte-identical by default.
func MaybeUrgency(ctx context.Context, categories []Category) (Result, bool) {
	if !GateOpen() {
		return Result{HandoffOffered: true}, false
	}
	if ctx != nil {
		select {
		case <-ctx.Done():
			return Result{HandoffOffered: true}, false
		default:
		}
	}
	if len(categories) == 0 {
		return Result{HandoffOffered: true}, false
	}
	res, err := Infer(categories)
	if err != nil {
		return Result{HandoffOffered: true}, false
	}
	return res, true
}