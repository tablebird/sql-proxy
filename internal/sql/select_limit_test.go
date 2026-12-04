package sql

import (
	"strconv"
	"testing"
)

func TestApplySelectLimit(t *testing.T) {
	tests := []struct {
		name         string
		query        string
		maxRows      uint64
		wantQuery    string
		wantIsSelect bool
	}{
		{
			name:         "adds limit",
			query:        "SELECT * FROM users",
			maxRows:      5,
			wantQuery:    "SELECT * FROM users LIMIT 5",
			wantIsSelect: true,
		},
		{
			name:         "reduces larger existing limit",
			query:        "SELECT * FROM users LIMIT 20",
			maxRows:      5,
			wantQuery:    "SELECT * FROM users LIMIT 5",
			wantIsSelect: true,
		},
		{
			name:         "preserves smaller existing limit",
			query:        "SELECT * FROM users LIMIT 3",
			maxRows:      5,
			wantQuery:    "SELECT * FROM users LIMIT 3",
			wantIsSelect: true,
		},
		{
			name:         "leaves non-select unchanged",
			query:        "UPDATE users SET name = 'updated'",
			maxRows:      5,
			wantQuery:    "UPDATE users SET name='updated'",
			wantIsSelect: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed, err := ParseClientSQL(tt.query)
			if err != nil {
				t.Fatal(err)
			}
			gotQuery, gotIsSelect, err := ApplySelectLimit(parsed, tt.maxRows)
			if err != nil {
				t.Fatal(err)
			}
			if gotQuery != tt.wantQuery {
				t.Errorf("query = %q, want %q", gotQuery, tt.wantQuery)
			}
			if gotIsSelect != tt.wantIsSelect {
				t.Errorf("isSelect = %v, want %v", gotIsSelect, tt.wantIsSelect)
			}
		})
	}
}

func TestApplySelectLimitDoesNotMutateParsedStatement(t *testing.T) {
	parsed, err := ParseClientSQL("SELECT * FROM users")
	if err != nil {
		t.Fatal(err)
	}

	for _, limit := range []uint64{5, 10} {
		got, _, err := ApplySelectLimit(parsed, limit)
		if err != nil {
			t.Fatal(err)
		}
		want := "SELECT * FROM users LIMIT " + strconv.FormatUint(limit, 10)
		if got != want {
			t.Fatalf("query with limit %d = %q, want %q", limit, got, want)
		}
	}
}
