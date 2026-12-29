package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"sql-proxy/internal/config"
	"sql-proxy/internal/store"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	sqlpara "github.com/tablebird/go-sqlpara-sdk"
)

type memoryCookieStore struct {
	mu    sync.Mutex
	data  map[string][]byte
	ttl   time.Duration
	delet int
}

func (s *memoryCookieStore) Get(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[key]
	return v, ok, nil
}

func (s *memoryCookieStore) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		s.data = map[string][]byte{}
	}
	s.data[key] = value
	s.ttl = ttl
	return nil
}

func (s *memoryCookieStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	s.delet++
	return nil
}

func TestSDKAdapterHeadersAuthAndCapabilities(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]http.Header{}
	bodies := map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Method+" "+r.URL.Path] = r.Header.Clone()
		mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /login/":
			http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "csrf-1"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>login</html>"))
		case "POST /authenticate/":
			_ = r.ParseForm()
			if r.Form.Get("username") != "u1" || r.Form.Get("password") != "p1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "sess-1"})
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":null}`))
		case "GET /group/user_all_instances/":
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":[{"id":200,"type":"master","db_type":"mysql","instance_name":"inst-a"}]}`))
		case "GET /instance/instance_resource/":
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":["db1","db2"]}`))
		case "POST /query/":
			_ = r.ParseForm()
			bodies["query"] = r.Form.Get("sql_content")
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":{"column_list":["id"],"column_type":["STRING"],"rows":[["1"]],"affected_rows":1}}`))
		case "POST /api/v1/workflow/sqlcheck/":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			bodies["sqlcheck"] = mustJSON(t, b)
			_, _ = w.Write([]byte(`{"is_execute":false,"checked":"ok","warning_count":0,"error_count":0,"rows":[]}`))
		case "POST /api/v1/workflow/":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			bodies["workflow"] = mustJSON(t, b)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":99,"workflow_id":99,"workflow":{"id":99,"workflow_name":"wf"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.BackendConfig{
		BaseURL:           srv.URL,
		Username:          "u1",
		Password:          "p1",
		Timeout:           10,
		AuthReuseInterval: 30 * time.Minute,
		Headers:           map[string]string{"X-Custom-Header": "v1"},
	}
	cache := &memoryCookieStore{}
	sdk, err := newSDKClient(cfg, cache)
	require.NoError(t, err)
	c := &sqlParaClient{cfg: cfg, sdk: sdk}
	ctx := context.Background()

	// 会话建立：自动 GET /login/ 取 CSRF，再 POST /authenticate/
	require.NoError(t, sdk.EnsureSession(ctx))
	require.Contains(t, cache.data, cookieStoreKey(cfg))
	sess, err := sqlpara.DecodeWebSession(string(cache.data[cookieStoreKey(cfg)]))
	require.NoError(t, err)
	require.Equal(t, "sess-1", sess.SessionID)
	require.Equal(t, "csrf-1", sess.CSRFToken)
	require.Equal(t, 30*time.Minute, cache.ttl)

	// ListDatabases (Web API)
	dbs, err := c.ListDatabases(ctx, "inst-a")
	require.NoError(t, err)
	require.Equal(t, []string{"db1", "db2"}, dbs)

	// Execute (Web API)：走 SDK Web().Query()
	execResp, err := c.Execute(ctx, &SQLRequest{InstanceName: "inst-a", Database: "db1", SQL: "select 1"})
	require.NoError(t, err)
	require.True(t, execResp.Success)
	require.Equal(t, int64(1), execResp.RowCount)
	require.Len(t, execResp.Results, 1)
	require.Equal(t, []string{"id"}, execResp.Results[0].Columns)
	require.Equal(t, [][]interface{}{{"1"}}, execResp.Results[0].Rows)
	require.Equal(t, "select 1", bodies["query"])

	// PreSubmit (REST API via Web session)
	meta := map[string]any{
		"db_name": "db1", "instance_id": "200", "workflow_name": "wf", "group_id": "3",
	}
	require.NoError(t, c.PreSubmit(ctx, &SQLRequest{Metadata: meta, SQL: "update t set a=1"}))
	require.JSONEq(t, `{"db_name":"db1","full_sql":"update t set a=1","instance_id":200}`, bodies["sqlcheck"])

	// Submit (REST API via Web session)
	submitResp, err := c.Submit(ctx, &SQLRequest{Metadata: meta, SQL: "update t set a=1"})
	require.NoError(t, err)
	require.True(t, submitResp.Success)
	require.Contains(t, submitResp.Message, `"workflow_name":"wf"`)
	require.Contains(t, bodies["workflow"], `"instance":"200"`)
	require.Contains(t, bodies["workflow"], `"sql_content":"update t set a=1"`)

	// 校验请求头（UA/Accept/X-Requested-With/Origin/Referer/X-CSRFToken/自定义头）
	mu.Lock()
	defer mu.Unlock()
	for key, h := range seen {
		require.Equal(t, "Mozilla/5.0 sql-proxy/1.0", h.Get("User-Agent"), key)
		require.Equal(t, "application/json, text/javascript, */*; q=0.01", h.Get("Accept"), key)
		require.Equal(t, "XMLHttpRequest", h.Get("X-Requested-With"), key)
		require.Equal(t, srv.URL, h.Get("Origin"), key)
		require.True(t, strings.HasPrefix(h.Get("Referer"), srv.URL), key)
		require.Equal(t, "v1", h.Get("X-Custom-Header"), key)
		// SDK 仅对非安全方法（POST 等）附加 X-CSRFToken；GET 无需 CSRF。
		if strings.HasPrefix(key, "POST ") {
			require.Equal(t, "csrf-1", h.Get("X-CSRFToken"), key)
		} else {
			require.Empty(t, h.Get("X-CSRFToken"), key)
		}
	}
	require.Equal(t, srv.URL+"/login/", seen["GET /login/"].Get("Referer"))
	require.Equal(t, srv.URL+"/query/", seen["POST /query/"].Get("Referer"))
	require.Equal(t, "sessionid=sess-1; csrftoken=csrf-1", seen["POST /query/"].Get("Cookie"))
}

