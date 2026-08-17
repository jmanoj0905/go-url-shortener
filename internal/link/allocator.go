package link

import (
	"context"
	"sync"
)

// BlockSize has to match INCREMENT BY in migrations/001_init.sql. If they
// ever disagree two processes get overlapping ranges and the second insert
// fails on the primary key, so main checks this against the database at
// startup rather than trusting the comment.
const BlockSize int64 = 1000

// allocator hands out ids. Rather than asking Postgres for one id per insert,
// it takes a block of BlockSize with a single nextval and serves the rest
// from memory. Restarting throws away whatever is left of the block, which
// is fine - ids are opaque and gaps do not mean anything.
type allocator struct {
	mu    sync.Mutex
	next  int64
	end   int64
	fetch func(context.Context) (int64, error)
}

func newAllocator(fetch func(context.Context) (int64, error)) *allocator {
	return &allocator{fetch: fetch}
}

func (a *allocator) Next(ctx context.Context) (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.next == a.end {
		start, err := a.fetch(ctx)
		if err != nil {
			// next and end are untouched, so the next call retries cleanly
			return 0, err
		}
		a.next, a.end = start, start+BlockSize
	}

	id := a.next
	a.next++
	return id, nil
}
