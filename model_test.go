package ant_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/olahol/ant"
)

func TestMessagesJSONRoundTrip(t *testing.T) {
	t.Parallel()

	messages := ant.Messages{
		ant.UserMessage{Content: "hi"},
		ant.AssistantMessage{Content: "hello"},
		ant.SystemMessage{Content: "sys"},
		ant.ToolCallMessage{ID: "id1", ToolCallID: "call1", Name: "wait", Arguments: json.RawMessage(`{"x":1}`)},
		ant.ToolOutputMessage{ToolCallID: "call1", Content: "reply"},
		ant.ReasoningMessage{Opaque: json.RawMessage(`{"step":1}`)},
	}

	data, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("Marshal: unexpected error: %v", err)
	}

	var got ant.Messages
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: unexpected error: %v", err)
	}

	if !reflect.DeepEqual(got, messages) {
		t.Errorf("round trip = %+v, want %+v", got, messages)
	}
}

func TestMessagesUnmarshalUnknownKind(t *testing.T) {
	t.Parallel()

	var messages ant.Messages
	err := json.Unmarshal([]byte(`[{"kind":"bogus","data":{}}]`), &messages)
	if err == nil {
		t.Fatal("Unmarshal: expected error for unknown kind, got nil")
	}
}
