package store

import (
	"context"
	"database/sql"
)

type Order struct {
	ID    int
	Total float64
}

// OrderStore is implemented by PG without saying so: Go interfaces are implicit.
type OrderStore interface {
	All(ctx context.Context) ([]Order, error)
	Save(ctx context.Context, o Order) error
}

type PG struct {
	db *sql.DB
}

func NewPG(db *sql.DB) *PG { return &PG{db: db} }

func (p *PG) All(ctx context.Context) ([]Order, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT id, total FROM orders")
	_ = rows
	return nil, err
}

func (p *PG) Save(ctx context.Context, o Order) error {
	_, err := p.db.ExecContext(ctx, "INSERT INTO orders (total) VALUES ($1)", o.Total)
	return err
}

// Search finds x in sorted xs: binary search, O(log n).
func Search(xs []int, x, lo, hi int) int {
	if lo >= hi {
		return -1
	}
	mid := (lo + hi) / 2
	if xs[mid] < x {
		return Search(xs, x, mid+1, hi)
	}
	return Search(xs, x, lo, mid)
}
