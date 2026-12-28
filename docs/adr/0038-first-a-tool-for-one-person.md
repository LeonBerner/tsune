# 0038: Tsune is first a tool for one person, in the terminal

*   **Status:** Accepted. Most of it is built.
    [What does not exist yet](#what-does-not-exist-yet) lists the rest
*   **Date:** 2026-12-26
*   **Epic:** [#844](https://github.com/LeonBerner/tsune/issues/844)

## Context

Tsune was built as a tool for a team. It has a control plane, a web app, members and roles, and a person had
to start the runners apart from it. It has no users, and nobody needs the team parts today. One person wants
to start it on one machine, work in the terminal, and later use more machines.

The owner did research in December 2026. It looked at comparable tools, at systems with many
machines, at the security of agents, and at how a person extends a tool. The notes are with the
owner and not in this repository, so the findings here are a summary:

- **Hosted parts ended.** Of the tools that we looked at, several ended their hosted part in 2026
  and kept the local part. We found no tool that runs a pipeline with gates on the machines of
  the person, ends in a pull request and needs no account.
- **A step on the same machine is the main threat.** The attacks that we found had three forms:
  - An agent approved its own action through a settings file.
  - A web page called a local service that did not check the origin of the request.
  - A step took secrets from its environment.

  What a step can reach matters more than the type of the credential.
- **One coordinator is common.** Each job runner that we looked at has one coordinator and no
  election. Tools with a server on each machine still give shared work to one of them.
- **A thin interface can be replaced.** One tool replaced its whole terminal interface, and the
  new one used the same server.
- **Commands cost an agent less than a tool server.** [ADR 0037](0037-no-mcp-server.md) has the
  decision that followed.
- **A copy of the defaults goes stale.** A tool that copies its defaults into the folder of a
  person cannot update them. A tool that lays the files of the person over its defaults needs
  commands that show the result.
- **A file from a repository must not say what runs.** Each incident with hooks that we found
  had this cause. The decision about layers follows it.

## Decision

- **One person first.** The first version is for one person on one machine. One command starts
  it, and it needs no settings file. The parts for a team stay, and this decision removes none.
- **The terminal first.** A terminal interface is the main interface, and its first screen is the
  inbox. Each action on a job is also a command that can print JSON. The web app stays.
- **Tsune owns its engine.** It needs no special terminal, and it depends on no code of a terminal. It is to
  report its state with a status protocol that a terminal can read.
- **Parts to build with.** Tsune gives steps, agents, gates, triggers, events and an API. What is
  built in uses only those parts. A new workflow is a pipeline or a recipe, and the engine gets
  only the general part that the workflow needs.
- **Safe by default.** The sandbox of a local runner is on. A step cannot reach the controls of the server, read
  the credential of the person or write a file that the server trusts. Each request needs a
  credential, on loopback too. A person can change a default.
- **Layers.** The defaults live in the program, with one built-in pipeline. The folder of the
  person holds only their changes, and only that folder can replace a built-in file.
  [ADR 0041](0041-the-pipeline-is-tsunes-and-the-agents-are-yours.md) keeps this for the pipeline and its guardrails.
  It takes our skills out of the program, and lets a repository bring agents, skills and steps for one part of a
  pipeline. These files of a repository cannot name a program or a command to run.
- **No hosted service.** Tsune has no server of ours, no account, no relay and no telemetry.
- **More machines later.** Runners on other machines work today. Later each machine runs the same
  server, and one server has the main role for work that needs one owner. Five rules keep this possible:
  1. The server stays two parts in one program: one decides, and one runs steps. They talk
     through the runner protocol.
  2. Every interface uses the API and takes the address of a server.
  3. A job records which machine ran it, and can ask for one.
  4. Each client holds a named credential that a person can remove.
  5. A step can never reach the controls of the server.
- **A small promise, later.** A later record will replace [ADR 0002](0002-no-backward-compatibility.md) and
  name the surface that stays stable. The candidates are the commands with `--json`, their exit codes and
  the revision of the API.

### What does not exist yet

- The report of the state to a terminal, with a status protocol.
- The agent skill of [ADR 0037](0037-no-mcp-server.md).
- The agents, skills and steps of a repository, and a program without our skills
  ([ADR 0041](0041-the-pipeline-is-tsunes-and-the-agents-are-yours.md)).
- One server on each of several machines, with a main role.
- The record that names the stable surface.
- A part of two of the five rules. The commands for tokens, people and maintenance open the database, and do not
  use the API. A job asks for a machine only by a label of its runner.

## Consequences

- `VISION.md` describes a tool for one person, and says which parts are a plan.
- The sandbox, the egress proxy and the checks of each request are part of the first start. Some tools need an
  exception in the sandbox on macOS.
- `tsune init` copies no file of the factory, so a new version also brings new defaults. `tsune setup eject`
  copies a file that a person wants to change.
- A feature with one fixed workflow needs a reason. The first question is whether a pipeline can
  do it.
- The rebuild of the web app waits until the terminal interface had two weeks of use.
- The server is the whole program on a machine, and the runner is its part that runs steps. The
  [glossary](../../GLOSSARY.md) has both words.
- [ADR 0002](0002-no-backward-compatibility.md) still holds until that later record.
