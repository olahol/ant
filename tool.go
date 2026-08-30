package ant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

// ErrPending signals that a tool has no result yet.
var ErrPending = errors.New("ant: pending")

// ToolExecutor defines the interface for executing a tool in the agent.
type ToolExecutor interface {
	GetTool() ModelTool
	Execute(ctx context.Context, args json.RawMessage) (string, error)
}

// Tool is a generic tool executor implementation.
type Tool[T any] struct {
	tool    ModelTool
	handler func(ctx context.Context, args T) (string, error)
}

// GetTool returns the tool definition.
func (t *Tool[T]) GetTool() ModelTool {
	return t.tool
}

// Execute calls the handler.
func (t *Tool[T]) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	args = orEmptyObject(args)

	var typedArgs T
	if err := json.Unmarshal(args, &typedArgs); err != nil {
		return "", fmt.Errorf("unmarshal arguments: %w", err)
	}
	return t.handler(ctx, typedArgs)
}

func orEmptyObject(args json.RawMessage) json.RawMessage {
	if len(args) == 0 {
		return json.RawMessage("{}")
	}
	return args
}

// NewTool creates a new typed tool executor. The JSON schema for the tool's
// arguments is derived from the fields of T, using these struct tags:
//
//   - json: sets the argument name (defaults to the field name); a
//     ",omitempty" option marks the argument optional, otherwise it is
//     required.
//   - desc: sets the argument's description.
//
// Unexported fields and fields tagged json:"-" are excluded.
func NewTool[T any](name, description string, handler func(ctx context.Context, args T) (string, error)) *Tool[T] {
	var tool ModelTool
	tool.Name = name
	tool.Description = description
	tool.Parameters = paramsForStruct(reflect.TypeFor[T]())
	return &Tool[T]{tool, handler}
}
