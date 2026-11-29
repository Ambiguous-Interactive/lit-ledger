package db

import (
	"context"
	"sync"
)

type calibreFileMatching struct {
	mu     sync.Mutex
	owners map[int64]chan struct{}
}

// LockFileMatching orders Calibre file identity decisions in one owner
// library across repositories that share this database handle. The caller
// holds the lock through publication of the sync outcome.
func (r *CalibreRepository) LockFileMatching(ctx context.Context, ownerID int64) (func(), error) {
	matching := &r.db.calibreFileMatching
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		matching.mu.Lock()
		published := matching.owners[ownerID]
		if published == nil {
			if matching.owners == nil {
				matching.owners = make(map[int64]chan struct{})
			}
			published = make(chan struct{})
			matching.owners[ownerID] = published
			matching.mu.Unlock()
			return func() {
				matching.mu.Lock()
				delete(matching.owners, ownerID)
				close(published)
				matching.mu.Unlock()
			}, nil
		}
		matching.mu.Unlock()
		select {
		case <-published:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
