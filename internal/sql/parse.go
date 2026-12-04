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

	// Rewrite shallow copies so prepared statements can reuse the original AST.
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

// SelectLimitInfo describes the top-level LIMIT; Count is unlimited when HasLimit is false.
type SelectLimitInfo struct {
	Offset   uint64
	Count    uint64
	HasLimit bool
	Static   bool
}

func GetSelectLimit(parsed *ParseResult) (SelectLimitInfo, bool) {
	if parsed == nil || len(parsed.Statements) != 1 {
		return SelectLimitInfo{}, false
	}

	var limit *ast.Limit
	switch stmt := parsed.Statements[0].(type) {
	case *ast.SelectStmt:
		limit = stmt.Limit
	case *ast.SetOprStmt:
		limit = stmt.Limit
	default:
		return SelectLimitInfo{}, false
	}

	info := SelectLimitInfo{Count: ^uint64(0), Static: true}
	if limit == nil {
		return info, true
	}
	info.HasLimit = true
	if info.Count, info.Static = uintExprValue(limit.Count); !info.Static {
		return info, true
	}
	if limit.Offset != nil {
		info.Offset, info.Static = uintExprValue(limit.Offset)
	}
	return info, true
}

// ApplySelectPage replaces the top-level limit with a single offset/count page.
func ApplySelectPage(parsed *ParseResult, offset, count uint64) (string, error) {
	if parsed == nil || len(parsed.Statements) != 1 {
		return "", fmt.Errorf("select paging requires one parsed statement")
	}

	statements := append([]ast.StmtNode(nil), parsed.Statements...)
	newLimit := &ast.Limit{Count: ast.NewValueExpr(count, "", "")}
	if offset > 0 {
		newLimit.Offset = ast.NewValueExpr(offset, "", "")
	}

	switch stmt := statements[0].(type) {
	case *ast.SelectStmt:
		cloned := *stmt
		cloned.Limit = newLimit
		statements[0] = &cloned
	case *ast.SetOprStmt:
		cloned := *stmt
		cloned.Limit = newLimit
		statements[0] = &cloned
	default:
		return "", fmt.Errorf("select paging requires a SELECT statement")
	}

	query, err := restoreStatements(statements)
	if err != nil {
		return "", fmt.Errorf("format paged SQL: %w", err)
	}
	return query, nil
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

// uintExprValue accepts only literal unsigned integers; expressions need evaluation first.
func uintExprValue(expr ast.ExprNode) (uint64, bool) {
	value, ok := expr.(ast.ValueExpr)
	if !ok {
		return 0, false
	}
	parsed, err := strconv.ParseUint(fmt.Sprint(value.GetValue()), 10, 64)
	return parsed, err == nil
}
