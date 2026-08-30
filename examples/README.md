# Examples

Needs `OPENROUTER_API_KEY` to run. All example use the model `openai/gpt-4-turbo`.

WARNING: Costs real money to run!

1. `basic`: the smallest agent — one tool, one question.
2. `multi_tool_events`: an agent picks between two tools across turns;
   `WithMaxTurns` caps the run, `WithOnTurnComplete` reports on each turn.
3. `complex_params`: a tool argument struct with a nested struct, a
   list, and an optional field — shows how much shape a tool's
   parameters can have.
4. `tool_error`: a tool returns an error; the agent sees it as a
   failed tool call and recovers instead of the run failing.
5. `interactive`: a chat loop where `WithMessages` feeds each reply's
   messages back in, so the agent remembers earlier turns.
6. `pending_resume`: a tool call pauses the run with `ErrPending`; the run
   state is saved to disk and resumed with `Agent.Resume` in a later
   process, once a reply is available.

```bash
export OPENROUTER_API_KEY=...
go run ./examples/basic
go run ./examples/multi_tool_events
go run ./examples/complex_params
go run ./examples/tool_error
go run ./examples/interactive
go run ./examples/pending_resume "Deploy version 2.3 to production."
go run ./examples/pending_resume "Approved, go ahead."
```
