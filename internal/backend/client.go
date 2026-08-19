package backend

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"time"

	"sql-proxy/internal/config"
)

// ------------------------------------------------------------------
// 对外兼容接口：Request / Response（保持 handler.go 无需修改）
// ------------------------------------------------------------------

type SQLRequest struct {
	SQL          string        `json:"sql"`
	Args         []interface{} `json:"args,omitempty"`
	InstanceName string        `json:"instance_name,omitempty"`
	Database     string        `json:"database,omitempty"`
	MaxRows      int           `json:"max_rows,omitempty"`
	TimeoutMs    int           `json:"timeout_ms,omitempty"`
}

type SQLResponse struct {
	Success      bool           `json:"success"`
	Error        string         `json:"error,omitempty"`
	Results      []*QueryResult `json:"results,omitempty"`
	RowCount     int64          `json:"row_count,omitempty"`
	LastInsertID int64          `json:"last_insert_id,omitempty"`
}

type QueryResult struct {
	Columns []string        `json:"columns"`
	Types   []string        `json:"types"`
	Rows    [][]interface{} `json:"rows"`
}

// ------------------------------------------------------------------
// 元数据接口的结构
// ------------------------------------------------------------------

type DBInstance struct {
	ID           int    `json:"id"`
	Type         string `json:"type"`
	DBType       string `json:"db_type"`
	InstanceName string `json:"instance_name"`
}

// ------------------------------------------------------------------
// Client
// ------------------------------------------------------------------

type Client interface {
	Execute(ctx context.Context, req *SQLRequest) (*SQLResponse, error)

	ListDatabases(ctx context.Context, instanceName string) ([]string, error)
}

func NewClient(cfg *config.BackendConfig) Client {
	jar, _ := cookiejar.New(nil)
	return &sqlParaClient{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: time.Duration(cfg.Timeout) * time.Second,
			Jar:     jar,
		},
		cookieJar: jar,
	}
}
