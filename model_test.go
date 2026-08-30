package ant

import (
	"encoding/json"
	"reflect"
	"testing"
	"testing/quick"
)

func TestMessagesJSONRoundTrip(t *testing.T) {
	t.Parallel()

	messages := Messages{
		UserMessage{Content: "hi"},
		AssistantMessage{Content: "hello"},
		SystemMessage{Content: "sys"},
		ToolCallMessage{ID: "id1", ToolCallID: "call1", Name: "wait", Arguments: json.RawMessage(`{"x":1}`)},
		ToolOutputMessage{ToolCallID: "call1", Content: "reply"},
		ReasoningMessage{Opaque: json.RawMessage(`{"step":1}`)},
	}

	data, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("Marshal: unexpected error: %v", err)
	}

	var got Messages
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: unexpected error: %v", err)
	}

	if !reflect.DeepEqual(got, messages) {
		t.Errorf("round trip = %+v, want %+v", got, messages)
	}
}

func TestMessagesJSONRoundTripProperty(t *testing.T) {
	t.Parallel()

	property := func(kinds []uint8, values []string) bool {
		value := func(i int) string {
			if len(values) == 0 {
				return ""
			}

			return values[i%len(values)]
		}
		raw := func(v string) json.RawMessage {
			data, _ := json.Marshal(v)
			return data
		}

		messages := make(Messages, 0, len(kinds))
		for i, kind := range kinds {
			v := value(i)
			switch kind % 6 {
			case 0:
				messages = append(messages, UserMessage{Content: v})
			case 1:
				messages = append(messages, AssistantMessage{Content: v})
			case 2:
				messages = append(messages, SystemMessage{Content: v})
			case 3:
				messages = append(messages, ToolCallMessage{
					ID:            v,
					ToolCallID:    value(i + 1),
					Name:          value(i + 2),
					Arguments:     raw(value(i + 3)),
					ArgumentError: value(i + 4),
				})
			case 4:
				messages = append(messages, ToolOutputMessage{
					ToolCallID: v,
					Content:    value(i + 1),
					Error:      value(i + 2),
				})
			case 5:
				messages = append(messages, ReasoningMessage{
					Opaque: raw(v),
				})
			}
		}

		data, err := json.Marshal(messages)
		if err != nil {
			return false
		}

		var got Messages
		if err := json.Unmarshal(data, &got); err != nil {
			return false
		}

		return reflect.DeepEqual(got, messages)
	}

	if err := quick.Check(property, nil); err != nil {
		t.Error(err)
	}
}

func TestMessagesUnmarshalUnknownKind(t *testing.T) {
	t.Parallel()

	var messages Messages
	err := json.Unmarshal([]byte(`[{"kind":"bogus","data":{}}]`), &messages)
	if err == nil {
		t.Fatal("Unmarshal: expected error for unknown kind, got nil")
	}
}

type unknownMessage struct{}

func (unknownMessage) message() {}

func TestMessagesJSONErrors(t *testing.T) {
	testCases := []struct {
		desc string
		run  func() error
	}{
		{
			desc: "unknown message",
			run: func() error {
				_, err := json.Marshal(Messages{unknownMessage{}})
				return err
			},
		},
		{
			desc: "invalid message JSON",
			run: func() error {
				_, err := json.Marshal(Messages{ReasoningMessage{Opaque: json.RawMessage(`{`)}})
				return err
			},
		},
		{
			desc: "invalid envelope JSON",
			run: func() error {
				var messages Messages
				return json.Unmarshal([]byte(`{}`), &messages)
			},
		},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			if err := tC.run(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
