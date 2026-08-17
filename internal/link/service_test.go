package link

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
)

type fakeLinks struct {
	rows  map[int64]string
	reads int
}

func (f *fakeLinks) Insert(_ context.Context, id int64, url string) error {
	if f.rows == nil {
		f.rows = map[int64]string{}
	}
	f.rows[id] = url
	return nil
}

func (f *fakeLinks) URLByID(_ context.Context, id int64) (string, error) {
	f.reads++
	url, ok := f.rows[id]
	if !ok {
		return "", ErrNotFound
	}
	return url, nil
}

type fakeCache struct {
	rows   map[string]string
	getErr error
	setErr error
	sets   int
}

func (f *fakeCache) Get(_ context.Context, code string) (string, error) {
	if f.getErr != nil {
		return "", f.getErr
	}
	return f.rows[code], nil
}

func (f *fakeCache) Set(_ context.Context, code, url string) error {
	f.sets++
	if f.setErr != nil {
		return f.setErr
	}
	if f.rows == nil {
		f.rows = map[string]string{}
	}
	f.rows[code] = url
	return nil
}

func newTestService(links *fakeLinks, cache *fakeCache) *Service {
	blocks := int64(0)
	next := func(context.Context) (int64, error) {
		blocks++
		return (blocks-1)*BlockSize + 1, nil
	}
	return NewService(links, cache, next, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestShortenThenResolve(t *testing.T) {
	links, cache := &fakeLinks{}, &fakeCache{}
	svc := newTestService(links, cache)
	ctx := context.Background()

	code, err := svc.Shorten(ctx, "https://example.com/a")
	if err != nil {
		t.Fatalf("Shorten: %v", err)
	}
	got, err := svc.Resolve(ctx, code)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "https://example.com/a" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveUsesTheCache(t *testing.T) {
	links, cache := &fakeLinks{}, &fakeCache{}
	svc := newTestService(links, cache)
	ctx := context.Background()

	code, _ := svc.Shorten(ctx, "https://example.com/a")

	// first read misses the cache and fills it
	if _, err := svc.Resolve(ctx, code); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	if links.reads != 1 {
		t.Fatalf("first resolve did %d database reads, want 1", links.reads)
	}
	if cache.sets != 1 {
		t.Fatalf("first resolve wrote the cache %d times, want 1", cache.sets)
	}

	// second read should be served entirely by the cache
	if _, err := svc.Resolve(ctx, code); err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if links.reads != 1 {
		t.Fatalf("second resolve hit the database, reads = %d", links.reads)
	}
}

func TestResolveWorksWhenRedisIsDown(t *testing.T) {
	down := errors.New("redis down")
	links := &fakeLinks{}
	svc := newTestService(links, &fakeCache{getErr: down, setErr: down})
	ctx := context.Background()

	code, err := svc.Shorten(ctx, "https://example.com/a")
	if err != nil {
		t.Fatalf("Shorten: %v", err)
	}
	got, err := svc.Resolve(ctx, code)
	if err != nil {
		t.Fatalf("Resolve should fall through to the database, got %v", err)
	}
	if got != "https://example.com/a" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveRejectsJunkWithoutTouchingAnything(t *testing.T) {
	links, cache := &fakeLinks{}, &fakeCache{}
	svc := newTestService(links, cache)

	if _, err := svc.Resolve(context.Background(), "favicon.ico"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
	if links.reads != 0 || cache.sets != 0 {
		t.Fatalf("a malformed code reached the stores: reads=%d sets=%d", links.reads, cache.sets)
	}
}

func TestResolveUnknownCode(t *testing.T) {
	svc := newTestService(&fakeLinks{}, &fakeCache{})
	// well formed, just never issued
	if _, err := svc.Resolve(context.Background(), encode(999999)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestShortenRejectsBadURLs(t *testing.T) {
	svc := newTestService(&fakeLinks{}, &fakeCache{})
	bad := []string{
		"",
		"not a url",
		"ftp://example.com",
		"javascript:alert(1)",
		"http://",
		"https://" + strings.Repeat("a", 3000) + ".com",
	}
	for _, raw := range bad {
		if _, err := svc.Shorten(context.Background(), raw); !errors.Is(err, ErrBadURL) {
			t.Errorf("Shorten(%.40q) = %v, want ErrBadURL", raw, err)
		}
	}
}
