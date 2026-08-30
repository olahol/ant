package ant

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

var errModelBoom = errors.New("boom")

type echoArgs struct {
	X string `json:"x"`
}

func newEchoTool() *Tool[echoArgs] {
	return NewTool("echo", "echoes x", func(_ context.Context, args echoArgs) (string, error) {
		return "echo:" + args.X, nil
	})
}

func newWaitTool() *Tool[struct{}] {
	return NewTool("wait", "waits for a reply", func(_ context.Context, _ struct{}) (string, error) {
		return "", ErrPending
	})
}

func findToolOutput(messages []Message, toolCallID string) (ToolOutputMessage, bool) {
	for _, msg := range messages {
		if out, ok := msg.(ToolOutputMessage); ok && out.ToolCallID == toolCallID {
			return out, true
		}
	}
	return ToolOutputMessage{}, false
}

func countSystemMessages(messages []Message) int {
	n := 0
	for _, msg := range messages {
		if _, ok := msg.(SystemMessage); ok {
			n++
		}
	}
	return n
}

type fakeModel struct {
	responses []ModelResponse
	err       error
	calls     int
}

func (m *fakeModel) Send(_ context.Context, _ ModelRequest) (ModelResponse, error) {
	if m.err != nil {
		return ModelResponse{}, m.err
	}

	if m.calls >= len(m.responses) {
		return ModelResponse{}, errors.New("fakeModel: no more responses queued")
	}

	res := m.responses[m.calls]
	m.calls++
	return res, nil
}

