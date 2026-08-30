package ant

import (
	"context"
	"encoding/json"
	"fmt"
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

type runCheckpointMessage struct {
	Turns       int
	TotalTokens int
}

func (runCheckpointMessage) message() {}

// Messages is a list of Message values. It marshals cleanly to JSON,
// tagging each message with its kind so it can be decoded back to the
// correct concrete type.
type Messages []Message

// messageKind tags a Message's concrete type for JSON encoding.
type messageKind string

const (
	kindUser          messageKind = "user"
	kindAssistant     messageKind = "assistant"
	kindSystem        messageKind = "system"
	kindToolCall      messageKind = "tool_call"
	kindToolOutput    messageKind = "tool_output"
	kindReasoning     messageKind = "reasoning"
	kindRunCheckpoint messageKind = "run_checkpoint"
)

// messageEnvelope wraps a Message with the kind needed to decode it back
// to its concrete type, since Message is a sealed interface.
type messageEnvelope struct {
	Kind messageKind     `json:"kind"`
	Data json.RawMessage `json:"data"`
}

func kindOf(msg Message) (messageKind, error) {
	switch msg.(type) {
	case UserMessage:
		return kindUser, nil
	case AssistantMessage:
		return kindAssistant, nil
	case SystemMessage:
		return kindSystem, nil
	case ToolCallMessage:
		return kindToolCall, nil
	case ToolOutputMessage:
		return kindToolOutput, nil
	case ReasoningMessage:
		return kindReasoning, nil
	case runCheckpointMessage:
		return kindRunCheckpoint, nil
	default:
		return "", fmt.Errorf("ant: unknown message type %T", msg)
	}
}

func (e messageEnvelope) decode() (Message, error) {
	switch e.Kind {
	case kindUser:
		var m UserMessage
		return m, json.Unmarshal(e.Data, &m)
	case kindAssistant:
		var m AssistantMessage
		return m, json.Unmarshal(e.Data, &m)
	case kindSystem:
		var m SystemMessage
		return m, json.Unmarshal(e.Data, &m)
	case kindToolCall:
		var m ToolCallMessage
		return m, json.Unmarshal(e.Data, &m)
	case kindToolOutput:
		var m ToolOutputMessage
		return m, json.Unmarshal(e.Data, &m)
	case kindReasoning:
		var m ReasoningMessage
		return m, json.Unmarshal(e.Data, &m)
	case kindRunCheckpoint:
		var m runCheckpointMessage
		return m, json.Unmarshal(e.Data, &m)
	default:
		return nil, fmt.Errorf("ant: unknown message kind %q", e.Kind)
	}
}

// MarshalJSON encodes m, tagging each message with its kind so
// UnmarshalJSON can decode it back to the correct concrete type.
func (m Messages) MarshalJSON() ([]byte, error) {
	envelopes := make([]messageEnvelope, len(m))
	for i, msg := range m {
		kind, err := kindOf(msg)
		if err != nil {
			return nil, err
		}

		data, err := json.Marshal(msg)
		if err != nil {
			return nil, err
		}

		envelopes[i] = messageEnvelope{Kind: kind, Data: data}
	}

	return json.Marshal(envelopes)
}

// UnmarshalJSON decodes JSON produced by MarshalJSON into m.
func (m *Messages) UnmarshalJSON(data []byte) error {
	var envelopes []messageEnvelope
	if err := json.Unmarshal(data, &envelopes); err != nil {
		return err
	}

	messages := make(Messages, len(envelopes))
	for i, e := range envelopes {
		msg, err := e.decode()
		if err != nil {
			return err
		}
		messages[i] = msg
	}

	*m = messages
	return nil
}

// Pending returns the tool calls left unresolved in m.
func (m Messages) Pending() []ToolCallMessage {
	resolved := make(map[string]bool, len(m))
	for _, msg := range m {
		if out, ok := msg.(ToolOutputMessage); ok {
			resolved[out.ToolCallID] = true
		}
	}

	var pending []ToolCallMessage
	for _, msg := range m {
		if call, ok := msg.(ToolCallMessage); ok && !resolved[call.ToolCallID] {
			pending = append(pending, call)
		}
	}

	return pending
}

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
	Messages Messages
	Tools    []ModelTool
}

// ModelResponse represents a response from the model.
type ModelResponse struct {
	Done        bool
	Messages    Messages
	TotalTokens int
}

// Model defines the interface for an AI model.
type Model interface {
	// Send sends a request to the model and returns its response.
	Send(ctx context.Context, req ModelRequest) (ModelResponse, error)
}
