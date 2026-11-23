package sql

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	"github.com/pingcap/tidb/pkg/parser/format"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
)

// ParseResult keeps the parsed SQL AST and its normalized SQL through handling.
type ParseResult struct {
	Metadata            map[string]any
	CleanSQL            string
	Statements          []ast.StmtNode
	FunctionProjections []FunctionProjection
	FunctionsRewritten  bool
}

func ParseClientSQL(rawSQL string) (*ParseResult, error) {
	statements, _, err := parser.New().Parse(rawSQL, "", "")
	if err != nil {
		return nil, fmt.Errorf("parse SQL: %w", err)
	}
	cleanSQL, err := restoreStatements(statements)
	if err != nil {
		return nil, fmt.Errorf("format SQL: %w", err)
	}
	var meta map[string]any
	// 1. 提取头部第一个多行注释作为元数据 (匹配 /* ... */)
	trimmedSQL := strings.TrimSpace(rawSQL)
	if strings.HasPrefix(trimmedSQL, "/*") {
		endIdx := strings.Index(trimmedSQL, "*/")
		if endIdx != -1 {
			commentContent := strings.TrimSpace(trimmedSQL[2:endIdx])
			// 尝试解析 JSON 格式的元数据
			_ = json.Unmarshal([]byte(commentContent), &meta)
		}
	}
	return &ParseResult{
		Metadata:   meta,
		CleanSQL:   cleanSQL,
		Statements: statements,
	}, nil
}

func restoreStatements(statements []ast.StmtNode) (string, error) {
	var all_buf strings.Builder
	lineCount := len(statements)
	for _, stmt := range statements {
		var buf strings.Builder
		flags := format.RestoreStringSingleQuotes |
			format.RestoreKeyWordUppercase |
			format.RestoreStringWithoutCharset |
			format.RestoreStringWithoutDefaultCharset
		ctx := format.NewRestoreCtx(flags, &buf)
		if err := stmt.Restore(ctx); err != nil {
			return "", err
		}
		all_buf.WriteString(buf.String())
		if lineCount > 1 {
			all_buf.WriteString(";\n")
		}
	}

	return all_buf.String(), nil
}
