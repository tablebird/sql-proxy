package sqlfunc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxResponseSize = 16 << 20

type Webhook struct {
	url     string
	client  *http.Client
	headers map[string]string
}

type request struct {
	Values []any `json:"values"`
}

type response struct {
	Values []any `json:"values"`
}

func NewWebhook(endpoint string, timeout time.Duration, headers map[string]string) (*Webhook, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil, nil
	}
	parsed, err := url.ParseRequestURI(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid webhook URL: %w", err)
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return nil, fmt.Errorf("webhook URL must use HTTPS")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	headerCopy := make(map[string]string, len(headers))
	for key, value := range headers {
		headerCopy[key] = value
	}
	return &Webhook{
		url:     endpoint,
		client:  &http.Client{Timeout: timeout},
		headers: headerCopy,
	}, nil
}

func (w *Webhook) Invoke(ctx context.Context, values []any) ([]any, error) {
	if w == nil {
		return nil, fmt.Errorf("webhook is not configured")
	}
	if len(values) == 0 {
		return []any{}, nil
	}

	body, err := json.Marshal(request{Values: values})
	if err != nil {
		return nil, fmt.Errorf("encode webhook request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range w.headers {
		req.Header.Set(key, value)
	}

	resp, err := w.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("invoke webhook: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}

	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("read webhook response: %w", err)
	}
	if len(responseBody) > maxResponseSize {
		return nil, fmt.Errorf("webhook response exceeds %d bytes", maxResponseSize)
	}

	var result response
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return nil, fmt.Errorf("decode webhook response: %w", err)
	}
	if len(result.Values) != len(values) {
		return nil, fmt.Errorf("webhook returned %d values for %d inputs", len(result.Values), len(values))
	}
	return result.Values, nil
}
