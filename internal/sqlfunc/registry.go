package sqlfunc

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"sql-proxy/internal/backend"
	querysql "sql-proxy/internal/sql"
)

type Invoker interface {
	Invoke(context.Context, []any) ([]any, error)
}

type Registry struct {
	mu       sync.RWMutex
	invokers map[string]Invoker
}

func NewRegistry() *Registry {
	return &Registry{invokers: make(map[string]Invoker)}
}

func (r *Registry) Register(function string, invoker Invoker) error {
	if r == nil {
		return fmt.Errorf("SQL function registry cannot be nil")
	}
	function = strings.TrimSpace(function)
	if function == "" {
		return fmt.Errorf("SQL function name cannot be empty")
	}
	if !validFunctionName(function) {
		return fmt.Errorf("invalid SQL function name %q", function)
	}
	if invoker == nil {
		return fmt.Errorf("invoker for SQL function %q cannot be nil", function)
	}

	key := strings.ToLower(function)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.invokers[key]; exists {
		return fmt.Errorf("SQL function %q is already configured", function)
	}
	r.invokers[key] = invoker
	return nil
}

func validFunctionName(name string) bool {
	for i, r := range name {
		if i == 0 {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '_' {
				return false
			}
			continue
		}
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') &&
			(r < '0' || r > '9') && r != '_' && r != '$' {
			return false
		}
	}
	return true
}

func (r *Registry) FunctionNames() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.invokers))
	for name := range r.invokers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) Apply(ctx context.Context, response *backend.SQLResponse, projections []querysql.FunctionProjection) error {
	if len(projections) == 0 {
		return nil
	}
	if r == nil {
		return fmt.Errorf("SQL function registry is not configured")
	}
	if response == nil || len(response.Results) == 0 || response.Results[0] == nil {
		return fmt.Errorf("SQL function query returned no result set")
	}

	result := response.Results[0]
	for _, projection := range projections {
		r.mu.RLock()
		invoker := r.invokers[strings.ToLower(projection.Function)]
		r.mu.RUnlock()
		if invoker == nil {
			return fmt.Errorf("SQL function %q is not configured", projection.Function)
		}
		if projection.Index < 0 || projection.Index >= len(result.Columns) {
			return fmt.Errorf("SQL function %q output index %d is out of range for %d columns",
				projection.Function, projection.Index, len(result.Columns))
		}

		values := make([]any, len(result.Rows))
		for rowIndex, row := range result.Rows {
			if projection.Index >= len(row) {
				return fmt.Errorf("SQL function %q output index %d is missing from row %d",
					projection.Function, projection.Index, rowIndex)
			}
			values[rowIndex] = row[projection.Index]
		}
		processed, err := invoker.Invoke(ctx, values)
		if err != nil {
			return fmt.Errorf("SQL function %q invocation failed: %w", projection.Function, err)
		}
		if len(processed) != len(values) {
			return fmt.Errorf("SQL function %q returned %d values for %d rows", projection.Function, len(processed), len(values))
		}
		for rowIndex := range result.Rows {
			result.Rows[rowIndex][projection.Index] = processed[rowIndex]
		}
	}
	return nil
}
