package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSQLFunctions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	data := []byte(`sql_functions:
  email_transform:
    url: "https://transform.example.com/email"
    timeout: 7
    headers:
      Authorization: "Bearer test-token"
`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Load(path); err != nil {
		t.Fatal(err)
	}

	got, ok := AppConfig.SQLFunctions["email_transform"]
	if !ok {
		t.Fatal("email_transform config was not loaded")
	}
	if got.URL != "https://transform.example.com/email" || got.Timeout != 7 ||
		got.Headers["authorization"] != "Bearer test-token" {
		t.Fatalf("loaded webhook config = %#v", got)
	}
}
