package sql

import (
	"encoding/json"
	"fmt"
	"strconv"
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

func ApplySelectLimit(parsed *ParseResult, maxRows uint64) (string, bool, error) {
	if parsed == nil {
		return "", false, fmt.Errorf("parsed SQL cannot be nil")
	}

	statements := append([]ast.StmtNode(nil), parsed.Statements...)
	isSelect := false
	changed := false
	for i, statement := range statements {
		switch stmt := statement.(type) {
		case *ast.SelectStmt:
			cloned := *stmt
			if applyLimit(&cloned.Limit, maxRows) {
				statements[i] = &cloned
				changed = true
			}
			isSelect = true
		case *ast.SetOprStmt:
			cloned := *stmt
			if applyLimit(&cloned.Limit, maxRows) {
				statements[i] = &cloned
				changed = true
			}
			isSelect = true
		default:
			continue
		}
	}

	if !changed {
		return parsed.CleanSQL, isSelect, nil
	}
	limitedSQL, err := restoreStatements(statements)
	if err != nil {
		return "", false, fmt.Errorf("format SQL with select limit: %w", err)
	}
	return limitedSQL, isSelect, nil
}

func applyLimit(limit **ast.Limit, maxRows uint64) bool {
	if *limit == nil {
		*limit = &ast.Limit{Count: ast.NewValueExpr(maxRows, "", "")}
		return true
	}

	count, ok := (*limit).Count.(ast.ValueExpr)
	if !ok {
		return false
	}
	existingLimit, err := strconv.ParseUint(fmt.Sprint(count.GetValue()), 10, 64)
	if err != nil || existingLimit <= maxRows {
		return false
	}

	cloned := **limit
	cloned.Count = ast.NewValueExpr(maxRows, "", "")
	*limit = &cloned
	return true
}
