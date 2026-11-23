package sqlfunc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestWebhookInvokeSendsAndReceivesValuesInOrder(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("request method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}

		var request request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if !reflect.DeepEqual(request.Values, []any{"cipher-1", "cipher-2"}) {
			t.Errorf("request values = %#v", request.Values)
		}
		_ = json.NewEncoder(w).Encode(response{Values: []any{"plain-1", "plain-2"}})
	}))
	defer server.Close()

	webhook := &Webhook{url: server.URL, client: server.Client()}
	got, err := webhook.Invoke(context.Background(), []any{"cipher-1", "cipher-2"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []any{"plain-1", "plain-2"}) {
		t.Fatalf("processed values = %#v", got)
	}
}

func TestWebhookRejectsMismatchedResultLength(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response{Values: []any{"only-one"}})
	}))
	defer server.Close()

	webhook := &Webhook{url: server.URL, client: server.Client()}
	if _, err := webhook.Invoke(context.Background(), []any{"one", "two"}); err == nil {
		t.Fatal("expected an error for a mismatched response length")
	}
}

func TestNewWebhookRequiresHTTPS(t *testing.T) {
	if _, err := NewWebhook("http://transform.example.com", 0, nil); err == nil {
		t.Fatal("expected HTTP webhook URLs to be rejected")
	}
	webhook, err := NewWebhook("", 0, nil)
	if err != nil || webhook != nil {
		t.Fatalf("empty URL should disable the webhook, got webhook=%v err=%v", webhook, err)
	}
}
