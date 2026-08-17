package link

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
)

var (
	ErrNotFound = errors.New("link not found")
	ErrBadURL   = errors.New("bad url")
)

const maxURLLen = 2048

// Links is the bit of Postgres the service actually uses. It lives here
// rather than in the store package so the tests can pass in a fake and
// run without a database.
type Links interface {
	Insert(ctx context.Context, id int64, url string) error
	URLByID(ctx context.Context, id int64) (string, error)
}

// Cache is the bit of Redis the service uses. Get returns an empty string
// and no error when the code is not cached; an error means Redis itself is
// in trouble, and the service carries on to Postgres either way.
type Cache interface {
	Get(ctx context.Context, code string) (string, error)
	Set(ctx context.Context, code, url string) error
}

type Service struct {
	links Links
	cache Cache
	alloc *allocator
	log   *slog.Logger
}

func NewService(links Links, cache Cache, nextBlock func(context.Context) (int64, error), log *slog.Logger) *Service {
	return &Service{
		links: links,
		cache: cache,
		alloc: newAllocator(nextBlock),
		log:   log,
	}
}

func (s *Service) Shorten(ctx context.Context, raw string) (string, error) {
	if !validURL(raw) {
		return "", ErrBadURL
	}

	id, err := s.alloc.Next(ctx)
	if err != nil {
		return "", err
	}
	// encode stops being one-to-one past 62^7, and that would mean serving
	// somebody else's link. Unreachable at 3.5 trillion rows, but it is the
	// one thing that breaks the whole scheme so it gets a check.
	if id <= 0 || uint64(id) >= MaxID {
		return "", errors.New("out of ids")
	}

	if err := s.links.Insert(ctx, id, raw); err != nil {
		return "", err
	}
	// nothing goes in the cache here - a link nobody visits should not take
	// up space in Redis
	return encode(uint64(id)), nil
}

func (s *Service) Resolve(ctx context.Context, code string) (string, error) {
	// decode first, so a request for /favicon.ico never becomes a Redis key
	id, err := decode(code)
	if err != nil {
		return "", ErrNotFound
	}

	cached, err := s.cache.Get(ctx, code)
	if err != nil {
		s.log.Warn("cache read failed", "code", code, "err", err)
	} else if cached != "" {
		return cached, nil
	}

	long, err := s.links.URLByID(ctx, int64(id))
	if err != nil {
		return "", err
	}
	if err := s.cache.Set(ctx, code, long); err != nil {
		s.log.Warn("cache write failed", "code", code, "err", err)
	}
	return long, nil
}

func validURL(raw string) bool {
	if raw == "" || len(raw) > maxURLLen {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
