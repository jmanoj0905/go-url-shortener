package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jmanoj0905/go-url-shortener/internal/link"
)

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(pool *pgxpool.Pool) *Postgres {
	return &Postgres{pool: pool}
}

func (p *Postgres) Insert(ctx context.Context, id int64, url string) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO links (id, url) VALUES ($1, $2)`, id, url)
	return err
}

func (p *Postgres) URLByID(ctx context.Context, id int64) (string, error) {
	var url string
	err := p.pool.QueryRow(ctx, `SELECT url FROM links WHERE id = $1`, id).Scan(&url)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", link.ErrNotFound
	}
	return url, err
}

// NextBlock reserves the next block of ids for this process.
func (p *Postgres) NextBlock(ctx context.Context) (int64, error) {
	var start int64
	err := p.pool.QueryRow(ctx, `SELECT nextval('link_id_seq')`).Scan(&start)
	return start, err
}

// CheckBlockSize makes sure the sequence steps by the same amount the
// allocator assumes. If it does not, two instances would be handed
// overlapping ranges, so it is better to refuse to start than to find out
// through failing inserts.
func (p *Postgres) CheckBlockSize(ctx context.Context, want int64) error {
	var got int64
	err := p.pool.QueryRow(ctx,
		`SELECT increment_by FROM pg_sequences WHERE sequencename = 'link_id_seq'`).Scan(&got)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("sequence steps by %d but the allocator uses %d", got, want)
	}
	return nil
}