func TestSDKAdapterSQLCheckHTTPErrorNotIgnored(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /login/":
			http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "csrf-1"})
		case "POST /authenticate/":
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "sess-1"})
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":null}`))
		case "GET /group/user_all_instances/":
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":[]}`))
		case "POST /api/v1/workflow/sqlcheck/":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":["不存在该实例：999"]}`))
		}
	}))
	defer srv.Close()

	cfg := &config.BackendConfig{BaseURL: srv.URL, Username: "u1", Password: "p1", Timeout: 10}
	sdk, err := newSDKClient(cfg, nil)
	require.NoError(t, err)
	c := &sqlParaClient{cfg: cfg, sdk: sdk}
	err = c.PreSubmit(context.Background(), &SQLRequest{
		Metadata: map[string]any{"db_name": "db1", "instance_id": "999"},
		SQL:      "update t set a=1",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "不存在该实例")
}

func TestSDKAdapterWorkflowCreateHTTPErrorShowsRealReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /login/":
			http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: "csrf-1"})
		case "POST /authenticate/":
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "sess-1"})
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":null}`))
		case "GET /group/user_all_instances/":
			_, _ = w.Write([]byte(`{"status":0,"msg":"ok","data":[]}`))
		case "POST /api/v1/workflow/":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"workflow":["group_id 不存在"],"sql_content":["SQL 内容不能为空"]}`))
		}
	}))
	defer srv.Close()

	cfg := &config.BackendConfig{BaseURL: srv.URL, Username: "u1", Password: "p1", Timeout: 10}
	sdk, err := newSDKClient(cfg, nil)
	require.NoError(t, err)
	c := &sqlParaClient{cfg: cfg, sdk: sdk}
	_, err = c.Submit(context.Background(), &SQLRequest{
		Metadata: map[string]any{
			"db_name": "db1", "instance_id": "1", "workflow_name": "wf", "group_id": "bad",
		},
		SQL: "INSERT INTO t VALUES (1)",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "group_id 不存在")
	require.Contains(t, err.Error(), "SQL 内容不能为空")
	require.NotContains(t, err.Error(), "msg=Bad Request")
}

func TestLoadCachedCookieCompatibility(t *testing.T) {
	cfg := &config.BackendConfig{BaseURL: "https://sqlpara.example.com", Username: "u1"}
	cs := &memoryCookieStore{data: map[string][]byte{}}

	// 新格式
	want := (sqlpara.WebSession{SessionID: "s1", CSRFToken: "c1"}).Encode()
	require.NoError(t, cs.Set(context.Background(), cookieStoreKey(cfg), []byte(want), time.Minute))
	got, err := loadCachedCookie(context.Background(), cfg, cs)
	require.NoError(t, err)
	require.Equal(t, want, got)

	// 旧版 []*http.Cookie JSON 格式
	legacy := `[{"Name":"sessionid","Value":"s2"},{"Name":"csrftoken","Value":"c2"}]`
	require.NoError(t, cs.Set(context.Background(), cookieStoreKey(cfg), []byte(legacy), time.Minute))
	got, err = loadCachedCookie(context.Background(), cfg, cs)
	require.NoError(t, err)
	require.Equal(t, (sqlpara.WebSession{SessionID: "s2", CSRFToken: "c2"}).Encode(), got)

	// 无缓存 / 空 store
	cs2 := &memoryCookieStore{}
	got, err = loadCachedCookie(context.Background(), cfg, cs2)
	require.NoError(t, err)
	require.Empty(t, got)
	got, err = loadCachedCookie(context.Background(), cfg, nil)
	require.NoError(t, err)
	require.Empty(t, got)

	// 损坏的缓存被清理
	require.NoError(t, cs.Set(context.Background(), cookieStoreKey(cfg), []byte("not-json"), time.Minute))
	_, err = loadCachedCookie(context.Background(), cfg, cs)
	require.Error(t, err)
	require.Equal(t, 1, cs.delet)

	var _ store.CookieStore = cs
}

func TestLogSDKErrorIncludesResponseBodyAndSafeMetadata(t *testing.T) {
	var buf bytes.Buffer
	logger := logrus.StandardLogger()
	origOut, origFormatter, origLevel := logger.Out, logger.Formatter, logger.GetLevel()
	logger.SetOutput(&buf)
	logger.SetFormatter(&logrus.JSONFormatter{})
	logger.SetLevel(logrus.ErrorLevel)
	defer func() {
		logger.SetOutput(origOut)
		logger.SetFormatter(origFormatter)
		logger.SetLevel(origLevel)
	}()

	body := `{"workflow":["group_id 不存在"]}`
	err := &sqlpara.APIError{
		HTTPStatus: http.StatusBadRequest,
		Path:       "/api/v1/workflow/",
		Msg:        "Bad Request",
		Body:       body,
	}
	logSDKError("workflow_create", "INSERT INTO t VALUES (1)", map[string]any{
		"db_name":   "db1",
		"group_id":  "g1",
		"password":  "secret",
		"sessionid": "sess-1",
	}, err)

	var entry map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	require.Equal(t, "error", entry["level"])
	require.Equal(t, "workflow_create", entry["stage"])
	require.Equal(t, float64(400), entry["http_status"])
	require.Equal(t, "/api/v1/workflow/", entry["path"])
	require.Equal(t, body, entry["response_body"])
	require.Contains(t, entry["error"], "Bad Request")

	meta, ok := entry["metadata"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "db1", meta["db_name"])
	require.Equal(t, "g1", meta["group_id"])
	require.NotContains(t, meta, "password")
	require.NotContains(t, meta, "sessionid")
	require.NotContains(t, buf.String(), "secret")
	require.NotContains(t, buf.String(), "sess-1")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}
