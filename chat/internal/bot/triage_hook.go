package bot

import (
	"context"

	"github.com/Sebastian906/Prescripto-Fullstack/chat/internal/triage"
)

// triageFallback is the single guarded call from the chat engine into the
// probabilistic triage package. When the gate is closed (default) it returns
// ok=false and the existing keyword fallback text is left untouched.
func (e *Engine) triageFallback(ctx context.Context, msg string, trans Translation) (string, bool) {
	res, ok := triage.MaybeUrgency(ctx, triage.MatchCategories(msg))
	if !ok {
		return "", false
	}
	var body string
	switch res.Band {
	case triage.BandSelfCare:
		body = trans.TriageSelfCareHint
	case triage.BandRoutine:
		body = trans.TriageRoutineHint
	case triage.BandUrgent:
		body = trans.TriageUrgentHint
	case triage.BandEmergency:
		body = trans.TriageEmergencyHint
	default:
		body = trans.TriageRoutineHint
	}
	return body + " " + trans.TriageHandoffHint, true
}