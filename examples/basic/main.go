// Package main implements a basic agent with one tool, asked a single question.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/olahol/ant"
)

func getWeather(_ context.Context, args struct {
	City string `desc:"City to get the weather for."`
}) (string, error) {
	return fmt.Sprintf("The weather in %s is sunny and 22°C.", args.City), nil
}

func main() {
	model := ant.NewOpenRouterModel(http.DefaultTransport, os.Getenv("OPENROUTER_API_KEY"), "openai/gpt-4-turbo")

	agent := ant.NewAgent(
		model,
		ant.WithSystemPrompt("You are a helpful assistant who can answer questions about the weather."),
		ant.WithTools(ant.NewTool("get_weather", "Get the current weather for a city.", getWeather)),
	)

	res, err := agent.Run(context.Background(), "What is the weather in Tokyo?")
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Println(res.Output)
}
