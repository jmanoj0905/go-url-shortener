package store

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

type Redis struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedis(client *redis.Client, ttl time.Duration) *Redis {
	return &Redis{client: client, ttl: ttl}
}

// Get returns an empty string and no error when the code is not cached.
// A missing key is not a problem worth reporting; a connection failure is.
func (r *Redis) Get(ctx context.Context, code string) (string, error) {
	url, err := r.client.Get(ctx, key(code)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return url, err
}

func (r *Redis) Set(ctx context.Context, code, url string) error {
	return r.client.Set(ctx, key(code), url, r.ttl).Err()
}

func key(code string) string {
	return "link:" + code
}
