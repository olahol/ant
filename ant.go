// Package ant implements a minimalist agent framework.
package ant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Event is a sealed interface for lifecycle events emitted during an agent run.
type Event interface {
	event()
}

// TurnCompleteEvent is emitted at the end of every turn.
type TurnCompleteEvent struct {
	Turn         int
	TurnMessages []Message
}

func (TurnCompleteEvent) event() {}

// EventHandler handles lifecycle events emitted during agent run.
type EventHandler interface {
	HandleEvent(Event)
}

// EventHandlerFunc adapts a function to an EventHandler.
type EventHandlerFunc func(Event)

// HandleEvent calls f(event).
func (f EventHandlerFunc) HandleEvent(event Event) {
	f(event)
}

// Handlers is an EventHandler that dispatches each Event to a typed
// callback.
type Handlers struct {
	OnTurnComplete func(TurnCompleteEvent)
}

// HandleEvent dispatches event to the matching typed callback, if set.
func (h Handlers) HandleEvent(event Event) {
	switch event := event.(type) {
	case TurnCompleteEvent:
		if h.OnTurnComplete != nil {
			h.OnTurnComplete(event)
		}
	}
}

type runOptions struct {
	messages     []Message
	eventHandler EventHandler
}

// RunOption is a functional option for configuring an agent run call.
type RunOption func(*runOptions)

// WithMessages seeds the run with conversation history.
func WithMessages(messages []Message) RunOption {
	return func(o *runOptions) {
		o.messages = messages
	}
}

// WithEventHandler sets the handler notified of lifecycle events during the run.
func WithEventHandler(handler EventHandler) RunOption {
	return func(o *runOptions) {
		o.eventHandler = handler
	}
}

// WithOnTurnComplete sets a typed callback for the TurnCompleteEvent,
// notified at the end of every turn. It is a shorthand for
// WithEventHandler(Handlers{OnTurnComplete: fn}).
func WithOnTurnComplete(fn func(TurnCompleteEvent)) RunOption {
	return WithEventHandler(Handlers{OnTurnComplete: fn})
}

// Result is the result of an agent execution.
type Result struct {
	Turns    int
	Output   string
	Messages []Message
}

// Agent orchestrates an agentic loop with tool execution.
type Agent struct {
	systemPrompt   string
	maxTurns       int
	maxTokens      int
	model          Model
	tools          []ToolExecutor
	toolsByName    map[string]ToolExecutor
	assistantTools []ModelTool
}

const (
	defaultAgentMaxTurns = 100
	defaultSystemPrompt  = "You are a helpful assistant."
)

// AgentOption is a functional option for configuring an agent.
type AgentOption func(*Agent)

// NewAgent creates an agent with the given model and optional configuration.
func NewAgent(m Model, opts ...AgentOption) *Agent {
	a := &Agent{
		systemPrompt: defaultSystemPrompt,
		maxTurns:     defaultAgentMaxTurns,
		model:        m,
	}

	for _, opt := range opts {
		opt(a)
	}

	if len(a.tools) > 0 {
		a.toolsByName = make(map[string]ToolExecutor, len(a.tools))
		a.assistantTools = make([]ModelTool, len(a.tools))
		for i, t := range a.tools {
			a.assistantTools[i] = t.GetTool()
			a.toolsByName[t.GetTool().Name] = t
		}
	}

	return a
}

// WithTools sets the tools available to the agent.
func WithTools(tools ...ToolExecutor) AgentOption {
	return func(a *Agent) {
		a.tools = tools
	}
}

// WithSystemPrompt sets the system prompt for the agent.
func WithSystemPrompt(prompt string) AgentOption {
	return func(a *Agent) {
		a.systemPrompt = prompt
	}
}

// WithMaxTurns sets the maximum number of turns for the agent.
// If max is 0 or less, the default is used.
func WithMaxTurns(max int) AgentOption {
	return func(a *Agent) {
		if max > 0 {
			a.maxTurns = max
		}
	}
}

// WithMaxTokens sets the maximum total tokens the agent may consume across
// a run. If max is 0 or less, no token limit is enforced.
func WithMaxTokens(max int) AgentOption {
	return func(a *Agent) {
		a.maxTokens = max
	}
}

