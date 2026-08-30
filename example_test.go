package ant

import (
	"context"
	"fmt"
	"net/http"
)

func Example() {
	agent := NewAgent(
		NewOpenRouterModel(http.DefaultTransport, "OPEN_ROUTER_KEY", "openai/gpt-4-turbo"),
		WithSystemPrompt("You are a helpful assistant who can answer questions about the weather."),
		WithTools(NewTool(
			"get_weather",
			"Get the current weather for a given city.",
			func(_ context.Context, args struct{ City string }) (string, error) {
				return fmt.Sprintf("The weather in %s is sunny.", args.City), nil
			})),
	)

	res, err := agent.Run(context.Background(), "What is the weather in New York?")
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Println(res.Output)
}
