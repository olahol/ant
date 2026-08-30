// Package main implements an agent with two tools, a turn limit, and a per-turn event handler.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/olahol/ant"
)

func checkStock(_ context.Context, args struct {
	Product string `desc:"Product name to check."`
}) (string, error) {
	return fmt.Sprintf("%s: 42 units in stock.", args.Product), nil
}

func calculateShipping(_ context.Context, args struct {
	WeightKg    float64 `desc:"Package weight in kilograms."`
	Destination string  `desc:"Destination country."`
}) (string, error) {
	return fmt.Sprintf("Shipping %.1fkg to %s costs $%.2f.", args.WeightKg, args.Destination, args.WeightKg*7.5), nil
}

func main() {
	model := ant.NewOpenRouterModel(http.DefaultTransport, os.Getenv("OPENROUTER_API_KEY"), "openai/gpt-4-turbo")

	agent := ant.NewAgent(
		model,
		ant.WithSystemPrompt("You are a store assistant. Use tools for stock and shipping questions."),
		ant.WithTools(
			ant.NewTool("check_stock", "Check how many units of a product are in stock.", checkStock),
			ant.NewTool("calculate_shipping", "Calculate the shipping cost for a package.", calculateShipping),
		),
		ant.WithMaxTurns(5),
	)

	res, err := agent.Run(
		context.Background(),
		"Do you have wireless mice in stock, and how much would shipping 2kg to Germany cost?",
		ant.WithOnTurnComplete(func(e ant.TurnCompleteEvent) {
			fmt.Printf("-- turn %d, %d message(s)\n", e.Turn, len(e.TurnMessages))
		}),
	)
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Println(res.Output)
}
