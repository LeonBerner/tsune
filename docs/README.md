# Documentation

Each page covers one topic. It says what the thing is, then how to set it up, then the reference,
then how it works. Choose your path:

| You want to | Start with |
| --- | --- |
| [Use Tsune](#use-tsune), alone or with a team | [Quick start](quick-start.md) |
| [Build with Tsune](#build-with-tsune): your own pipelines, agents and scripts | [Pipelines](pipelines.md) |
| [Change the code](#change-the-code) of Tsune | [Set up and contribute](dev/setup.md) |

## Use Tsune

| Page | Use it to |
| --- | --- |
| [Quick start](quick-start.md) | Go from an empty folder to your first merged pull request |
| [The terminal interface](terminal.md) | Answer what needs you, and look at each job |
| [Commands](commands.md) | Look up every command, its exit codes and its JSON |
| [Gates](gates.md) | Pause a job until a person approves it |
| [Push guard](push-guard.md) | Choose which changes Tsune holds before a push, and allow a held push |
| [PR Steward](pr-steward.md) | Let Tsune fix failed checks, conflicts and review comments on its pull requests |
| [Find the job behind a line](blame.md) | See which job a line of code came from, and why the job ran |
| [Configuration](configuration.md) | Look up every setting of `config.yaml` and `runner.yaml` |
| [Credentials](credentials.md) | Choose the keys and tokens that steps get, and keep them out of steps |
| [Sandbox and isolation](sandbox.md) | Limit what a step can read, write and reach |
| [Runners](runners.md) | Add a local, Docker or Kubernetes runner, and choose the jobs that it takes |
| [Warm workspaces](warm-workspaces.md) | Start runs from a workspace that is already set up |
| [Docker](docker.md) | Run the control plane and a runner in one container |
| [Reach Tsune from another device](remote-access.md) | Use Tsune through a VPN, a tunnel or a reverse proxy |

### Start jobs from issues

| Page | Use it to |
| --- | --- |
| [GitHub Issues](github-issues.md) | Start a job when someone labels a GitHub issue |
| [Linear](linear.md) | Start a job when someone hands a Linear issue to Tsune |
| [Forgejo](forgejo.md) | Work on repositories on a Forgejo server, such as Codeberg |
| [Issue trackers](trackers.md) | Choose a pipeline per issue, and see what every tracker does |

### What Tsune protects

| Page | Use it to |
| --- | --- |
| [Security](../SECURITY.md) | See what a step can do, and what Tsune protects |
| [Runner security](runner-security.md) | See what a step can reach on each kind of runner |
| [Access](access.md) | See who can read and write what through Tsune |

### For a team, or a server

| Page | Use it to |
| --- | --- |
| [People and tokens](people.md) | Invite people, set their roles and make API tokens |
| [GitHub App](github-app.md) | Give each run a short-lived token for its own repository |
| [VM deployment](vm-deployment.md) | Run the control plane and a runner on a VM |
| [GKE releases](gke-releases.md) | Release new images to a GKE cluster, with a backup first |
| [Monitoring](monitoring.md) | Send job traces, scrape metrics, and export a job's events |
| [Repository access for other agents](other-agents.md) | Let a coding agent outside Tsune read what its owner may read on GitHub and Forgejo |

## Build with Tsune

| Page | Use it to |
| --- | --- |
| [Pipelines](pipelines.md) | Write pipelines: steps, inputs, retries and timeouts |
| [Factory](factory.md) | Change, check and reload the factory, and find each of its topics |
| [Pipeline recipes](recipes.md) | Copy a pipeline for a review by a second model, a change in several repositories or formal checks |
| [Agents and skills](agents-and-skills.md) | Write agents, give them skills, and choose a harness, a model and an effort |
| [Repository files](repository-files.md) | Give a repository its own agents and skills, for each person who runs Tsune on it |
| [Step reference](step-reference.md) | Look up the commands, variables and files that a step can use |
| [Checks](checks.md) | Declare the checks that every change must pass, and add formal checks |
| [Merging](merging.md) | Choose a merge policy, and see what a change needs before it merges |
| [Linked jobs](linked-jobs.md) | Start a job from another job, after a merge or in several repositories |
| [Automations](automations.md) | Start jobs on a cron schedule |
| [Home repositories](home-repository.md) | Share a factory across repositories, and turn one request into work in each of them |
| [Budgets and prices](budgets.md) | Limit what a job or a day can spend |
| [Evals](evals.md) | Run past jobs again with a changed factory, and compare the results |
| [Commands in a script](commands.md#use-a-command-in-a-script) | Start and decide jobs from a script, with JSON and exit codes |
| [Run API](run-api.md) | Start, follow and decide jobs from any system |
| [Job events](job-events.md) | Look up the types of the events of a job, and their fields |
| [Runner protocol](runner-protocol.md) | Write a runner, or check one with the conformance suite |
| [Examples](../examples/README.md) | See the files that `tsune init` writes, the built-in factory files and the recipes |

## Change the code

| Page | Use it to |
| --- | --- |
| [Set up and contribute](dev/setup.md) | Build, test and generate, and open a pull request |
| [Architecture](../ARCHITECTURE.md) | See the parts of Tsune and the life of a job |
| [Glossary](../GLOSSARY.md) | Look up the words that Tsune uses |
| [Vision](../VISION.md) | See what Tsune is for, and where it goes |
| [Change paths](dev/change-paths.md) | Find each file to touch for a job field, an option of an agent, a setting, a harness, a merge rule, a command or the API |
| [Jobs and runs](dev/jobs-and-runs.md) | Keep the lock order, the leases, the outbox and the workflow correct |
| [Security in the code](dev/security.md) | Keep the rules on access, credentials and what Tsune does not trust |
| [Service level objectives](dev/slo.md) | See how fast the control plane works at scale, and run the load harness |
| [Measure the router](dev/router.md) | Compare the `core` router skill of our template with a factory without it |
| [Web app](dev/web.md) | Change the web app, and check its screens |
| [Design system](design-system.md) | Build web app screens with the tokens, the components and the mark |
| [Public site](public-site.md) | Change and publish the public site, and keep its look |
| [Writing](writing.md) | Write docs, comments and pull requests in short, plain sentences |
| [Releasing](releasing.md) | Title commits, release a version, and replace the signing key |
| [Architecture decisions](adr/README.md) | Read why Tsune is built the way it is |
