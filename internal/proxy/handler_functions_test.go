package proxy

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"sql-proxy/internal/backend"
	"sql-proxy/internal/sql"
	"sql-proxy/internal/sqlfunc"
)

type testBackend struct {
	response       *backend.SQLResponse
	query          string
	queries        []string
	maxSelectLimit uint64
	execute        func(*backend.SQLRequest) (*backend.SQLResponse, error)
}

func (b *testBackend) Execute(_ context.Context, req *backend.SQLRequest) (*backend.SQLResponse, error) {
	b.query = req.SQL
	b.queries = append(b.queries, req.SQL)
	if b.execute != nil {
		return b.execute(req)
	}
	return b.response, nil
}

func (*testBackend) PreSubmit(context.Context, *backend.SQLRequest) error {
	return nil
}

func (*testBackend) Submit(context.Context, *backend.SQLRequest) (*backend.SQLResponse, error) {
	return &backend.SQLResponse{}, nil
}

func (*testBackend) ListDatabases(context.Context, string) ([]string, error) {
	return nil, nil
}

func (b *testBackend) MaxSelectLimit() uint64 {
	return b.maxSelectLimit
}

type testInvoker struct {
	calls  [][]any
	result []any
}

func (i *testInvoker) Invoke(_ context.Context, values []any) ([]any, error) {
	i.calls = append(i.calls, append([]any(nil), values...))
	return i.result, nil
}

func newTestBackend(columns []string, rows [][]interface{}) *testBackend {
	return &testBackend{response: &backend.SQLResponse{Results: []*backend.QueryResult{{
		Columns: columns,
		Types:   []string{"varchar", "varchar"},
		Rows:    rows,
	}}}}
}

func registerTestInvoker(t *testing.T, registry *sqlfunc.Registry, name string, invoker *testInvoker) {
	t.Helper()
	if err := registry.Register(name, invoker); err != nil {
		t.Fatal(err)
	}
}

func TestHandleQueryRoutesFunctionAndBatchesProjection(t *testing.T) {
	b := newTestBackend(
		[]string{"id", "clear_email"},
		[][]interface{}{{1, "ciphertext-1"}, {2, "ciphertext-2"}},
	)
	registry := sqlfunc.NewRegistry()
	invoker := &testInvoker{result: []any{"plain-1", "plain-2"}}
	registerTestInvoker(t, registry, "email_transform", invoker)
	handler := NewHandlerWithFunctionRegistry(b, 1, registry)

	if _, err := handler.HandleQuery("SELECT id, email_transform(email) AS clear_email FROM users"); err != nil {
		t.Fatal(err)
	}
	if b.query != "SELECT id,email AS clear_email FROM users" {
		t.Fatalf("backend query = %q", b.query)
	}
	if len(invoker.calls) != 1 || len(invoker.calls[0]) != 2 {
		t.Fatalf("invoker calls = %#v, want one call with two values", invoker.calls)
	}
	if got := b.response.Results[0].Rows[1][1]; got != "plain-2" {
		t.Fatalf("second result value = %v, want plain-2", got)
	}
}

func TestFunctionProjectionIndexAllowsDuplicateColumnNames(t *testing.T) {
	b := newTestBackend(
		[]string{"email", "email"},
		[][]interface{}{{"ciphertext", "unchanged"}},
	)
	registry := sqlfunc.NewRegistry()
	invoker := &testInvoker{result: []any{"plaintext"}}
	registerTestInvoker(t, registry, "email_transform", invoker)
	handler := NewHandlerWithFunctionRegistry(b, 1, registry)

	if _, err := handler.HandleQuery("SELECT email_transform(email) AS email, email FROM users"); err != nil {
		t.Fatal(err)
	}
	if got := b.response.Results[0].Rows[0]; got[0] != "plaintext" || got[1] != "unchanged" {
		t.Fatalf("result row = %#v, want only column index 0 transformed", got)
	}
}

func TestPreparedStatementReusesParsedASTAndConfiguredInvoker(t *testing.T) {
	b := newTestBackend(
		[]string{"id", "email"},
		[][]interface{}{{1, "ciphertext"}},
	)
	registry := sqlfunc.NewRegistry()
	invoker := &testInvoker{result: []any{"plaintext"}}
	registerTestInvoker(t, registry, "email_transform", invoker)
	handler := NewHandlerWithFunctionRegistry(b, 1, registry)
	query := "SELECT id, email_transform(email) FROM users WHERE id = ?"

	params, columns, stmtContext, err := handler.HandleStmtPrepare(query)
	if err != nil {
		t.Fatal(err)
	}
	if params != 1 || columns != 2 {
		t.Fatalf("prepare returned params=%d columns=%d", params, columns)
	}
	parsed, ok := stmtContext.(*sql.ParseResult)
	if !ok {
		t.Fatalf("statement context type = %T, want *sql.ParseResult", stmtContext)
	}
	if _, err := handler.HandleStmtExecute(parsed, query, []interface{}{1}); err != nil {
		t.Fatal(err)
	}
	if b.query != "SELECT id,email FROM users WHERE id=?" {
		t.Fatalf("backend query = %q", b.query)
	}
	if len(invoker.calls) != 1 || invoker.calls[0][0] != "ciphertext" {
		t.Fatalf("invoker calls = %#v", invoker.calls)
	}
}

