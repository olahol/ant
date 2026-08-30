// Package main implements an agent that pauses on a tool call awaiting
// approval, and resumes in a second, separate process invocation once a
// reply is available.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"github.com/olahol/ant"
)

const stateFile = "state.json"

func requestApproval(_ context.Context, args struct {
	Summary string `desc:"What needs approval, in one sentence."`
}) (string, error) {
	fmt.Printf("Waiting for approval: %s\n", args.Summary)
	return "", ant.ErrPending
}

func newAgent() *ant.Agent {
	model := ant.NewOpenRouterModel(http.DefaultTransport, os.Getenv("OPENROUTER_API_KEY"), "openai/gpt-4-turbo")

	return ant.NewAgent(
		model,
		ant.WithSystemPrompt("You are a deployment assistant. Before doing anything risky, call request_approval and wait. Once its result arrives, confirm what was approved."),
		ant.WithTools(ant.NewTool("request_approval", "Ask a human to approve an action and wait for their reply.", requestApproval)),
	)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Println("usage: go run . <task>          (first call)")
		fmt.Println("       go run . <approver reply> (second call, once state.json exists)")
		os.Exit(1)
	}
	arg := os.Args[1]

	ctx := context.Background()
	agent := newAgent()

	data, err := os.ReadFile(stateFile)
	switch {
	case os.IsNotExist(err):
		err = start(ctx, agent, arg)
	case err != nil:
		// fall through with the read error
	default:
		err = resume(ctx, agent, data, arg)
	}

	if err != nil {
		fmt.Println("error:", err)
	}
}

func start(ctx context.Context, agent *ant.Agent, task string) error {
	res, err := agent.Run(ctx, task)
	if err != nil {
		return err
	}

	if !res.Pending {
		fmt.Println(res.Output)
		return nil
	}

	data, err := json.Marshal(res.Messages)
	if err != nil {
		return err
	}

	if err := os.WriteFile(stateFile, data, 0o644); err != nil {
		return err
	}

	fmt.Println("Paused, waiting for approval. Run again with the approver's reply to resume.")
	return nil
}

func resume(ctx context.Context, agent *ant.Agent, data []byte, reply string) error {
	var messages ant.Messages
	if err := json.Unmarshal(data, &messages); err != nil {
		return err
	}

	pending := messages.Pending()
	if len(pending) == 0 {
		return fmt.Errorf("no pending tool call found in %s", stateFile)
	}

	results := make([]ant.ToolOutputMessage, len(pending))
	for i, call := range pending {
		results[i] = ant.ToolOutputMessage{ToolCallID: call.ToolCallID, Content: reply}
	}

	res, err := agent.Resume(ctx, messages, results)
	if err != nil {
		return err
	}

	if err := os.Remove(stateFile); err != nil {
		return err
	}

	fmt.Println(res.Output)
	return nil
}
