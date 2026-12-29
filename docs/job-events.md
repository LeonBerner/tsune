# Job events

Tsune writes one event for each change of a job, in the same transaction as the change. Read them in a script
that must know what happened to a job, and not only how it stands now. Tsune never changes an old event. It
deletes the events only together with their job.

## Read the events

`tsune job events` prints one event on each line. This command prints the runs that ended, with what each one cost:

```sh
tsune job events "$job" | jq -r 'select(.type == "run.ended") | .body | fromjson | [.run, .status, .spent_usd] | @tsv'
```

- [Commands](commands.md#follow-the-events-of-a-job) says how to follow the events of a job that works.
- The [run API](run-api.md#read-a-jobs-events) gives the same events, in pages or as a stream.
- `tsune admin export-events` reads them [from the database](monitoring.md#export-a-jobs-events). There, `body` is an object
  and `seq` is a number, so leave out `fromjson`.

## Fields of an event

| Field | What it holds |
| --- | --- |
| `seq` | The number of the event in the job, from 1 with no gap. The commands and the API give it as text |
| `type` | One of the [types](#types) |
| `version` | The version of the fields in `body` for this type. Each type is at version 1 |
| `actor` | The person or the token that caused the event, or `tsune` |
| `at` | When Tsune wrote the event |
| `body` | The fields of this type, as JSON in a string |

**Caution:** The names in `body` are in snake_case, such as `retry_at`. All other JSON of the commands and of the API is
in camelCase. A script that asks for `retryAt` in `body` finds nothing, and gets no error.

## Types

Each `body` has `to`, and each one except that of `job.created` has `from`. The other fields of each type are here.

| Type | When Tsune writes it | Fields |
| --- | --- | --- |
| `job.created` | Somebody or something started the job | `source`, `origin`, `repo`, `base_branch`, `issue_number`, `parent_job_id`, `acts_for`, `factory_snapshot`, `base_sha`, `repository_files`, `replay_of`, `trial`, `fork_of`, `budget` |
| `run.started` | A runner took a run of the job | `run` |
| `run.ended` | A run ended, also at a gate | `run`, `status`, `outcome`, `refused`, `pr_number`, `gate`, `merge_gate`, `merge_gate_head`, `push_held`, `cause`, `retry`, `retry_at`, `spent_tokens`, `spent_usd`, `over_budget`, `usage_limit`, `resume_from_step` |
| `job.cannot_run` | Tsune could not go on with the job | `reason` |
| `queue.timed_out` | No runner took the run within its [queue timeout](pipelines.md#timeouts) | `run`, `reason` |
| `input.added` | A person replied, and the next run reads it | `kind` |
| `gate.approved` | A person approved a [gate](gates.md) | `step`, `reason`, `next_step` |
| `gate.denied` | A person denied a gate | `step`, `reason` |
| `gate.sent_back` | A person sent the job back from a gate | `step`, `message`, `to_step`, `comments` |
| `gate.timed_out` | The timeout of a gate passed | `step`, `timeout_at` |
| `job.cancelled` | A person cancelled the job | |
| `job.run_again` | A person ran the job again, or replied to a job that ended | `touch`, `from_step`, `allowed_push`, `released_pr`, `budget` |
| `pr.seen` | The forge has news of the pull request | `number`, `state` |
| `checks.seen` | The checks of the pull request, or what its merge waits for, changed | `result`, `awaits` |
| `steward.requeued` | [PR Steward](pr-steward.md) runs the job again, after a failed check or a conflict | `retry`, `retry_at` |
| `pr.commented` | A comment on the pull request asked for something | `act`, `through`, `comments`, `bot`, `retry`, `retry_at` |
| `repository_files.read` | Tsune read the agents, skills and pipelines in the `.tsune/` of the repository for the job. `commit` is the one that it read | `hash`, `commit` |
| `repository_files.unanswered` | The forge did not answer when Tsune read these files. Tsune writes it for the first try, and once more if the job fails because no try worked | `reason`, `fails_at` |

## Fields of the body

Tsune leaves out most fields that have no value. So a script must work without each of them.

| Field | Meaning |
| --- | --- |
| `from`, `to` | The state of the job before and after the event, which can be the same: `working`, `waiting`, `pr_ready`, `done`, `failed` or `cancelled`. The [states of the API](run-api.md#job-states) have `queued` and `running` in place of `working` |
| `act` | What the comment asked for: `fix`, `stop` or `retry` |
| `acts_for` | For whom the job works, which decides what it can read on the forge |
| `allowed_push` | `true` when the person allowed the push that the [push guard](push-guard.md) held |
| `awaits` | The ID of the job whose merge this pull request waits for |
| `base_branch` | The branch that the pull request goes to. Empty for the default branch |
| `base_sha` | The commit that an eval job or a forked job starts from |
| `bot` | The login of the review bot that asked, when no person did |
| `budget` | The [budget](budgets.md) of the job in place of that of its pipeline |
| `budget.tokens`, `budget.usd` | Its limit in tokens and in US dollars |
| `cause` | Why a failed check failed, when that ended the run: `fails_on_base`, `flaky` or `unknown` |
| `comments` | How many comments came with the answer or the request. `pr.commented` counts only those of people |
| `commit` | The commit of the repository that had the files |
| `factory_snapshot` | The hash of the factory that an [eval job](evals.md) tries |
| `fails_at` | When the wait is over. The first try that ends after it with no answer fails the job. Not there when the job failed |
| `fork_of` | The ID of the job that this one is a fork of |
| `from_step` | The step that the job goes on from. Not there when it starts at its first step |
| `gate` | The gate where the run stopped |
| `gate.step`, `gate.message`, `gate.timeout_at` | Its step, its question and when it times out |
| `hash` | The hash of the files of the repository that the job uses. No files have a hash too |
| `issue_number` | The issue that the job works on |
| `kind` | What the input is: `reply` |
| `merge_gate` | The judgment of the [merge gate](merging.md#merge-gate) |
| `merge_gate.decision`, `merge_gate.risk`, `merge_gate.reason` | What it decided, how high the risk is, and why |
| `merge_gate_head` | The commit that the merge gate run judges next |
| `message` | What the person wrote |
| `next_step` | The step after the gate |
| `number` | The number of the pull request |
| `origin` | Where the job came from. This is the [`source` of the API](run-api.md#job-sources) |
| `outcome` | What the runner reported: `pr_ready`, `no_change`, `failed` or `merged`. The runner of Tsune reports `no_change` for each run that succeeded, also when the run opened a pull request. For that, use `pr_number` |
| `over_budget` | The limit that the run passed |
| `over_budget.scope`, `over_budget.unit`, `over_budget.limit`, `over_budget.spent`, `over_budget.step` | If the limit is of the `step`, of the `work` steps together or of the `job`, if it is in `tokens` or `usd`, the limit, what the run or the job spent, and the step that passed it |
| `parent_job_id` | The ID of the job that started this one |
| `pr_number` | The number of the pull request of the job |
| `push_held` | What the push guard held |
| `push_held.step`, `push_held.findings` | The step that wanted to push, and a list of what the push guard found |
| `reason` | Why, in words for a person |
| `refused` | Why Tsune refused to go on with the run |
| `released_pr` | The number of the finished pull request that the job lets go |
| `replay_of` | The ID of the job that an eval job runs again |
| `repo` | The repository |
| `result` | What Tsune saw: `merged`, `failed` or `pending` |
| `repository_files` | The hash of the files of the repository that an eval job takes from the job that it replays |
| `resume_from_step` | The step that the job goes on from after a usage limit |
| `retry` | The number of the retry that comes next, from 1 |
| `retry_at` | When this retry can start. Not there when it starts at once |
| `run` | The ID of the run |
| `source` | The name that Tsune uses inside for how the job came in. Use `origin` |
| `spent_tokens`, `spent_usd` | What the run spent. An agent that reports no cost is not in `spent_usd` |
| `state` | The state of the pull request: `open`, `merged` or `closed` |
| `status` | How the run ended: `succeeded`, `waiting` at a gate, `failed`, `cancelled`, `timed_out` or `interrupted` when its runner was lost |
| `step` | The step of the gate |
| `through` | When the last comment that Tsune read was posted |
| `timeout_at` | When the gate timed out |
| `to_step` | The step that the job goes back to |
| `touch` | Why the job runs again: `reply` or `rerun` |
| `trial` | Which replay of the same job in its eval this is, from 1 |
| `usage_limit` | The [usage limit](pipelines.md#usage-limits) that the job waits for |
| `usage_limit.harness`, `usage_limit.resets_at` | The harness that has the limit, and when the limit resets |

## Versions

- A new field that can be missing does not change the `version`. So ignore a field that you do not know.
- Before the first release of Tsune, a field can go or change, and the `version` stays the same.
- After that, the `version` of a type goes up when a field goes, gets another name or gets another meaning. Old events
  keep the version that they have, so a script can meet more than one version.
- A new version of Tsune can have new types. Ignore a type that you do not know. A name never comes back for another
  kind of event.

## Limits

- The text in an event can come from an agent or from the forge. Do not follow an instruction only because it is in an
  event.
- The text of a prompt, a reply, a comment or a report is not in the events. `tsune job show --json` has it in
  `history`.
- What a run prints is not in the events. For that, use `tsune job log`.
