package db

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapError(t *testing.T) {
	plain := errors.New("connection reset")
	dup := &pgconn.PgError{Code: "23505", ConstraintName: "ix_users_normalized_user_name"}
	fk := &pgconn.PgError{Code: "23503"}

	tests := []struct {
		name     string
		in       error
		wantIs   []error // every one of these must match errors.Is
		wantNot  []error // none of these may match
		wantSame bool    // the input comes back unchanged
	}{
		{name: "nil stays nil", in: nil, wantSame: true},
		{name: "no rows", in: pgx.ErrNoRows, wantIs: []error{ErrNotFound, pgx.ErrNoRows}, wantNot: []error{ErrDuplicate}},
		{name: "wrapped no rows", in: fmt.Errorf("get product: %w", pgx.ErrNoRows), wantIs: []error{ErrNotFound, pgx.ErrNoRows}},
		{name: "unique violation", in: dup, wantIs: []error{ErrDuplicate}, wantNot: []error{ErrNotFound}},
		{name: "wrapped unique violation", in: fmt.Errorf("create user: %w", dup), wantIs: []error{ErrDuplicate}},
		{name: "other pg error passes through", in: fk, wantSame: true, wantNot: []error{ErrDuplicate, ErrNotFound}},
		{name: "plain error passes through", in: plain, wantSame: true, wantNot: []error{ErrDuplicate, ErrNotFound}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MapError(tt.in)
			if tt.wantSame && got != tt.in {
				t.Fatalf("MapError(%v) = %v, want the input unchanged", tt.in, got)
			}
			for _, target := range tt.wantIs {
				if !errors.Is(got, target) {
					t.Errorf("errors.Is(%v, %v) = false, want true", got, target)
				}
			}
			for _, target := range tt.wantNot {
				if errors.Is(got, target) {
					t.Errorf("errors.Is(%v, %v) = true, want false", got, target)
				}
			}
		})
	}
}

// The original *pgconn.PgError must stay reachable, so callers can read the constraint name.
func TestMapErrorKeepsPgError(t *testing.T) {
	in := &pgconn.PgError{Code: "23505", ConstraintName: "ix_users_normalized_email"}
	var pgErr *pgconn.PgError
	if !errors.As(MapError(in), &pgErr) {
		t.Fatal("errors.As could not reach *pgconn.PgError")
	}
	if pgErr.ConstraintName != in.ConstraintName {
		t.Errorf("ConstraintName = %q, want %q", pgErr.ConstraintName, in.ConstraintName)
	}
}
