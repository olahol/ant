package ant

import (
	"context"
	"encoding/json"
	"testing"
)

type noArgs struct{}

func TestToolExecuteEmptyArguments(t *testing.T) {
	tool := NewTool("noop", "does nothing", func(_ context.Context, _ noArgs) (string, error) {
		return "ok", nil
	})

	testCases := []struct {
		desc      string
		args      json.RawMessage
		wantError bool
	}{
		{desc: "nil arguments", args: nil},
		{desc: "empty string arguments", args: json.RawMessage("")},
		{desc: "invalid arguments", args: json.RawMessage(`{`), wantError: true},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			got, err := tool.Execute(t.Context(), tC.args)
			if tC.wantError {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute() error = %v, want nil", err)
			}
			if got != "ok" {
				t.Errorf("Execute() = %q, want %q", got, "ok")
			}
		})
	}
}