var (
	// ErrMaxTurns indicates that the agent has reached its configured limit.
	ErrMaxTurns = errors.New("max turns")

	// ErrMaxTokens indicates that the agent has exceeded its configured token budget.
	ErrMaxTokens = errors.New("max tokens")
)

// Run executes the agent until it has completed its task.
func (a *Agent) Run(ctx context.Context, task string, opts ...RunOption) (res Result, err error) {
	var ro runOptions
	for _, opt := range opts {
		opt(&ro)
	}

	messages := append([]Message(nil), ro.messages...)

	shouldAddSystemPrompt := (len(messages) == 0 || !isSystemMessage(messages[0])) && a.systemPrompt != ""
	if shouldAddSystemPrompt {
		messages = append([]Message{SystemMessage{Content: a.systemPrompt}}, messages...)
	}

	messages = append(messages, UserMessage{Content: task})

	var totalTokens int
	for turn := 1; turn <= a.maxTurns; turn++ {
		res, err := a.model.Send(ctx, ModelRequest{
			Messages: messages,
			Tools:    a.assistantTools,
		})
		if err != nil {
			return Result{}, err
		}

		totalTokens += res.TotalTokens
		if a.maxTokens > 0 && totalTokens > a.maxTokens {
			return Result{}, ErrMaxTokens
		}

		messages = append(messages, res.Messages...)
		turnMsgs := res.Messages

		if !res.Done {
			output, err := a.resolveToolCalls(ctx, res.Messages)
			if err != nil {
				return Result{}, err
			}

			messages = append(messages, output...)
			turnMsgs = append(slices.Clone(turnMsgs), output...)
		}

		if ro.eventHandler != nil {
			ro.eventHandler.HandleEvent(TurnCompleteEvent{Turn: turn, TurnMessages: turnMsgs})
		}

		if res.Done {
			result := formatResult(messages)
			result.Turns = turn
			return result, nil
		}
	}

	return Result{}, ErrMaxTurns
}

func formatResult(messages []Message) (res Result) {
	res.Messages = messages

	for _, message := range slices.Backward(messages) {
		if msg, ok := message.(AssistantMessage); ok {
			res.Output = msg.Content
			break
		}
	}

	return res
}

func (a *Agent) resolveToolCalls(ctx context.Context, msgs []Message) (output []Message, err error) {
	for _, msg := range msgs {
		toolCall, ok := msg.(ToolCallMessage)
		if !ok {
			continue
		}

		content, err := a.resolveToolCall(ctx, toolCall)
		if err != nil {
			output = append(output, ToolOutputMessage{
				ToolCallID: toolCall.ToolCallID,
				Error:      err.Error(),
			})
			continue
		}

		output = append(output, ToolOutputMessage{
			ToolCallID: toolCall.ToolCallID,
			Content:    content,
		})
	}

	return output, nil
}

func (a *Agent) resolveToolCall(ctx context.Context, toolCall ToolCallMessage) (string, error) {
	if toolCall.ArgumentError != "" {
		return "", errors.New(toolCall.ArgumentError)
	}

	tool, found := a.toolsByName[toolCall.Name]
	if !found {
		return "", fmt.Errorf("unknown tool: %q", toolCall.Name)
	}

	if err := checkRequiredArguments(tool.GetTool(), toolCall.Arguments); err != nil {
		return "", err
	}

	return tool.Execute(ctx, toolCall.Arguments)
}

func checkRequiredArguments(tool ModelTool, args json.RawMessage) error {
	if !hasRequiredArguments(tool.Parameters) {
		return nil
	}

	args = orEmptyObject(args)

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}

	for _, param := range tool.Parameters {
		if param.Required {
			if _, found := fields[param.Name]; !found {
				return fmt.Errorf("missing required argument %q", param.Name)
			}
		}
	}

	return nil
}

func hasRequiredArguments(params []ModelToolParameters) bool {
	for _, param := range params {
		if param.Required {
			return true
		}
	}
	return false
}

func isSystemMessage(msg Message) bool {
	_, ok := msg.(SystemMessage)
	return ok
}
