package backend

import (
	"context"

	"sql-proxy/internal/config"
	"sql-proxy/internal/sql"
)

// ------------------------------------------------------------------
// 对外通用契约：Request / Response / Client（不含具体平台实现）
// ------------------------------------------------------------------

type SQLRequest struct {
	SQL          string         `json:"sql"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	Args         []interface{}  `json:"args,omitempty"`
	InstanceName string         `json:"instance_name,omitempty"`
	Database     string         `json:"database,omitempty"`
	MaxRows      int            `json:"max_rows,omitempty"`
	TimeoutMs    int            `json:"timeout_ms,omitempty"`
}

func (r *SQLRequest) InterpolateSQL() string {
	if len(r.Args) > 0 {
		return sql.InterpolateSQL(r.SQL, r.Args)
	}
	return r.SQL
}

type SQLResponse struct {
	Success  bool           `json:"success"`
	Message  string         `json:"message,omitempty"`
	Results  []*QueryResult `json:"results,omitempty"`
	RowCount int64          `json:"row_count,omitempty"`
}

func (r *SQLResponse) Error() string {
	if r.Success {
		return ""
	}
	return r.Message
}

type QueryResult struct {
	Columns []string        `json:"columns"`
	Types   []string        `json:"types"`
	Rows    [][]interface{} `json:"rows"`
}

type Client interface {
	Execute(ctx context.Context, req *SQLRequest) (*SQLResponse, error)

	PreSubmit(ctx context.Context, req *SQLRequest) error

	Submit(ctx context.Context, req *SQLRequest) (*SQLResponse, error)

	ListDatabases(ctx context.Context, instanceName string) ([]string, error)

	// 后端支持的最大查询行数
	MaxSelectLimit() uint64
}

func NewClient(cfg *config.BackendConfig) Client {
	return newSQLParaClient(cfg)
}
