package sql

import (
	"strings"
	"testing"
)

func TestRewriteConfiguredFunctionsReusesParsedStatements(t *testing.T) {
	query := "SELECT id, email_transform(email) AS clear_email FROM users"
	parsed, err := ParseClientSQL(query)
	if err != nil {
		t.Fatal(err)
	}
	stmt := parsed.Statements[0]

	if err := RewriteConfiguredFunctions(parsed, []string{"email_transform"}); err != nil {
		t.Fatal(err)
	}
	if parsed.Statements[0] != stmt {
		t.Fatal("rewrite replaced the parsed statement instead of mutating the existing AST")
	}
	if strings.Contains(strings.ToLower(parsed.CleanSQL), "email_transform") {
		t.Fatalf("rewritten SQL still contains the configured function: %s", parsed.CleanSQL)
	}
	if len(parsed.FunctionProjections) != 1 ||
		parsed.FunctionProjections[0].Function != "email_transform" ||
		parsed.FunctionProjections[0].Index != 1 {
		t.Fatalf("function projections = %#v", parsed.FunctionProjections)
	}
}

func TestRewriteConfiguredFunctionsSupportsMultipleNames(t *testing.T) {
	parsed, err := ParseClientSQL("SELECT email_transform(email) AS email_text, phone_transform(phone) AS phone_text FROM users")
	if err != nil {
		t.Fatal(err)
	}
	if err := RewriteConfiguredFunctions(parsed, []string{"email_transform", "phone_transform"}); err != nil {
		t.Fatal(err)
	}
	if len(parsed.FunctionProjections) != 2 {
		t.Fatalf("function projection count = %d, want 2", len(parsed.FunctionProjections))
	}
	if parsed.FunctionProjections[0].Function != "email_transform" ||
		parsed.FunctionProjections[0].Index != 0 ||
		parsed.FunctionProjections[1].Function != "phone_transform" ||
		parsed.FunctionProjections[1].Index != 1 {
		t.Fatalf("function projections = %#v", parsed.FunctionProjections)
	}
}

func TestRewriteConfiguredFunctionsLeavesUnconfiguredCallsAlone(t *testing.T) {
	query := "SELECT custom_db_function(email) FROM users"
	parsed, err := ParseClientSQL(query)
	if err != nil {
		t.Fatal(err)
	}
	if err := RewriteConfiguredFunctions(parsed, []string{"email_transform"}); err != nil {
		t.Fatal(err)
	}
	if len(parsed.FunctionProjections) != 0 || !strings.Contains(strings.ToLower(parsed.CleanSQL), "custom_db_function") {
		t.Fatalf("unconfigured SQL function was changed: %#v", parsed)
	}
}

func TestRewriteConfiguredFunctionsRejectsUnsupportedUsage(t *testing.T) {
	tests := []string{
		"SELECT email_transform(CONCAT(email, '!')) FROM users",
		"SELECT email_transform(email) FROM users WHERE email_transform(email) <> ''",
		"UPDATE users SET email = email_transform(email)",
		"SELECT email_transform(email) FROM users; SELECT id FROM users",
		"SELECT *, email_transform(email) FROM users",
	}
	for _, query := range tests {
		parsed, err := ParseClientSQL(query)
		if err != nil {
			t.Fatalf("parse %q: %v", query, err)
		}
		if err := RewriteConfiguredFunctions(parsed, []string{"email_transform"}); err == nil {
			t.Errorf("RewriteConfiguredFunctions(%q) returned no error", query)
		}
	}
}
