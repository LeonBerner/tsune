# 0037: Jidoka has no MCP server

*   **Status:** Accepted
*   **Date:** 2026-12-26

## Context

Before this decision, Tsune had an MCP server at `POST /mcp`. A generator wrote its tool list from the API
contract ([ADR 0003](0003-api-contract.md)). A bot or an assistant used the tools to start, read and decide
jobs.

The server had a cost:

- **Code.** The handler, a generator, a proto option, a job source and a card in the web app
  existed only for MCP. Each change of the API also changed the tool list, its test and its guide.
- **Timing.** The product was in a redesign. Each part that stayed had to change with it.
- **Use.** For a developer tool, an MCP server costs more to use than a command line. An agent
  loads every tool definition into its context, and a person cannot run a tool by hand.
- **No second action.** Each tool ran a procedure of the run API, so the run API can do all that
  the tools did.

Jidoka has no users, so nothing depends on the endpoint
([ADR 0002](0002-no-backward-compatibility.md)).

## Decision

- **No MCP server.** The API contract has no option for it, and no generator makes tools.
- **The commands replace it.** `tsune job`, `project`, `watch`, `reload`, `blame` and `eval` print JSON with
  `--json`. `tsune api` describes the API.
- **An agent skill is the plan.** It will say how an agent uses the commands, and it does not exist yet.
- **The run API stays open.** A bot can call the same procedures over Connect with its token. The `run` and
  `read` scopes limit the token.

This decision is not about the MCP servers that an agent in a step uses. The harnesses still name
those tool calls, and the push guard still watches `.mcp.json`.

## Consequences

- The API contract makes the Go messages, the Connect handlers and the TypeScript client, and
  nothing else.
- A job that a bot starts has the source `api`.
- A bot that used MCP must call the run API.
- Until the skill exists, an agent finds the actions in the help of the commands and in `tsune api`.
