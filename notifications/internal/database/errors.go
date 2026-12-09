package database

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// IsTransient reports whether retrying the operation that returned err may
// succeed. Postgres errors are classified by SQLSTATE; any other error, such
// as a dropped connection or a timeout, counts as transient, so callers must
// bound their retries. Cancellation is never transient: it means shutdown.
func IsTransient(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return isTransientSQLState(pgErr.Code)
	}
	return true
}

func isTransientSQLState(code string) bool {
	switch code {
	case "40001", // serialization_failure
		"40P01", // deadlock_detected
		"57P01", // admin_shutdown
		"57P02", // crash_shutdown
		"57P03": // cannot_connect_now
		return true
	}
	// Class 08: connection exceptions. Class 53: insufficient resources,
	// such as too many connections or out of memory.
	return strings.HasPrefix(code, "08") || strings.HasPrefix(code, "53")
}
