package ant

import (
	"encoding/json"
	"testing"
)

func TestFromResponseOutputItemsEmptyArguments(t *testing.T) {
	output := []json.RawMessage{
		json.RawMessage(`{"type":"function_call","id":"fc1","call_id":"call1","name":"noop","arguments":""}`),
	}

	messages, _ := fromResponseOutputItems(output)

	if len(messages) != 1 {
		t.Fatalf("len(messages) = %d, want 1", len(messages))
	}

	call, ok := messages[0].(ToolCallMessage)
	if !ok {
		t.Fatalf("messages[0] = %T, want ToolCallMessage", messages[0])
	}
	if call.ArgumentError != "" {
		t.Errorf("ArgumentError = %q, want empty; a zero-argument tool call must not be flagged as invalid", call.ArgumentError)
	}
}
