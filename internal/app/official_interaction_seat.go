package app

// promoteVisibleInteraction separates ownership of a hidden request from the
// composer's visible seat. Hidden requests keep their pointer and queue order;
// the first non-hidden candidate takes the seat without changing visible FIFO.
func (a *desktop) promoteVisibleInteraction(session string) {
	if session == "" {
		return
	}
	current := a.pending[session]
	if current != nil && !current.Hidden {
		return
	}
	queue := a.pendingQueue[session]
	if current != nil {
		queue = append([]*interaction{current}, queue...)
	}
	delete(a.pending, session)
	for i, candidate := range queue {
		if candidate == nil || candidate.Hidden {
			continue
		}
		if a.pending == nil {
			a.pending = map[string]*interaction{}
		}
		a.pending[session] = candidate
		queue = append(queue[:i], queue[i+1:]...)
		break
	}
	if len(queue) == 0 {
		delete(a.pendingQueue, session)
		return
	}
	if a.pendingQueue == nil {
		a.pendingQueue = map[string][]*interaction{}
	}
	a.pendingQueue[session] = queue
}

// revealQuestionInteraction gives the original tool row's live question the
// seat again. A displaced visible card stays first among the waiting visible
// requests, so reopening cannot discard its draft or alter their FIFO order.
func (a *desktop) revealQuestionInteraction(session string, p *interaction) {
	if p == nil || len(p.Questions) == 0 || a.findInteraction(session, p.ID) != p {
		return
	}
	p.Hidden, p.Minimized = false, false
	current := a.pending[session]
	if current == p {
		return
	}
	queue := a.pendingQueue[session]
	for i, queued := range queue {
		if queued == p {
			queue = append(queue[:i], queue[i+1:]...)
			break
		}
	}
	if current != nil {
		queue = append([]*interaction{current}, queue...)
	}
	if a.pending == nil {
		a.pending = map[string]*interaction{}
	}
	a.pending[session] = p
	if len(queue) == 0 {
		delete(a.pendingQueue, session)
		return
	}
	if a.pendingQueue == nil {
		a.pendingQueue = map[string][]*interaction{}
	}
	a.pendingQueue[session] = queue
}

func (a *desktop) visibleQueuedInteractions(session string) int {
	count := 0
	for _, p := range a.pendingQueue[session] {
		if p != nil && !p.Hidden {
			count++
		}
	}
	return count
}
