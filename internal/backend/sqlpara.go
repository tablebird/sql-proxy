package backend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sql-proxy/internal/config"
	"sql-proxy/internal/store"

	"github.com/sirupsen/logrus"
	sqlpara "github.com/tablebird/go-sqlpara-sdk"
)

// ------------------------------------------------------------------
// sqlpara 平台响应结构
// ------------------------------------------------------------------

// checkRow 仅保留 sqlcheck 错误提示所需字段。
type checkRow struct {
	Errlevel     int64  `json:"errlevel"`
	Errormessage string `json:"errormessage"`
	SQL          string `json:"sql"`
}

type sqlSubmitResponse struct {
	Workflow json.RawMessage `json:"workflow"` // workflow原始json，动态结构
}

// sqlParaClient 通过 go-sqlpara-sdk 调用服务端；SDK 负责认证、Cookie/CSRF、
// 会话自愈与请求头注入，本结构只做 sql-proxy 业务语义与响应结构的适配。
type sqlParaClient struct {
	cfg    *config.BackendConfig
	sdk    *sqlpara.Client
	sdkErr error
}

// newSQLParaClient 构造 sqlpara 平台后端实现：凭证与 Cookie 缓存通过 Hooks 注入，
// UA 等请求头与代理通过 Settings 注入，会话授权与自愈完全交给 SDK。
func newSQLParaClient(cfg *config.BackendConfig) *sqlParaClient {
	cookieStore := store.NewRedisCookieStore()
	sdk, err := newSDKClient(cfg, cookieStore)
	if err != nil {
		logrus.WithError(err).Error("init go-sqlpara-sdk client failed")
	}
	return &sqlParaClient{
		cfg:    cfg,
		sdk:    sdk,
		sdkErr: err,
	}
}

func newSDKClient(cfg *config.BackendConfig, cookieStore store.CookieStore) (*sqlpara.Client, error) {
	baseURL := strings.TrimRight(cfg.BaseURL, "/")

	// 保留 sql-proxy 原有出站请求头（Referer 由传输层按当前请求 URL 动态设置）；
	// cfg.Headers 可覆盖其中任一项。
	headers := map[string]string{
		"User-Agent":       "Mozilla/5.0 sql-proxy/1.0",
		"Accept":           "application/json, text/javascript, */*; q=0.01",
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           baseURL,
	}
	for k, v := range cfg.Headers {
		headers[k] = v
	}

	settings := sqlpara.Settings{
		BaseURL:    baseURL,
		AccountKey: cfg.Username,
		Headers:    headers,
		Transport:  newProxyTransport(cfg.ProxyUrl),
	}
	if cfg.Timeout > 0 {
		settings.Timeout = fmt.Sprintf("%ds", cfg.Timeout)
	}
	if cfg.AuthReuseInterval > 0 {
		settings.CookieTTL = cfg.AuthReuseInterval.String()
	}

	return sqlpara.New(sqlpara.Options{
		ID:       "sql-proxy",
		Settings: settings,
		Mode:     sqlpara.AuthModeWeb, // Web 授权：可同时调用 Web API 与 REST API
		SyncHooks: sqlpara.SyncHooks{
			Credential: func(context.Context, string) (sqlpara.Credential, error) {
				return sqlpara.Credential{Username: cfg.Username, Password: cfg.Password}, nil
			},
			LoadCookie: func(ctx context.Context, _, _ string) (string, error) {
				return loadCachedCookie(ctx, cfg, cookieStore)
			},
			SaveCookie: func(ctx context.Context, _, _, cookie string, ttl time.Duration) error {
				if cookieStore == nil {
					return nil
				}
				return cookieStore.Set(ctx, cookieStoreKey(cfg), []byte(cookie), ttl)
			},
		},
	})
}

func (c *sqlParaClient) checkSDK() error {
	if c.sdk == nil {
		if c.sdkErr != nil {
			return c.sdkErr
		}
		return errors.New("sqlpara sdk client is not initialized")
	}
	return nil
}

// 会话登录、Cookie/CSRF 与失效自愈均由 go-sqlpara-sdk 内部完成。

