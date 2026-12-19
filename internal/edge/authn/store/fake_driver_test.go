package store_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"testing"
)

// fakeDBState backs an isolated database/sql DB for offline unit tests. It
// records every query/exec so tests can assert placeholder usage, bind
// arguments, and that invalid keys never reach the database.
type fakeDBState struct {
	mu       sync.Mutex
	queries  []fakeCall
	execs    []fakeCall
	queryFn  func(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error)
	execFn   func(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error)
	connects int
}

type fakeCall struct {
	query string
	args  []driver.Value
}

func (s *fakeDBState) recordQuery(query string, args []driver.NamedValue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, fakeCall{query: query, args: namedValues(args)})
}

func (s *fakeDBState) recordExec(query string, args []driver.NamedValue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execs = append(s.execs, fakeCall{query: query, args: namedValues(args)})
}

func (s *fakeDBState) recordedQueries() []fakeCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeCall(nil), s.queries...)
}

func (s *fakeDBState) recordedExecs() []fakeCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeCall(nil), s.execs...)
}

func namedValues(args []driver.NamedValue) []driver.Value {
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return values
}

func newFakeDB(t *testing.T, state *fakeDBState) *sql.DB {
	t.Helper()
	db := sql.OpenDB(&fakeConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type fakeConnector struct {
	state *fakeDBState
}

func (c *fakeConnector) Connect(context.Context) (driver.Conn, error) {
	c.state.mu.Lock()
	c.state.connects++
	c.state.mu.Unlock()
	return &fakeConn{state: c.state}, nil
}

func (c *fakeConnector) Driver() driver.Driver { return fakeDriver{} }

type fakeDriver struct{}

func (fakeDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("fake driver requires sql.OpenDB")
}

type fakeConn struct {
	state *fakeDBState
}

func (c *fakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("fake driver: Prepare is not supported")
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) Begin() (driver.Tx, error) {
	return nil, errors.New("fake driver: transactions are not supported")
}

func (c *fakeConn) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	c.state.recordQuery(query, args)
	if c.state.queryFn != nil {
		return c.state.queryFn(ctx, query, args)
	}
	return &staticRows{columns: fakeColumns, rows: nil}, nil
}

func (c *fakeConn) ExecContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	c.state.recordExec(query, args)
	if c.state.execFn != nil {
		return c.state.execFn(ctx, query, args)
	}
	return driver.RowsAffected(0), nil
}

var fakeColumns = []string{"id", "name", "user_id", "workspace_id", "enabled", "expires_at", "scopes"}

type staticRows struct {
	columns []string
	rows    [][]driver.Value
	index   int
}

func (r *staticRows) Columns() []string { return r.columns }

func (r *staticRows) Close() error { return nil }

func (r *staticRows) Next(dest []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}
	row := r.rows[r.index]
	r.index++
	for i := range dest {
		if i < len(row) {
			dest[i] = row[i]
		} else {
			dest[i] = nil
		}
	}
	return nil
}

func rowsResult(rows ...[]driver.Value) func(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return func(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
		return &staticRows{columns: fakeColumns, rows: rows}, nil
	}
}

func fakeRecordRow(
	id string,
	name string,
	userID string,
	workspaceID any,
	enabled any,
	expiresAt any,
	scopes any,
) []driver.Value {
	return []driver.Value{id, name, userID, workspaceID, enabled, expiresAt, scopes}
}