func TestAgentRun(t *testing.T) {
	testCases := []struct {
		desc        string
		model       *fakeModel
		opts        []AgentOption
		runOpts     []RunOption
		task        string
		run         func(t *testing.T, agent *Agent) (Result, error)
		wantOutput  string
		wantTurns   int
		wantErr     error
		check       func(t *testing.T, res Result)
		checkEvents func(t *testing.T, events []TurnCompleteEvent)
	}{
		{
			desc: "done on first turn",
			model: &fakeModel{responses: []ModelResponse{
				{Done: true, Messages: []Message{AssistantMessage{Content: "hi"}}},
			}},
			task:       "hello",
			wantOutput: "hi",
			wantTurns:  1,
			check: func(t *testing.T, res Result) {
				if n := countSystemMessages(res.Messages); n != 1 {
					t.Errorf("SystemMessage count = %d, want 1", n)
				}
			},
		},
		{
			desc:    "model error propagates",
			model:   &fakeModel{err: errModelBoom},
			wantErr: errModelBoom,
			checkEvents: func(t *testing.T, events []TurnCompleteEvent) {
				if len(events) != 0 {
					t.Errorf("len(events) = %d, want 0", len(events))
				}
			},
		},
		{
			desc: "tool call is executed and result fed back",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(`{"x":"hey"}`),
				}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "done"}}},
			}},
			opts:       []AgentOption{WithTools(newEchoTool())},
			task:       "run the tool",
			wantOutput: "done",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found {
					t.Fatal("tool output for call1 not found")
				}
				if out.Content != "echo:hey" || out.Error != "" {
					t.Errorf("tool output = %+v, want Content=%q Error=%q", out, "echo:hey", "")
				}
			},
			checkEvents: func(t *testing.T, events []TurnCompleteEvent) {
				if len(events) != 2 {
					t.Fatalf("len(events) = %d, want 2", len(events))
				}

				if events[0].Turn != 1 || len(events[0].TurnMessages) != 2 {
					t.Errorf("events[0] = %+v, want Turn=1 with 2 messages (tool call + tool output)", events[0])
				}
				if _, ok := findToolOutput(events[0].TurnMessages, "call1"); !ok {
					t.Errorf("events[0].Messages = %+v, want a tool output for call1", events[0].TurnMessages)
				}

				if events[1].Turn != 2 || len(events[1].TurnMessages) != 1 {
					t.Errorf("events[1] = %+v, want Turn=2 with 1 message (assistant reply)", events[1])
				}
			},
		},
		{
			desc: "unknown tool call yields tool error but agent continues",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID: "call1",
					Name:       "missing",
				}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "handled"}}},
			}},
			task:       "run a bad tool",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found {
					t.Fatal("tool output for call1 not found")
				}
				if out.Error == "" {
					t.Error("Error = \"\", want non-empty")
				}
			},
		},
		{
			desc: "missing required tool argument yields tool error",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(`{}`),
				}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "handled"}}},
			}},
			opts:       []AgentOption{WithTools(newEchoTool())},
			task:       "run the tool without args",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found {
					t.Fatal("tool output for call1 not found")
				}
				if out.Error == "" {
					t.Error("Error = \"\", want non-empty")
				}
			},
		},
		{
			desc: "empty tool arguments still report missing required argument",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(""),
				}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "handled"}}},
			}},
			opts:       []AgentOption{WithTools(newEchoTool())},
			task:       "run the tool with empty arguments",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found {
					t.Fatal("tool output for call1 not found")
				}
				if want := `missing required argument "x"`; out.Error != want {
					t.Errorf("Error = %q, want %q", out.Error, want)
				}
			},
		},
		{
			desc: "provider argument error skips execution",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID:    "call1",
					Name:          "echo",
					ArgumentError: "bad json from provider",
				}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "handled"}}},
			}},
			opts:       []AgentOption{WithTools(newEchoTool())},
			task:       "run the tool with a broken call",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found {
					t.Fatal("tool output for call1 not found")
				}
				if out.Error != "bad json from provider" {
					t.Errorf("Error = %q, want %q", out.Error, "bad json from provider")
				}
			},
		},
		{
			desc: "invalid tool arguments yield tool error",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(`{`),
				}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "handled"}}},
			}},
			opts:       []AgentOption{WithTools(newEchoTool())},
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found || out.Error == "" {
					t.Errorf("tool output = %+v, want an error", out)
				}
			},
		},
		{
			desc: "exceeding max turns returns ErrMaxTurns",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{AssistantMessage{Content: "thinking"}}},
				{Done: false, Messages: []Message{AssistantMessage{Content: "thinking"}}},
			}},
			opts:    []AgentOption{WithMaxTurns(2)},
			task:    "never finish",
			wantErr: ErrMaxTurns,
			checkEvents: func(t *testing.T, events []TurnCompleteEvent) {
				if len(events) != 2 {
					t.Fatalf("len(events) = %d, want 2", len(events))
				}
			},
		},
		{
			desc: "exceeding max tokens returns ErrMaxTokens",
			model: &fakeModel{responses: []ModelResponse{
				{Done: true, Messages: []Message{AssistantMessage{Content: "hi"}}, TotalTokens: 100},
			}},
			opts:    []AgentOption{WithMaxTokens(50)},
			task:    "spend a lot of tokens",
			wantErr: ErrMaxTokens,
			checkEvents: func(t *testing.T, events []TurnCompleteEvent) {
				if len(events) != 0 {
					t.Errorf("len(events) = %d, want 0", len(events))
				}
			},
		},
		{
			desc: "pending tool call pauses the run",
			model: &fakeModel{responses: []ModelResponse{
				{Done: false, Messages: []Message{ToolCallMessage{
					ToolCallID: "call1",
					Name:       "wait",
					Arguments:  json.RawMessage(`{}`),
				}}},
			}},
			opts:      []AgentOption{WithTools(newWaitTool())},
			task:      "wait for a reply",
			wantTurns: 1,
			check: func(t *testing.T, res Result) {
				if !res.Pending {
					t.Error("Pending = false, want true")
				}
				if _, found := findToolOutput(res.Messages, "call1"); found {
					t.Error("tool output for call1 found, want none while pending")
				}
			},
			checkEvents: func(t *testing.T, events []TurnCompleteEvent) {
				if len(events) != 1 {
					t.Fatalf("len(events) = %d, want 1", len(events))
				}
				if _, ok := findToolOutput(events[0].TurnMessages, "call1"); ok {
					t.Errorf("events[0].TurnMessages = %+v, want no tool output for call1", events[0].TurnMessages)
				}
			},
		},
		{
			desc: "seeded system message is not duplicated",
			model: &fakeModel{responses: []ModelResponse{
				{Done: true, Messages: []Message{AssistantMessage{Content: "hi"}}},
			}},
			opts: []AgentOption{WithSystemPrompt("fallback prompt")},
			runOpts: []RunOption{WithMessages([]Message{
				SystemMessage{Content: "custom prompt"},
				UserMessage{Content: "prior turn"},
			})},
			task:       "hello",
			wantOutput: "hi",
			wantTurns:  1,
			check: func(t *testing.T, res Result) {
				if n := countSystemMessages(res.Messages); n != 1 {
					t.Errorf("SystemMessage count = %d, want 1", n)
				}
				sys, ok := res.Messages[0].(SystemMessage)
				if !ok || sys.Content != "custom prompt" {
					t.Errorf("first message = %+v, want SystemMessage{Content: %q}", res.Messages[0], "custom prompt")
				}
			},
		},
		{
			desc: "function event handler receives turn",
			model: &fakeModel{responses: []ModelResponse{
				{Done: true, Messages: []Message{AssistantMessage{Content: "done"}}},
			}},
			run: func(t *testing.T, agent *Agent) (Result, error) {
				var event Event
				res, err := agent.Run(t.Context(), "hello", WithEventHandler(EventHandlerFunc(func(got Event) {
					event = got
				})))
				if event == nil {
					t.Error("event = nil, want TurnCompleteEvent")
				}

				return res, err
			},
			wantOutput: "done",
			wantTurns:  1,
		},
		{
			desc: "caller messages are not mutated",
			model: &fakeModel{responses: []ModelResponse{
				{Done: true, Messages: []Message{AssistantMessage{Content: "r1"}}},
				{Done: true, Messages: []Message{AssistantMessage{Content: "r2"}}},
			}},
			run: func(t *testing.T, agent *Agent) (Result, error) {
				history := make([]Message, 1, 4)
				history[0] = SystemMessage{Content: "sys"}

				res, err := agent.Run(t.Context(), "first", WithMessages(history))
				if err != nil {
					return res, err
				}

				_, err = agent.Run(t.Context(), "second", WithMessages(history))
				return res, err
			},
			wantOutput: "r1",
			wantTurns:  1,
			check: func(t *testing.T, res Result) {
				user, ok := res.Messages[1].(UserMessage)
				if !ok || user.Content != "first" {
					t.Errorf("Messages[1] = %+v, want UserMessage{Content: %q}", res.Messages[1], "first")
				}
			},
		},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			var events []TurnCompleteEvent
			onTurnComplete := WithOnTurnComplete(func(e TurnCompleteEvent) { events = append(events, e) })
			runOpts := append(append([]RunOption(nil), tC.runOpts...), onTurnComplete)

			agent := NewAgent(tC.model, tC.opts...)
			var res Result
			var err error
			if tC.run != nil {
				res, err = tC.run(t, agent)
			} else {
				res, err = agent.Run(t.Context(), tC.task, runOpts...)
			}

			if tC.wantErr != nil {
				if !errors.Is(err, tC.wantErr) {
					t.Fatalf("err = %v, want %v", err, tC.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				if res.Output != tC.wantOutput {
					t.Errorf("Output = %q, want %q", res.Output, tC.wantOutput)
				}

				if res.Turns != tC.wantTurns {
					t.Errorf("Turns = %d, want %d", res.Turns, tC.wantTurns)
				}

				if tC.check != nil {
					tC.check(t, res)
				}
			}

			if tC.checkEvents != nil {
				tC.checkEvents(t, events)
			}
		})
	}
}

