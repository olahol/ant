// Package main implements an agent whose tool takes nested, list, and optional parameters.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/olahol/ant"
)

type OrderItem struct {
	Product  string `desc:"Product name."`
	Quantity int    `desc:"Number of units."`
}

type ShippingAddress struct {
	Street  string `desc:"Street address."`
	City    string `desc:"City."`
	Zip     string `desc:"Postal code."`
	Country string `json:"country,omitempty" desc:"Country, if not the seller's default."`
}

func createOrder(_ context.Context, args struct {
	Items    []OrderItem     `desc:"Line items in the order."`
	Shipping ShippingAddress `desc:"Address to ship the order to."`
}) (string, error) {
	units := 0
	for _, item := range args.Items {
		units += item.Quantity
	}

	return fmt.Sprintf("Order placed: %d unit(s) shipping to %s, %s.", units, args.Shipping.City, args.Shipping.Zip), nil
}

func main() {
	model := ant.NewOpenRouterModel(http.DefaultTransport, os.Getenv("OPENROUTER_API_KEY"), "openai/gpt-4-turbo")

	agent := ant.NewAgent(
		model,
		ant.WithSystemPrompt("You are an order-taking assistant. Place the order from what the customer says."),
		ant.WithTools(ant.NewTool("create_order", "Create an order with line items and a shipping address.", createOrder)),
	)

	res, err := agent.Run(
		context.Background(),
		"I want 2 mugs and 1 teapot, ship to 12 Baker Street, London, NW1 6XE.",
	)
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Println(res.Output)
}