// PreSubmit 调用 REST /api/v1/workflow/sqlcheck/ 预检 SQL。
func (c *sqlParaClient) PreSubmit(ctx context.Context, req *SQLRequest) error {
	if err := c.checkSDK(); err != nil {
		return err
	}
	metadata := req.Metadata
	if metadata == nil {
		return errors.New("metadata is empty")
	}
	dbName, dbOk := metadata["db_name"].(string)
	instanceIDStr, idOk := metadata["instance_id"].(string)
	if !dbOk || !idOk || dbName == "" || instanceIDStr == "" {
		return errors.New("[db/instance_id] is empty or type not string")
	}
	instanceID, err := strconv.Atoi(instanceIDStr)
	if err != nil {
		return fmt.Errorf("invalid instance_id %q: %w", instanceIDStr, err)
	}

	// SDK 对 HTTP >= 400 直接返回 APIError，避免审核失败被误判为通过。
	res, err := c.sdk.REST().WorkflowSQLCheck(ctx, instanceID, dbName, req.InterpolateSQL())
	if err != nil {
		logSDKError("sqlcheck", req.InterpolateSQL(), req.Metadata, err)
		return err
	}
	if res.ErrorCount > 0 {
		var rows []checkRow
		if err := json.Unmarshal(res.Rows, &rows); err != nil {
			return fmt.Errorf("parse sqlcheck rows: %w", err)
		}
		msgs := make([]string, 0, res.ErrorCount)
		for _, item := range rows {
			if item.Errlevel > 1 {
				msgs = append(msgs, fmt.Sprintf("[%s] %s", item.SQL, item.Errormessage))
			}
		}
		return fmt.Errorf("SQL syntax error: %s", strings.Join(msgs, "\n"))
	}
	return nil
}

// Submit 调用 REST /api/v1/workflow/ 提交上线工单。
func (c *sqlParaClient) Submit(ctx context.Context, req *SQLRequest) (*SQLResponse, error) {
	if err := c.checkSDK(); err != nil {
		return nil, err
	}
	metadata := req.Metadata
	if metadata == nil {
		return nil, errors.New("metadata is empty")
	}
	dbName, dbOk := metadata["db_name"].(string)
	instanceID, idOk := metadata["instance_id"].(string)
	workflowName, workflowOk := metadata["workflow_name"].(string)
	groupID, groupOk := metadata["group_id"].(string)
	isBackup, _ := metadata["is_backup"].(bool)
	runDateStart, _ := metadata["run_date_start"].(string)
	runDateEnd, _ := metadata["run_date_end"].(string)
	if !dbOk || !idOk || !workflowOk || !groupOk || dbName == "" || instanceID == "" || workflowName == "" || groupID == "" {
		return nil, errors.New("[db/instance_id/workflow_name/group_id] is empty or type not string")
	}
	workflow := map[string]any{
		"workflow_name":  workflowName,
		"group_id":       groupID,
		"db_name":        dbName,
		"is_backup":      isBackup,
		"instance":       instanceID,
		"run_date_start": runDateStart,
		"run_date_end":   runDateEnd,
	}
	raw, err := c.sdk.REST().WorkflowCreate(ctx, sqlpara.RESTWorkflowContent{
		SQLContent: req.InterpolateSQL(),
		Workflow:   workflow,
	})
	if err != nil {
		logSDKError("workflow_create", req.InterpolateSQL(), req.Metadata, err)
		return nil, err
	}
	var resp sqlSubmitResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("parse response: %w, body: %s", err, truncateString(string(raw), 500))
	}
	return &SQLResponse{
		Success: true,
		Message: string(resp.Workflow),
	}, nil
}

// Execute 调用 Web API POST /query/ 执行查询。
func (c *sqlParaClient) Execute(ctx context.Context, req *SQLRequest) (*SQLResponse, error) {
	if err := c.checkSDK(); err != nil {
		return nil, err
	}
	sql := req.InterpolateSQL()
	logrus.Debugf("sending SQL to /query/: %s", truncateString(sql, 200))

	rs, err := c.sdk.Web().Query(ctx, sqlpara.QueryRequest{
		InstanceName: req.InstanceName,
		DBName:       req.Database,
		SQLContent:   sql,
	})
	if err != nil {
		logSDKError("query", sql, nil, err)
		return nil, err
	}

	resp := &SQLResponse{
		Success:  true,
		RowCount: int64(rs.AffectedRows),
	}
	if rs.Error != nil && *rs.Error != "" {
		resp.Success = false
		resp.Message = *rs.Error
	}
	if len(rs.ColumnList) > 0 || len(rs.Rows) > 0 {
		resp.Results = []*QueryResult{{
			Columns: rs.ColumnList,
			Types:   rs.ColumnType,
			Rows:    rs.Rows,
		}}
	}
	return resp, nil
}

// ------------------------------------------------------------------
// 数据库列表
// ------------------------------------------------------------------

