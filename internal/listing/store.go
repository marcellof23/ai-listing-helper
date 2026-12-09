package listing

import (
	"sync"
	"time"
)

// store is the data layer. ponytail: in-memory, lost on restart; swap for a DB
// behind the same methods when the app needs to persist.
type store struct {
	mu     sync.Mutex
	nextID int
	items  map[int]Listing
}

func newStore() *store { return &store{nextID: 1, items: map[int]Listing{}} }

func (s *store) add(l Listing) Listing {
	s.mu.Lock()
	defer s.mu.Unlock()
	l.ID, l.CreatedAt = s.nextID, time.Now()
	s.nextID++
	s.items[l.ID] = l
	return l
}

func (s *store) get(id int) (Listing, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.items[id]
	return l, ok
}

func (s *store) put(l Listing) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[l.ID] = l
}

func (s *store) byOwner(owner string) []Listing {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Listing{}
	for id := 1; id < s.nextID; id++ { // ID order = creation order
		if l, ok := s.items[id]; ok && l.Owner == owner {
			out = append(out, l)
		}
	}
	return out
}
