package slotsapi

// listenerSet is an insertion-ordered listener registry. A listener may remove
// itself during notification: snapshots are taken before iterating.
type listenerSet[F any] struct {
	next  uint64
	items []listenerItem[F]
}

type listenerItem[F any] struct {
	id uint64
	fn F
}

func (s *listenerSet[F]) add(fn F) uint64 {
	s.next++
	id := s.next
	s.items = append(s.items, listenerItem[F]{id: id, fn: fn})
	return id
}

func (s *listenerSet[F]) remove(id uint64) {
	for index := range s.items {
		if s.items[index].id != id {
			continue
		}
		copy(s.items[index:], s.items[index+1:])
		s.items[len(s.items)-1] = listenerItem[F]{}
		s.items = s.items[:len(s.items)-1]
		return
	}
}

func (s *listenerSet[F]) snapshot() []F {
	if len(s.items) == 0 {
		return nil
	}
	listeners := make([]F, len(s.items))
	for index := range s.items {
		listeners[index] = s.items[index].fn
	}
	return listeners
}