func TestDifferentConfiguredFunctionsUseTheirOwnInvokers(t *testing.T) {
	b := newTestBackend(
		[]string{"clear_email", "clear_phone"},
		[][]interface{}{{"enc-email", "enc-phone"}},
	)
	registry := sqlfunc.NewRegistry()
	emailInvoker := &testInvoker{result: []any{"plain-email"}}
	phoneInvoker := &testInvoker{result: []any{"plain-phone"}}
	registerTestInvoker(t, registry, "email_transform", emailInvoker)
	registerTestInvoker(t, registry, "phone_transform", phoneInvoker)
	handler := NewHandlerWithFunctionRegistry(b, 1, registry)

	if _, err := handler.HandleQuery(
		"SELECT email_transform(email) AS clear_email, phone_transform(phone) AS clear_phone FROM users",
	); err != nil {
		t.Fatal(err)
	}
	if len(emailInvoker.calls) != 1 || len(phoneInvoker.calls) != 1 {
		t.Fatalf("invoker call counts = email:%d phone:%d", len(emailInvoker.calls), len(phoneInvoker.calls))
	}
	if got := b.response.Results[0].Rows[0]; got[0] != "plain-email" || got[1] != "plain-phone" {
		t.Fatalf("result row = %#v", got)
	}
}

func TestSQLSelectLimitCanBeSetAndResetToDefault(t *testing.T) {
	rows := [][]interface{}{{1, "one"}, {2, "two"}, {3, "three"}}
	b := newTestBackend([]string{"id", "value"}, rows)
	handler := NewHandler(b, 1)

	if _, err := handler.HandleQuery("SET sql_select_limit=2"); err != nil {
		t.Fatal(err)
	}
	result, err := handler.HandleQuery("SELECT id, value FROM items")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(result.Resultset.RowDatas); got != 2 {
		t.Fatalf("limited row count = %d, want 2", got)
	}
	if !strings.HasSuffix(strings.ToLower(b.query), "limit 2") {
		t.Fatalf("backend query = %q, want an appended LIMIT 2", b.query)
	}

	if _, err := handler.HandleQuery("SET sql_select_limit=0"); err != nil {
		t.Fatal(err)
	}
	result, err = handler.HandleQuery("SELECT @@SESSION.tx_read_only")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(result.Resultset.RowDatas); got != 0 {
		t.Fatalf("zero-limit row count = %d, want 0", got)
	}

	b.response = newTestBackend([]string{"id", "value"}, rows).response
	if _, err := handler.HandleQuery("SET sql_select_limit=DEFAULT"); err != nil {
		t.Fatal(err)
	}
	result, err = handler.HandleQuery("SELECT id, value FROM items")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(result.Resultset.RowDatas); got != 3 {
		t.Fatalf("default row count = %d, want 3", got)
	}
}

func TestSelectQueryFetchesRowsAcrossBackendPages(t *testing.T) {
	tests := []struct {
		name        string
		setLimit    bool
		prepared    bool
		query       string
		wantQueries int
	}{
		{
			name:        "session limit without SQL limit",
			setLimit:    true,
			query:       "SELECT id, value FROM items",
			wantQueries: 3,
		},
		{
			name:        "SQL limit larger than backend maximum",
			query:       "SELECT id, value FROM items LIMIT 5",
			wantQueries: 3,
		},
		{
			name:        "prepared SQL limit larger than backend maximum",
			prepared:    true,
			query:       "SELECT id, value FROM items LIMIT ?",
			wantQueries: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows := [][]interface{}{{1, "one"}, {2, "two"}, {3, "three"}, {4, "four"}, {5, "five"}}
			b := &testBackend{maxSelectLimit: 2}
			b.execute = func(req *backend.SQLRequest) (*backend.SQLResponse, error) {
				if strings.Contains(req.SQL, "LIMIT ?") {
					return &backend.SQLResponse{Success: true, Results: []*backend.QueryResult{{
						Columns: []string{"id", "value"},
						Types:   []string{"int", "varchar"},
					}}}, nil
				}
				limitClause := req.SQL[strings.LastIndex(req.SQL, "LIMIT ")+len("LIMIT "):]
				parts := strings.Split(limitClause, ",")
				offset, count := 0, 0
				var err error
				if len(parts) == 1 {
					count, err = strconv.Atoi(parts[0])
				} else {
					offset, err = strconv.Atoi(parts[0])
					if err == nil {
						count, err = strconv.Atoi(parts[1])
					}
				}
				if err != nil {
					return nil, err
				}
				end := min(offset+count, len(rows))
				pageRows := [][]interface{}{}
				if offset < len(rows) {
					pageRows = rows[offset:end]
				}
				return &backend.SQLResponse{Success: true, Results: []*backend.QueryResult{{
					Columns: []string{"id", "value"},
					Types:   []string{"int", "varchar"},
					Rows:    pageRows,
				}}}, nil
			}
			handler := NewHandler(b, 1)

			if tt.setLimit {
				if _, err := handler.HandleQuery("SET sql_select_limit=5"); err != nil {
					t.Fatal(err)
				}
			}
			var resultRowCount int
			if tt.prepared {
				_, _, stmtContext, prepareErr := handler.HandleStmtPrepare(tt.query)
				if prepareErr != nil {
					t.Fatal(prepareErr)
				}
				result, err := handler.HandleStmtExecute(stmtContext, tt.query, []interface{}{5})
				if err != nil {
					t.Fatal(err)
				}
				resultRowCount = len(result.Resultset.RowDatas)
			} else {
				result, err := handler.HandleQuery(tt.query)
				if err != nil {
					t.Fatal(err)
				}
				resultRowCount = len(result.Resultset.RowDatas)
			}
			if got := resultRowCount; got != len(rows) {
				t.Fatalf("returned row count = %d, want %d", got, len(rows))
			}
			if got := len(b.queries); got != tt.wantQueries {
				t.Fatalf("backend calls = %d, want %d; queries: %v", got, tt.wantQueries, b.queries)
			}
		})
	}
}
