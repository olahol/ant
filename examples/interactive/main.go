// Package main implements an interactive agent that remembers reminders across turns.
package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/olahol/ant"
)

func addReminder(_ context.Context, args struct {
	Text string `desc:"What to be reminded of."`
	When string `desc:"When to be reminded, e.g. 'tomorrow at 9am'."`
}) (string, error) {
	return fmt.Sprintf("Reminder set: %q at %s.", args.Text, args.When), nil
}

func main() {
	agent := ant.NewAgent(
		ant.NewOpenRouterModel(http.DefaultTransport, os.Getenv("OPENROUTER_API_KEY"), "openai/gpt-4-turbo"),
		ant.WithSystemPrompt("You are a reminders assistant. Track what the user has asked to be reminded of."),
		ant.WithTools(ant.NewTool("add_reminder", "Add a reminder.", addReminder)),
	)

	// history is fed back into every call via WithMessages, so the agent
	// can recall reminders it set in earlier turns.
	var history []ant.Message

	fmt.Println("Set reminders, or ask what you have. Type 'exit' to quit.")

	scanner := bufio.NewScanner(os.Stdin)
	for fmt.Print("> "); scanner.Scan(); fmt.Print("> ") {
		input := scanner.Text()
		if input == "exit" {
			break
		}

		res, err := agent.Run(context.Background(), input, ant.WithMessages(history))
		if err != nil {
			fmt.Println("error:", err)
			continue
		}

		history = res.Messages
		fmt.Println(res.Output)

		if scanner.Err() != nil {
			fmt.Println("error:", scanner.Err())
			break
		}
	}
}
