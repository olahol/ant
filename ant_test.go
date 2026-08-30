package ant_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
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

func newWaitTool() *ant.Tool[struct{}] {
	return ant.NewTool("wait", "waits for a reply", func(_ context.Context, _ struct{}) (string, error) {
		return "", ant.ErrPending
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
			desc: "pending tool call pauses the run",
			model: &fakeModel{responses: []ant.ModelResponse{
				{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
					ToolCallID: "call1",
					Name:       "wait",
					Arguments:  json.RawMessage(`{}`),
				}}},
			}},
			opts:      []ant.AgentOption{ant.WithTools(newWaitTool())},
			task:      "wait for a reply",
			wantTurns: 1,
			check: func(t *testing.T, res ant.Result) {
				if !res.Pending {
					t.Error("Pending = false, want true")
				}
				if _, found := findToolOutput(res.Messages, "call1"); found {
					t.Error("tool output for call1 found, want none while pending")
				}
			},
			checkEvents: func(t *testing.T, events []ant.TurnCompleteEvent) {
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

func TestAgentRunPendingThenResume(t *testing.T) {
	t.Parallel()

	waitModel := &fakeModel{responses: []ant.ModelResponse{
		{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
			ToolCallID: "call1",
			Name:       "wait",
			Arguments:  json.RawMessage(`{}`),
		}}},
	}}

	res1, err := ant.NewAgent(waitModel, ant.WithTools(newWaitTool())).Run(t.Context(), "wait for a reply")
	if err != nil {
		t.Fatalf("first run: unexpected error: %v", err)
	}
	if !res1.Pending {
		t.Fatal("first run: Pending = false, want true")
	}

	// The caller looks up the pending call and supplies its reply, mimicking
	// a webhook delivering the reply after an arbitrary delay.
	pending := res1.Messages.Pending()
	if len(pending) != 1 || pending[0].ToolCallID != "call1" {
		t.Fatalf("Pending = %+v, want one call with ToolCallID=%q", pending, "call1")
	}

	replyModel := &fakeModel{responses: []ant.ModelResponse{
		{Done: true, Messages: []ant.Message{ant.AssistantMessage{Content: "got it"}}},
	}}

	results := []ant.ToolOutputMessage{{ToolCallID: pending[0].ToolCallID, Content: "the reply"}}
	res2, err := ant.NewAgent(replyModel, ant.WithTools(newWaitTool())).Resume(t.Context(), res1.Messages, results)
	if err != nil {
		t.Fatalf("resumed run: unexpected error: %v", err)
	}
	if res2.Pending {
		t.Error("resumed run: Pending = true, want false")
	}
	if res2.Output != "got it" {
		t.Errorf("resumed run: Output = %q, want %q", res2.Output, "got it")
	}
}