func (c *sqlParaClient) ListDatabases(ctx context.Context, instanceName string) ([]string, error) {
	if err := c.checkSDK(); err != nil {
		return nil, err
	}
	dbs, err := c.sdk.Web().Databases(ctx, instanceName)
	if err != nil {
		logSDKError("databases", "", map[string]any{"instance_name": instanceName}, err)
		return nil, err
	}
	return dbs, nil
}

func (c *sqlParaClient) MaxSelectLimit() uint64 {
	return c.cfg.MaxSelectLimit
}

// ------------------------------------------------------------------
// Cookie 缓存：保持原有 Redis key 与旧格式兼容
// ------------------------------------------------------------------

func cookieStoreKey(cfg *config.BackendConfig) string {
	sum := sha256.Sum256([]byte(cfg.BaseURL + "\x00" + cfg.Username))
	return "sql-proxy:sqlpara:cookie:" + hex.EncodeToString(sum[:])
}

func loadCachedCookie(ctx context.Context, cfg *config.BackendConfig, cs store.CookieStore) (string, error) {
	if cs == nil {
		return "", nil
	}
	key := cookieStoreKey(cfg)
	data, found, err := cs.Get(ctx, key)
	if err != nil || !found {
		return "", err
	}
	raw := strings.TrimSpace(string(data))
	if raw == "" {
		return "", nil
	}
	// SDK 标准格式："sessionid=...; csrftoken=..."
	if sess, err := sqlpara.DecodeWebSession(raw); err == nil {
		return sess.Encode(), nil
	}
	// 兼容 sql-proxy 旧版缓存：JSON 序列化的 []*http.Cookie
	var cookies []*http.Cookie
	if err := json.Unmarshal(data, &cookies); err != nil {
		_ = cs.Delete(ctx, key)
		return "", err
	}
	var sess sqlpara.WebSession
	for _, ck := range cookies {
		switch ck.Name {
		case "sessionid":
			sess.SessionID = ck.Value
		case "csrftoken":
			sess.CSRFToken = ck.Value
		}
	}
	if sess.SessionID == "" {
		_ = cs.Delete(ctx, key)
		return "", errors.New("sqlpara: cached cookies missing sessionid")
	}
	logrus.Debug("migrated legacy sqlpara cookie cache to WebSession format")
	return sess.Encode(), nil
}

// ------------------------------------------------------------------
// 传输层包装：代理 + 保留 sql-proxy 的动态 Referer
// CSRF 由 SDK 按 HTTP 方法自动附加，此处不再缓存或补发 X-CSRFToken。
// ------------------------------------------------------------------

type sqlparaTransport struct {
	base http.RoundTripper
}

func newProxyTransport(proxyURL string) http.RoundTripper {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	if proxyURL != "" {
		u, err := url.Parse(proxyURL)
		if err != nil {
			logrus.WithError(err).Error("Failed to parse proxy URL")
		} else {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	return &sqlparaTransport{base: tr}
}

func (t *sqlparaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	// 与原实现一致：Referer 为当前请求完整 URL。
	r.Header.Set("Referer", r.URL.String())
	return t.base.RoundTrip(r)
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// logSDKError 记录 SDK 调用失败的完整上下文。DRF 400 的字段级错误通常只在
// APIError.Body 中，而 APIError.Error() 仅含 msg（如 "Bad Request"），
// 因此单独输出 Body 及请求参数以便定位。
// metadata 仅记录白名单字段，避免泄露凭证或 Cookie。
func logSDKError(stage, sql string, metadata map[string]any, err error) {
	if err == nil {
		return
	}
	fields := logrus.Fields{
		"stage": stage,
		"error": err.Error(),
	}
	if sql != "" {
		fields["sql"] = truncateString(sql, 500)
	}
	if len(metadata) > 0 {
		safe := make(map[string]any)
		for _, k := range []string{
			"db_name", "instance_id", "instance_name", "workflow_name",
			"group_id", "is_backup", "run_date_start", "run_date_end",
		} {
			if v, ok := metadata[k]; ok {
				safe[k] = v
			}
		}
		if len(safe) > 0 {
			fields["metadata"] = safe
		}
	}
	var apiErr *sqlpara.APIError
	if errors.As(err, &apiErr) {
		fields["http_status"] = apiErr.HTTPStatus
		fields["api_status"] = apiErr.Status
		fields["api_msg"] = apiErr.Msg
		fields["path"] = apiErr.Path
		if apiErr.Body != "" {
			fields["response_body"] = apiErr.Body
		}
	}
	logrus.WithFields(fields).Error("sqlpara request failed")
}
