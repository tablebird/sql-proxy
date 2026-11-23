package sql

import (
	"fmt"
	"strings"

	"github.com/pingcap/tidb/pkg/parser/ast"
)

type FunctionProjection struct {
	Function string
	Index    int
}

func RewriteConfiguredFunctions(parsed *ParseResult, functionNames []string) error {
	if parsed == nil {
		return fmt.Errorf("parsed SQL cannot be nil")
	}
	if parsed.FunctionsRewritten {
		return nil
	}
	parsed.FunctionsRewritten = true

	configured := make(map[string]struct{}, len(functionNames))
	for _, name := range functionNames {
		if name = strings.TrimSpace(name); name != "" {
			configured[strings.ToLower(name)] = struct{}{}
		}
	}
	if len(configured) == 0 {
		return nil
	}

	finder := &configuredFunctionFinder{names: configured}
	for _, statement := range parsed.Statements {
		statement.Accept(finder)
	}
	if len(finder.calls) == 0 {
		return nil
	}
	if len(parsed.Statements) != 1 {
		return fmt.Errorf("configured SQL functions only support a single SELECT statement")
	}

	selectStmt, ok := parsed.Statements[0].(*ast.SelectStmt)
	if !ok || selectStmt.Fields == nil {
		return fmt.Errorf("configured SQL functions are only supported in SELECT queries")
	}

	projections := make([]FunctionProjection, 0, len(finder.calls))
	for fieldIndex, field := range selectStmt.Fields.Fields {
		call, ok := field.Expr.(*ast.FuncCallExpr)
		if !ok || !isConfiguredFunction(call, configured) {
			continue
		}
		for i := 0; i < fieldIndex; i++ {
			if selectStmt.Fields.Fields[i].WildCard != nil {
				return fmt.Errorf("configured SQL functions cannot follow a wildcard projection; list columns explicitly")
			}
		}
		if call.Schema.O != "" || len(call.Args) != 1 {
			return fmt.Errorf("SQL function %q requires exactly one column argument", call.FnName.O)
		}
		column, ok := call.Args[0].(*ast.ColumnNameExpr)
		if !ok || column.Name == nil || column.Name.Name.O == "" {
			return fmt.Errorf("SQL function %q only supports a column reference", call.FnName.O)
		}

		projections = append(projections, FunctionProjection{
			Function: call.FnName.O,
			Index:    fieldIndex,
		})
		field.Expr = column
	}

	remaining := &configuredFunctionFinder{names: configured}
	for _, statement := range parsed.Statements {
		statement.Accept(remaining)
	}
	if len(remaining.calls) != 0 {
		return fmt.Errorf("configured SQL functions are only supported as SELECT column expressions")
	}
	if len(projections) == 0 {
		return fmt.Errorf("configured SQL function could not be rewritten")
	}

	formatted, err := restoreStatements(parsed.Statements)
	if err != nil {
		return fmt.Errorf("format rewritten SQL: %w", err)
	}
	parsed.CleanSQL = formatted
	parsed.FunctionProjections = projections
	return nil
}

type configuredFunctionFinder struct {
	names map[string]struct{}
	calls []*ast.FuncCallExpr
}

func (f *configuredFunctionFinder) Enter(node ast.Node) (ast.Node, bool) {
	if call, ok := node.(*ast.FuncCallExpr); ok && isConfiguredFunction(call, f.names) {
		f.calls = append(f.calls, call)
	}
	return node, false
}

func (f *configuredFunctionFinder) Leave(node ast.Node) (ast.Node, bool) {
	return node, true
}

func isConfiguredFunction(call *ast.FuncCallExpr, configured map[string]struct{}) bool {
	_, ok := configured[strings.ToLower(call.FnName.O)]
	return ok
}