func TestAgentResumePreservesAccounting(t *testing.T) {
	t.Parallel()

	t.Run("turns", func(t *testing.T) {
		t.Parallel()

		waitModel := &fakeModel{responses: []ant.ModelResponse{{
			Messages: []ant.Message{ant.ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
		}}}
		agent := ant.NewAgent(waitModel, ant.WithTools(newWaitTool()), ant.WithMaxTurns(1))
		paused, err := agent.Run(t.Context(), "wait")
		if err != nil {
			t.Fatalf("Run: unexpected error: %v", err)
		}

		data, err := json.Marshal(paused.Messages)
		if err != nil {
			t.Fatalf("Marshal: unexpected error: %v", err)
		}
		var messages ant.Messages
		if err := json.Unmarshal(data, &messages); err != nil {
			t.Fatalf("Unmarshal: unexpected error: %v", err)
		}

		results := []ant.ToolOutputMessage{{ToolCallID: "call1", Content: "ready"}}
		_, err = agent.Resume(t.Context(), messages, results)
		if !errors.Is(err, ant.ErrMaxTurns) {
			t.Fatalf("Resume error = %v, want %v", err, ant.ErrMaxTurns)
		}
		if waitModel.calls != 1 {
			t.Errorf("model calls = %d, want 1", waitModel.calls)
		}
	})

	t.Run("tokens and event turn", func(t *testing.T) {
		t.Parallel()

		waitModel := &fakeModel{responses: []ant.ModelResponse{{
			Messages:    []ant.Message{ant.ToolCallMessage{ToolCallID: "call1", Name: "wait"}},
			TotalTokens: 40,
		}}}
		paused, err := ant.NewAgent(waitModel, ant.WithTools(newWaitTool()), ant.WithMaxTokens(50)).Run(t.Context(), "wait")
		if err != nil {
			t.Fatalf("Run: unexpected error: %v", err)
		}

		replyModel := &fakeModel{responses: []ant.ModelResponse{{
			Done:        true,
			Messages:    []ant.Message{ant.AssistantMessage{Content: "done"}},
			TotalTokens: 10,
		}}}
		var events []ant.TurnCompleteEvent
		results := []ant.ToolOutputMessage{{ToolCallID: "call1", Content: "ready"}}
		res, err := ant.NewAgent(replyModel, ant.WithMaxTokens(50)).Resume(
			t.Context(), paused.Messages, results,
			ant.WithOnTurnComplete(func(event ant.TurnCompleteEvent) { events = append(events, event) }),
		)
		if err != nil {
			t.Fatalf("Resume: unexpected error: %v", err)
		}
		if res.Turns != 2 {
			t.Errorf("Turns = %d, want 2", res.Turns)
		}
		if len(events) != 1 || events[0].Turn != 2 {
			t.Errorf("events = %+v, want one event for turn 2", events)
		}

		overModel := &fakeModel{responses: []ant.ModelResponse{{
			Done:        true,
			Messages:    []ant.Message{ant.AssistantMessage{Content: "done"}},
			TotalTokens: 11,
		}}}
		_, err = ant.NewAgent(overModel, ant.WithMaxTokens(50)).Resume(t.Context(), paused.Messages, results)
		if !errors.Is(err, ant.ErrMaxTokens) {
			t.Fatalf("Resume error = %v, want %v", err, ant.ErrMaxTokens)
		}
	})
}

func TestAgentResumeValidatesResults(t *testing.T) {
	t.Parallel()

	pausedMessages := func() []ant.Message {
		waitModel := &fakeModel{responses: []ant.ModelResponse{
			{Done: false, Messages: []ant.Message{ant.ToolCallMessage{
				ToolCallID: "call1",
				Name:       "wait",
				Arguments:  json.RawMessage(`{}`),
			}}},
		}}
		res, err := ant.NewAgent(waitModel, ant.WithTools(newWaitTool())).Run(t.Context(), "wait for a reply")
		if err != nil {
			t.Fatalf("setup run: unexpected error: %v", err)
		}
		return res.Messages
	}

	t.Run("result for unknown call", func(t *testing.T) {
		t.Parallel()

		agent := ant.NewAgent(&fakeModel{}, ant.WithTools(newWaitTool()))
		results := []ant.ToolOutputMessage{{ToolCallID: "call2", Content: "reply"}}

		if _, err := agent.Resume(t.Context(), pausedMessages(), results); err == nil {
			t.Fatal("expected error for a result naming a call that is not pending")
		}
	})

	t.Run("missing result for pending call", func(t *testing.T) {
		t.Parallel()

		agent := ant.NewAgent(&fakeModel{}, ant.WithTools(newWaitTool()))

		if _, err := agent.Resume(t.Context(), pausedMessages(), nil); err == nil {
			t.Fatal("expected error for a pending call with no result")
		}
	})
}

func TestMessagesPendingMultiple(t *testing.T) {
	t.Parallel()

	waitModel := &fakeModel{responses: []ant.ModelResponse{
		{Done: false, Messages: []ant.Message{
			ant.ToolCallMessage{ToolCallID: "call1", Name: "wait", Arguments: json.RawMessage(`{}`)},
			ant.ToolCallMessage{ToolCallID: "call2", Name: "wait", Arguments: json.RawMessage(`{}`)},
		}},
	}}

	res, err := ant.NewAgent(waitModel, ant.WithTools(newWaitTool())).Run(t.Context(), "wait for two replies")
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
	if !reflect.DeepEqual(gotIDs, []string{"call1", "call2"}) {
		t.Errorf("Pending IDs = %v, want [call1 call2]", gotIDs)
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