func TestAgentResume(t *testing.T) {
	pause := func(t *testing.T, agent *Agent) Messages {
		t.Helper()

		res, err := agent.Run(t.Context(), "wait for a reply")
		if err != nil {
			t.Fatalf("Run: unexpected error: %v", err)
		}
		if !res.Pending {
			t.Fatal("Pending = false, want true")
		}

		data, err := json.Marshal(res.Messages)
		if err != nil {
			t.Fatalf("Marshal: unexpected error: %v", err)
		}

		var messages Messages
		if err := json.Unmarshal(data, &messages); err != nil {
			t.Fatalf("Unmarshal: unexpected error: %v", err)
		}

		return messages
	}

	testCases := []struct {
		desc        string
		resume      func(t *testing.T, opts ...RunOption) (Result, error)
		wantOutput  string
		wantTurns   int
		wantErr     error
		wantError   bool
		check       func(t *testing.T, res Result)
		checkEvents func(t *testing.T, events []TurnCompleteEvent)
	}{
		{
			desc: "pending run resumes with supplied result",
			resume: func(t *testing.T, opts ...RunOption) (Result, error) {
				waitModel := &fakeModel{responses: []ModelResponse{{
					Messages: []Message{ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
				}}}
				messages := pause(t, NewAgent(waitModel, WithTools(newWaitTool())))
				pending := messages.Pending()
				if len(pending) != 1 || pending[0].ToolCallID != "call1" {
					t.Fatalf("Pending = %+v, want one call with ToolCallID=%q", pending, "call1")
				}

				replyModel := &fakeModel{responses: []ModelResponse{{
					Done: true, Messages: []Message{AssistantMessage{Content: "got it"}},
				}}}
				results := []ToolOutputMessage{{ToolCallID: pending[0].ToolCallID, Content: "the reply"}}
				return NewAgent(replyModel, WithTools(newWaitTool())).Resume(t.Context(), messages, results, opts...)
			},
			wantOutput: "got it",
			wantTurns:  2,
			check: func(t *testing.T, res Result) {
				if res.Pending {
					t.Error("Pending = true, want false")
				}
			},
		},
		{
			desc: "turn limit includes paused run",
			resume: func(t *testing.T, opts ...RunOption) (Result, error) {
				waitModel := &fakeModel{responses: []ModelResponse{{
					Messages: []Message{ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
				}}}
				agent := NewAgent(waitModel, WithTools(newWaitTool()), WithMaxTurns(1))
				messages := pause(t, agent)
				results := []ToolOutputMessage{{ToolCallID: "call1", Content: "ready"}}
				res, err := agent.Resume(t.Context(), messages, results, opts...)
				if waitModel.calls != 1 {
					t.Errorf("model calls = %d, want 1", waitModel.calls)
				}

				return res, err
			},
			wantErr: ErrMaxTurns,
		},
		{
			desc: "token count and event turn include paused run",
			resume: func(t *testing.T, opts ...RunOption) (Result, error) {
				waitModel := &fakeModel{responses: []ModelResponse{{
					Messages:    []Message{ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
					TotalTokens: 40,
				}}}
				messages := pause(t, NewAgent(waitModel, WithTools(newWaitTool()), WithMaxTokens(50)))
				replyModel := &fakeModel{responses: []ModelResponse{{
					Done:        true,
					Messages:    []Message{AssistantMessage{Content: "done"}},
					TotalTokens: 10,
				}}}
				results := []ToolOutputMessage{{ToolCallID: "call1", Content: "ready"}}
				return NewAgent(replyModel, WithMaxTokens(50)).Resume(t.Context(), messages, results, opts...)
			},
			wantOutput: "done",
			wantTurns:  2,
			checkEvents: func(t *testing.T, events []TurnCompleteEvent) {
				if len(events) != 1 || events[0].Turn != 2 {
					t.Errorf("events = %+v, want one event for turn 2", events)
				}
			},
		},
		{
			desc: "token limit includes paused run",
			resume: func(t *testing.T, opts ...RunOption) (Result, error) {
				waitModel := &fakeModel{responses: []ModelResponse{{
					Messages:    []Message{ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
					TotalTokens: 40,
				}}}
				messages := pause(t, NewAgent(waitModel, WithTools(newWaitTool()), WithMaxTokens(50)))
				replyModel := &fakeModel{responses: []ModelResponse{{
					Done:        true,
					Messages:    []Message{AssistantMessage{Content: "done"}},
					TotalTokens: 11,
				}}}
				results := []ToolOutputMessage{{ToolCallID: "call1", Content: "ready"}}
				return NewAgent(replyModel, WithMaxTokens(50)).Resume(t.Context(), messages, results, opts...)
			},
			wantErr: ErrMaxTokens,
		},
		{
			desc: "result for unknown call fails",
			resume: func(t *testing.T, opts ...RunOption) (Result, error) {
				waitModel := &fakeModel{responses: []ModelResponse{{
					Messages: []Message{ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
				}}}
				messages := pause(t, NewAgent(waitModel, WithTools(newWaitTool())))
				results := []ToolOutputMessage{{ToolCallID: "call2", Content: "reply"}}
				return NewAgent(&fakeModel{}).Resume(t.Context(), messages, results, opts...)
			},
			wantError: true,
		},
		{
			desc: "missing result fails",
			resume: func(t *testing.T, opts ...RunOption) (Result, error) {
				waitModel := &fakeModel{responses: []ModelResponse{{
					Messages: []Message{ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
				}}}
				messages := pause(t, NewAgent(waitModel, WithTools(newWaitTool())))
				return NewAgent(&fakeModel{}).Resume(t.Context(), messages, nil, opts...)
			},
			wantError: true,
		},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			var events []TurnCompleteEvent
			onTurnComplete := WithOnTurnComplete(func(event TurnCompleteEvent) { events = append(events, event) })
			res, err := tC.resume(t, onTurnComplete)

			if tC.wantErr != nil {
				if !errors.Is(err, tC.wantErr) {
					t.Fatalf("err = %v, want %v", err, tC.wantErr)
				}
			} else if tC.wantError {
				if err == nil {
					t.Fatal("expected error")
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if res.Output != tC.wantOutput {
					t.Errorf("Output = %q, want %q", res.Output, tC.wantOutput)
				}
				if res.Turns != tC.wantTurns {
					t.Errorf("Turns = %d, want %d", res.Turns, tC.wantTurns)
				}
				if tC.check != nil {
					tC.check(t, res)
				}
			}

			if tC.checkEvents != nil {
				tC.checkEvents(t, events)
			}
		})
	}
}

func TestMessagesPendingMultiple(t *testing.T) {
	t.Parallel()

	waitModel := &fakeModel{responses: []ModelResponse{
		{Done: false, Messages: []Message{
			ToolCallMessage{ToolCallID: "call1", Name: "wait", Arguments: json.RawMessage(`{}`)},
			ToolCallMessage{ToolCallID: "call2", Name: "wait", Arguments: json.RawMessage(`{}`)},
			ToolOutputMessage{ToolCallID: "call1", Content: "ready"},
		}},
	}}

	res, err := NewAgent(waitModel, WithTools(newWaitTool())).Run(t.Context(), "wait for two replies")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Pending {
		t.Fatal("Pending = false, want true")
	}

	pending := res.Messages.Pending()
	gotIDs := make([]string, len(pending))
	for i, call := range pending {
		gotIDs[i] = call.ToolCallID
	}
	if !reflect.DeepEqual(gotIDs, []string{"call2"}) {
		t.Errorf("Pending IDs = %v, want [call2]", gotIDs)
	}
}
