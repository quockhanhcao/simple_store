package db

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Sentinels the services check with errors.Is. They hide the driver from the layers above:
// a service never imports pgx just to recognise "no row" or "duplicate key".
var (
	ErrNotFound  = errors.New("db: not found")
	ErrDuplicate = errors.New("db: duplicate key")
)

// uniqueViolation is the Postgres SQLSTATE for a unique constraint or unique index violation.
const uniqueViolation = "23505"

// MapError translates driver errors into the sentinels above. The original error stays in the
// chain (`%w: %w`), so errors.As can still reach *pgconn.PgError (constraint name, detail) and
// the log line keeps the real cause. Anything else is returned unchanged; nil stays nil.
func MapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return fmt.Errorf("%w: %w", ErrDuplicate, err)
	}
	return err
}
