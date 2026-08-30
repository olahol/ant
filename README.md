# ant

[![Go Reference](https://pkg.go.dev/badge/github.com/olahol/ant.svg)](https://pkg.go.dev/github.com/olahol/ant)

> Minimalist agent framework.

## Description

`ant` is tiny, zero dependency, agent framework. It aims to be the
simplest possible way to define useful AI agents.

Unlike other AI agent frameworks it does not try to implement all model
features nor does it try to be token optimal, instead the goal is to be
ergonomic and easy to experiment with.

By default an `ant` agent has no tools, and only a generic system prompt
("You are a helpful assistant."). It is up to the developer to provide
practical set of tools and clear instructions.

## Install

```bash
go get github.com/olahol/ant
```

## Example

```go
package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/olahol/ant"
)

func main() {
	getTime := func(_ context.Context, args struct{ TimeZone string }) (string, error) {
		loc, err := time.LoadLocation(args.TimeZone)
		if err != nil {
			return "", fmt.Errorf("invalid timezone: %w", err)
		}
		return time.Now().In(loc).Format(time.RFC1123), nil
	}

	agent := ant.NewAgent(
		ant.NewOpenRouterModel(http.DefaultTransport, OPEN_ROUTER_KEY, "openai/gpt-4-turbo"),
		ant.WithSystemPrompt("You are a helpful assistant who can answer questions about the time anywhere in the world."),
		ant.WithTools(ant.NewTool("get_time", "Get the current time for a given timezone.", getTime)),
	)

	res, err := agent.Run(context.Background(), "What is the time in New Zealand?")
	if err != nil {
		fmt.Println("error:", err)
		return
	}

	fmt.Println(res.Output)
}
```

See [examples/](examples/) for more.

## License

MIT
