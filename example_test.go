package ant_test

import (
	"context"
	"fmt"
	"net/http"

	"github.com/olahol/ant"
)

func Example() {
	agent := ant.NewAgent(
		ant.NewOpenRouterModel(http.DefaultTransport, "OPEN_ROUTER_KEY", "openai/gpt-4-turbo"),
		ant.WithSystemPrompt("You are a helpful assistant who can answer questions about the weather."),
		ant.WithTools(ant.NewTool(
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
