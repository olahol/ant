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
	TurnMessages Messages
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
	messages     Messages
	eventHandler EventHandler
}

// RunOption is a functional option for configuring an agent run call.
type RunOption func(*runOptions)

// WithMessages seeds the run with conversation history.
func WithMessages(messages Messages) RunOption {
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
	Messages Messages
	Pending  bool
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
func (a *Agent) Run(ctx context.Context, task string, opts ...RunOption) (Result, error) {
	var ro runOptions
	for _, opt := range opts {
		opt(&ro)
	}

	messages := append(Messages(nil), ro.messages...)

	shouldAddSystemPrompt := (len(messages) == 0 || !isSystemMessage(messages[0])) && a.systemPrompt != ""
	if shouldAddSystemPrompt {
		messages = append(Messages{SystemMessage{Content: a.systemPrompt}}, messages...)
	}

	messages = append(messages, UserMessage{Content: task})

	return a.run(ctx, messages, ro.eventHandler, runCheckpointMessage{})
}

// Resume continues a run paused by one or more pending tool calls. messages
// is the Result.Messages from the paused run, and results holds one
// ToolOutputMessage per call returned by messages.Pending(). Resume fails
// if a result names a call that is not pending, or a pending call is
// missing a result.
func (a *Agent) Resume(ctx context.Context, messages Messages, results []ToolOutputMessage, opts ...RunOption) (Result, error) {
	var ro runOptions
	for _, opt := range opts {
		opt(&ro)
	}

	pending := make(map[string]bool)
	for _, call := range messages.Pending() {
		pending[call.ToolCallID] = true
	}

	resumed, state := extractRunCheckpoint(messages)
	for _, result := range results {
		if !pending[result.ToolCallID] {
			return Result{}, fmt.Errorf("ant: no pending tool call %q", result.ToolCallID)
		}
		delete(pending, result.ToolCallID)
		resumed = append(resumed, result)
	}

	if len(pending) > 0 {
		return Result{}, fmt.Errorf("ant: %d pending tool call(s) missing a result", len(pending))
	}

	return a.run(ctx, resumed, ro.eventHandler, state)
}

// run drives the agentic loop over messages until the model is done, a
// tool call is left pending, or the turn limit is reached.
func (a *Agent) run(ctx context.Context, messages Messages, eventHandler EventHandler, state runCheckpointMessage) (Result, error) {
	for turn := state.Turns + 1; turn <= a.maxTurns; turn++ {
		res, err := a.model.Send(ctx, ModelRequest{
			Messages: messages,
			Tools:    a.assistantTools,
		})
		if err != nil {
			return Result{}, err
		}

		state.TotalTokens += res.TotalTokens
		if a.maxTokens > 0 && state.TotalTokens > a.maxTokens {
			return Result{}, ErrMaxTokens
		}
		state.Turns = turn

		messages = append(messages, res.Messages...)
		turnMsgs := res.Messages
		pending := false

		if !res.Done {
			var output Messages
			output, pending, err = a.resolveToolCalls(ctx, res.Messages)
			if err != nil {
				return Result{}, err
			}

			messages = append(messages, output...)
			turnMsgs = append(slices.Clone(turnMsgs), output...)
		}

		if eventHandler != nil {
			eventHandler.HandleEvent(TurnCompleteEvent{Turn: turn, TurnMessages: turnMsgs})
		}

		if pending {
			messages = append(messages, state)
			return Result{Messages: messages, Turns: turn, Pending: true}, nil
		}

		if res.Done {
			result := formatResult(messages)
			result.Turns = turn
			return result, nil
		}
	}

	return Result{}, ErrMaxTurns
}

func extractRunCheckpoint(messages Messages) (Messages, runCheckpointMessage) {
	resumed := make(Messages, 0, len(messages))
	var state runCheckpointMessage

	for _, message := range messages {
		if saved, ok := message.(runCheckpointMessage); ok {
			state = saved
			continue
		}

		resumed = append(resumed, message)
	}

	return resumed, state
}

func formatResult(messages Messages) (res Result) {
	res.Messages = messages

	for _, message := range slices.Backward(messages) {
		if msg, ok := message.(AssistantMessage); ok {
			res.Output = msg.Content
			break
		}
	}

	return res
}

func (a *Agent) resolveToolCalls(ctx context.Context, msgs Messages) (output Messages, pending bool, err error) {
	for _, msg := range msgs {
		toolCall, ok := msg.(ToolCallMessage)
		if !ok {
			continue
		}

		content, err := a.resolveToolCall(ctx, toolCall)
		if errors.Is(err, ErrPending) {
			pending = true
			continue
		}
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

	return output, pending, nil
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
