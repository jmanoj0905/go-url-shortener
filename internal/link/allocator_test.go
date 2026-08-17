package link

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// fakeSeq stands in for SELECT nextval('link_id_seq'): every call hands back
// the start of the next block.
type fakeSeq struct {
	mu    sync.Mutex
	calls int
	fail  error
}

func (f *fakeSeq) next(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return 0, f.fail
	}
	start := int64(f.calls)*BlockSize + 1
	f.calls++
	return start, nil
}

func TestAllocatorHandsOutUniqueIDs(t *testing.T) {
	seq := &fakeSeq{}
	a := newAllocator(seq.next)

	const workers, each = 100, 100
	ids := make(chan int64, workers*each)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < each; i++ {
				id, err := a.Next(context.Background())
				if err != nil {
					t.Errorf("Next: %v", err)
					return
				}
				ids <- id
			}
		}()
	}
	wg.Wait()
	close(ids)

	seen := make(map[int64]bool, workers*each)
	for id := range ids {
		if seen[id] {
			t.Fatalf("id %d handed out twice", id)
		}
		seen[id] = true
	}
	if len(seen) != workers*each {
		t.Fatalf("got %d ids, want %d", len(seen), workers*each)
	}

	// 10000 ids at 1000 per block is 10 trips to the database, not 10000.
	if seq.calls != 10 {
		t.Fatalf("hit the sequence %d times, want 10", seq.calls)
	}
}

func TestAllocatorSurvivesAFailedFetch(t *testing.T) {
	boom := errors.New("db down")
	seq := &fakeSeq{fail: boom}
	a := newAllocator(seq.next)

	if _, err := a.Next(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("got %v, want %v", err, boom)
	}

	// once the database is back, carry on from the start of a fresh block
	seq.fail = nil
	id, err := a.Next(context.Background())
	if err != nil {
		t.Fatalf("Next after recovery: %v", err)
	}
	if id != 1 {
		t.Fatalf("first id after recovery is %d, want 1", id)
	}
}
