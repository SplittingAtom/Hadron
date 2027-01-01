package service

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// NamesNothing says whether a lookup failed because there is no such record,
// and not because the database could not be asked. A name that is no value
// the database takes, such as bytes that are no text, names nothing either.
func NamesNothing(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, pgx.ErrNoRows) || errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22") // data_exception
}

// IsFault says whether an error is of the connection to the database, or of a
// request that ended, and so no answer to what was asked. What the database
// itself says (pgconn.PgError) is not looked at.
func IsFault(err error) bool {
	var (
		network net.Error
		connect *pgconn.ConnectError
	)
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &connect) || errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) || pgconn.SafeToRetry(err) ||
		errors.Is(err, pgx.ErrTxClosed) || errors.Is(err, pgx.ErrTxCommitRollback)
}
