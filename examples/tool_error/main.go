// Package main implements an agent that recovers from a tool error.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/olahol/ant"
)

var discountCodes = map[string]float64{
	"SAVE10": 0.10,
	"SAVE20": 0.20,
}

func applyDiscount(_ context.Context, args struct {
	Code  string  `desc:"Discount code to apply."`
	Total float64 `desc:"Order total before discount."`
}) (string, error) {
	pct, ok := discountCodes[args.Code]
	if !ok {
		return "", fmt.Errorf("unknown discount code: %s", args.Code)
	}

	return fmt.Sprintf("%.2f", args.Total*(1-pct)), nil
}

func main() {
	model := ant.NewOpenRouterModel(http.DefaultTransport, os.Getenv("OPENROUTER_API_KEY"), "openai/gpt-4-turbo")

	agent := ant.NewAgent(
		model,
		ant.WithSystemPrompt("You are a checkout assistant. If a discount code fails, tell the customer and give them the total without it."),
		ant.WithTools(ant.NewTool("apply_discount", "Apply a discount code to an order total.", applyDiscount)),
	)

	// SAVE99 does not exist, so the tool returns an error. The agent sees
	// the error as a tool result and answers instead of the run failing.
	res, err := agent.Run(
		context.Background(),
		"My order total is $80. Apply discount code SAVE99.",
	)
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Println(res.Output)
}
