package evidence

import (
	"fmt"
	"time"

	"github.com/Aneesh495/quill-relay/internal/quill"
)

// Verify the simulator's provider-side records independently of the outbox.
// The receipt store deduplicates keys, so it cannot expose a second call alone.
func verifyProviderCalls(run quill.DemoResult, replayed *ledger) error {
	actions := make(map[string]quill.Action, len(run.Actions))
	for _, action := range run.Actions {
		actions[action.Key] = action
	}
	rateLimits := make(map[string][]time.Time)
	for _, event := range run.Timeline {
		if event.Kind == "rate_limited" {
			rateLimits[event.Action] = append(rateLimits[event.Action], event.At)
		}
	}
	accepted := make(map[string]bool, len(run.Receipts))
	var lastSequence int64
	for _, call := range run.Calls {
		action, known := actions[call.Key]
		if call.Sequence <= lastSequence || !known || call.Account != run.Account || call.At.Before(action.Due) {
			return fmt.Errorf("invalid provider call for %s sequence %d", call.Key, call.Sequence)
		}
		lastSequence = call.Sequence
		draft := replayed.drafts[draftKey{action.Draft, action.Version}]
		if call.BodyHash != quill.Hash(draft.Parts) || accepted[action.ID] {
			return fmt.Errorf("unexpected provider call after acceptance or with wrong body for %s", action.ID)
		}
		switch call.Outcome {
		case "rate_limited":
			want := rateLimits[action.ID]
			if len(want) == 0 || !call.At.Equal(want[0]) {
				return fmt.Errorf("unmatched provider rate limit for %s", action.ID)
			}
			rateLimits[action.ID] = want[1:]
		case "accepted":
			receipt, exists := replayed.confirmed[action.ID]
			if !exists || !call.At.Equal(receipt.At) || len(rateLimits[action.ID]) > 0 {
				return fmt.Errorf("unexpected provider acceptance for %s", action.ID)
			}
			accepted[action.ID] = true
		default:
			return fmt.Errorf("unknown provider outcome %q", call.Outcome)
		}
	}
	for id, remaining := range rateLimits {
		if len(remaining) != 0 {
			return fmt.Errorf("missing provider rate limit for %s", id)
		}
	}
	if len(accepted) != len(run.Receipts) {
		return fmt.Errorf("expected %d provider acceptances, found %d", len(run.Receipts), len(accepted))
	}
	return nil
}
