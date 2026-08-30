package ant_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/olahol/ant"
)

var errModelBoom = errors.New("boom")

type echoArgs struct {
	X string `json:"x"`
}

func newEchoTool() *ant.Tool[echoArgs] {
	return ant.NewTool("echo", "echoes x", func(_ context.Context, args echoArgs) (string, error) {
		return "echo:" + args.X, nil
	})
}

func findToolOutput(messages []ant.Message, toolCallID string) (ant.ToolOutputMessage, bool) {
	for _, msg := range messages {
		if out, ok := msg.(ant.ToolOutputMessage); ok && out.ToolCallID == toolCallID {
			return out, true
		}
	}
	return ant.ToolOutputMessage{}, false
}

func countSystemMessages(messages []ant.Message) int {
	n := 0
	for _, msg := range messages {
		if _, ok := msg.(ant.SystemMessage); ok {
			n++
		}
	}
	return n
}

type fakeModel struct {
	responses []ant.ModelResponse
	err       error
	calls     int
}

func (m *fakeModel) Send(_ context.Context, _ ant.ModelRequest) (ant.ModelResponse, error) {
	if m.err != nil {
		return ant.ModelResponse{}, m.err
	}

	if m.calls >= len(m.responses) {
		return ant.ModelResponse{}, errors.New("fakeModel: no more responses queued")
	}

	res := m.responses[m.calls]
	m.calls++
	return res, nil
}

func TestAgentRun(t *testing.T) {
	testCases := []struct {
		desc        string
		model       *fakeModel
		opts        []ant.AgentOption
		runOpts     []ant.RunOption
		task        string
		wantOutput  string
		wantTurns   int
		wantErr     error
		check       func(t *testing.T, res ant.Result)
		checkEvents func(t *testing.T, events []ant.TurnCompleteEvent)
	}{
		{
			desc: "done on first turn",
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "hi"}}},
			}},
			task:       "hello",
			wantOutput: "hi",
			wantTurns:  1,
			check: func(t *testing.T, res ant.Result) {
				if n := countSystemMessages(res.Messages); n != 1 {
					t.Errorf("SystemMessage count = %d, want 1", n)
				}
			},
		},
		{
			desc:    "model error propagates",
			model:   &fakeModel{err: errModelBoom},
			wantErr: errModelBoom,
			checkEvents: func(t *testing.T, events []ant.TurnCompleteEvent) {
				if len(events) != 0 {
					t.Errorf("len(events) = %d, want 0", len(events))
				}
			},
		},
		{
			desc: "tool call is executed and result fed back",
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(`{"x":"hey"}`),
				}}},
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "done"}}},
			}},
			opts:       []ant.AgentOption{ant.WithTools(newEchoTool())},
			task:       "run the tool",
			wantOutput: "done",
			wantTurns:  2,
			check: func(t *testing.T, res ant.Result) {
				out, found := findToolOutput(res.Messages, "call1")
				if !found {
					t.Fatal("tool output for call1 not found")
				}
				if out.Content != "echo:hey" || out.Error != "" {
					t.Errorf("tool output = %+v, want Content=%q Error=%q", out, "echo:hey", "")
				}
			},
			checkEvents: func(t *testing.T, events []ant.TurnCompleteEvent) {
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
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
					ToolCallID: "call1",
					Name:       "missing",
				}}},
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "handled"}}},
			}},
			task:       "run a bad tool",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res ant.Result) {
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
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(`{}`),
				}}},
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "handled"}}},
			}},
			opts:       []ant.AgentOption{ant.WithTools(newEchoTool())},
			task:       "run the tool without args",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res ant.Result) {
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
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
					ToolCallID: "call1",
					Name:       "echo",
					Arguments:  json.RawMessage(""),
				}}},
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "handled"}}},
			}},
			opts:       []ant.AgentOption{ant.WithTools(newEchoTool())},
			task:       "run the tool with empty arguments",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res ant.Result) {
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
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
					ToolCallID:    "call1",
					Name:          "echo",
					ArgumentError: "bad json from provider",
				}}},
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "handled"}}},
			}},
			opts:       []ant.AgentOption{ant.WithTools(newEchoTool())},
			task:       "run the tool with a broken call",
			wantOutput: "handled",
			wantTurns:  2,
			check: func(t *testing.T, res ant.Result) {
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
			desc: "exceeding max turns returns ErrMaxTurns",
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.AssistantMessage{Content: "thinking"}}},
				{Done: false, Messages: []ant.Message{ant.AssistantMessage{Content: "thinking"}}},
			}},
			opts:    []ant.AgentOption{ant.WithMaxTurns(2)},
			task:    "never finish",
			wantErr: ant.ErrMaxTurns,
			checkEvents: func(t *testing.T, events []ant.TurnCompleteEvent) {
				if len(events) != 2 {
					t.Fatalf("len(events) = %d, want 2", len(events))
				}
			},
		},
		{
			desc: "exceeding max tokens returns ErrMaxTokens",
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "hi"}}, TotalTokens: 100},
			}},
			opts:    []ant.AgentOption{ant.WithMaxTokens(50)},
			task:    "spend a lot of tokens",
			wantErr: ant.ErrMaxTokens,
			checkEvents: func(t *testing.T, events []ant.TurnCompleteEvent) {
				if len(events) != 0 {
					t.Errorf("len(events) = %d, want 0", len(events))
				}
			},
		},
		{
			desc: "seeded system message is not duplicated",
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "hi"}}},
			}},
			runOpts: []ant.RunOption{ant.WithMessages([]ant.Message{
				ant.SystemMessage{Content: "custom prompt"},
				ant.UserMessage{Content: "prior turn"},
			})},
			task:       "hello",
			wantOutput: "hi",
			wantTurns:  1,
			check: func(t *testing.T, res ant.Result) {
				if n := countSystemMessages(res.Messages); n != 1 {
					t.Errorf("SystemMessage count = %d, want 1", n)
				}
				sys, ok := res.Messages[0].(ant.SystemMessage)
				if !ok || sys.Content != "custom prompt" {
					t.Errorf("first message = %+v, want SystemMessage{Content: %q}", res.Messages[0], "custom prompt")
				}
			},
		},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			var events []ant.TurnCompleteEvent
			onTurnComplete := ant.WithOnTurnComplete(func(e ant.TurnCompleteEvent) { events = append(events, e) })
			runOpts := append(append([]ant.RunOption(nil), tC.runOpts...), onTurnComplete)

			res, err := ant.NewAgent(tC.model, tC.opts...).Run(t.Context(), tC.task, runOpts...)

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

func TestAgentRunDoesNotMutateCallerMessages(t *testing.T) {
	t.Parallel()

	// Spare capacity so a naive append would reuse this backing array.
	history := make([]ant.Message, 1, 4)
	history[0] = ant.SystemMessage{Content: "sys"}

	model := &fakeModel{responses: []ant.ModelResponse{
		{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "r1"}}},
		{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "r2"}}},
	}}
	agent := ant.NewAgent(model)

	res1, err := agent.Run(t.Context(), "first", ant.WithMessages(history))
	if err != nil {
		t.Fatalf("first run: unexpected error: %v", err)
	}

	if _, err := agent.Run(t.Context(), "second", ant.WithMessages(history)); err != nil {
		t.Fatalf("second run: unexpected error: %v", err)
	}

	user, ok := res1.Messages[1].(ant.UserMessage)
	if !ok || user.Content != "first" {
		t.Errorf("res1.Messages[1] = %+v, want UserMessage{Content: %q}; second run overwrote first run's history", res1.Messages[1], "first")
	}
}
