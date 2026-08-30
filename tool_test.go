package ant_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/olahol/ant"
)

type noArgs struct{}

func TestToolExecuteEmptyArguments(t *testing.T) {
	tool := ant.NewTool("noop", "does nothing", func(_ context.Context, _ noArgs) (string, error) {
		return "ok", nil
	})

	testCases := []struct {
		desc string
		args json.RawMessage
	}{
		{desc: "nil arguments", args: nil},
		{desc: "empty string arguments", args: json.RawMessage("")},
	}

	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			t.Parallel()

			got, err := tool.Execute(t.Context(), tC.args)
			if err != nil {
				t.Fatalf("Execute() error = %v, want nil", err)
			}
			if got != "ok" {
				t.Errorf("Execute() = %q, want %q", got, "ok")
			}
		})
	}
}
