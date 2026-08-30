package ant

import (
	"context"
	"encoding/json"
)

// Message is a sealed interface for all model message variants.
type Message interface {
	message()
}

// UserMessage is a user message.
type UserMessage struct {
	Content string
}

func (UserMessage) message() {}

// AssistantMessage is an assistant message.
type AssistantMessage struct {
	Content string
}

func (AssistantMessage) message() {}

// SystemMessage is a system message.
type SystemMessage struct {
	Content string
}

func (SystemMessage) message() {}

// ToolCallMessage is a message representing a tool call request.
type ToolCallMessage struct {
	ID            string
	ToolCallID    string
	Name          string
	Arguments     json.RawMessage
	ArgumentError string
}

func (ToolCallMessage) message() {}

// ToolOutputMessage is a message representing the output of a tool call.
type ToolOutputMessage struct {
	ToolCallID string
	Content    string
	Error      string
}

func (ToolOutputMessage) message() {}

// ReasoningMessage carries an opaque reasoning step.
type ReasoningMessage struct {
	Opaque json.RawMessage
}

func (ReasoningMessage) message() {}

// ModelTool represents a model tool definition.
type ModelTool struct {
	Name        string
	Description string
	Parameters  []ModelToolParameters
}

// ModelToolParameters describes one named parameter of a tool.
type ModelToolParameters struct {
	Name        string
	Description string
	Type        ParameterType
	Required    bool
}

// ParameterType is a sealed interface for a tool parameter's type.
type ParameterType interface {
	parameterType()
}

// StringType is a string parameter.
type StringType struct{}

func (StringType) parameterType() {}

// NumberType is a numeric parameter.
type NumberType struct{}

func (NumberType) parameterType() {}

// BooleanType is a boolean parameter.
type BooleanType struct{}

func (BooleanType) parameterType() {}

// ArrayType is a parameter whose value is a list of Items.
type ArrayType struct {
	Items ParameterType
}

func (ArrayType) parameterType() {}

// ObjectType is a parameter whose value is an object with named Properties.
type ObjectType struct {
	Properties []ModelToolParameters
}

func (ObjectType) parameterType() {}

// ModelRequest represents a request to the model.
type ModelRequest struct {
	Messages []Message
	Tools    []ModelTool
}

// ModelResponse represents a response from the model.
type ModelResponse struct {
	Done        bool
	Messages    []Message
	TotalTokens int
}

// Model defines the interface for an AI model.
type Model interface {
	// Send sends a request to the model and returns its response.
	Send(ctx context.Context, req ModelRequest) (ModelResponse, error)
}
