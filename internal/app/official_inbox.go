package app

import "encoding/json"

// inboxIdentity is one queued message identity in the Inbox (inbox.ts:6-9).
type inboxIdentity struct {
	ID     string `json:"id"`
	Source struct {
		Kind  string `json:"kind"`
		RPCID string `json:"rpcId"`
	} `json:"source"`
}

// inboxState mirrors the official Inbox claim state (inbox.ts:33-46): the
// pending queue, the current claim, and the claim's first human message.
type inboxState struct {
	pending           []inboxIdentity
	currentClaimed    map[string]bool
	claimSeq          int64
	firstClaimedHuman string
}

// applyInboxSplice folds one agent/inbox/spliced event under the AgentLoop's
// durable ordering (inbox.ts:84-118). A splice that removes entries without a
// canceled outcome is a claim; every other splice only grows the pending queue
// and takes inserted entries back out of the current claim.
func (t *transcript) applyInboxSplice(event sessionEvent) {
	var data struct {
		Target       string          `json:"target"`
		Start        int             `json:"start"`
		RemovedCount int             `json:"removedCount"`
		Inserted     []inboxIdentity `json:"inserted"`
		Outcome      string          `json:"outcome"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.Target == "" {
		return
	}
	if t.inboxes == nil {
		t.inboxes = map[string]*inboxState{}
	}
	state := t.inboxes[data.Target]
	if state == nil {
		state = &inboxState{claimSeq: -1}
		t.inboxes[data.Target] = state
	}
	removed := data.RemovedCount
	if removed < 0 {
		removed = 0
	}
	pending, claimed := splicePending(state.pending, data.Start, removed, data.Inserted)
	state.pending = pending
	if removed > 0 && data.Outcome != "canceled" {
		state.currentClaimed = map[string]bool{}
		state.firstClaimedHuman = ""
		for _, item := range claimed {
			state.currentClaimed[item.ID] = true
			if state.firstClaimedHuman == "" && item.Source.Kind == "user" {
				state.firstClaimedHuman = item.ID
			}
		}
		if event.Seq != nil {
			state.claimSeq = *event.Seq
		}
		return
	}
	// Inserted entries leave the current claim (inbox.ts:65-76).
	for _, item := range data.Inserted {
		delete(state.currentClaimed, item.ID)
	}
}

// splicePending applies one splice and returns the claimed (removed) entries.
func splicePending(pending []inboxIdentity, start, removed int, inserted []inboxIdentity) ([]inboxIdentity, []inboxIdentity) {
	if start < 0 {
		start = 0
	}
	if start > len(pending) {
		start = len(pending)
	}
	end := start + removed
	if end > len(pending) {
		end = len(pending)
	}
	claimed := append([]inboxIdentity(nil), pending[start:end]...)
	next := append([]inboxIdentity(nil), pending[:start]...)
	next = append(next, inserted...)
	next = append(next, pending[end:]...)
	return next, claimed
}

// inboxClaimed reports whether a message belongs to the target claim; the
// next-turn claim is what makes a non-user message a waking turn trigger
// (message.ts:96-111).
func (t *transcript) inboxClaimed(target, id string) bool {
	if id == "" || t.inboxes == nil {
		return false
	}
	state := t.inboxes[target]
	return state != nil && state.currentClaimed[id]
}
