---
name: jobs-decide
description: Use when changing how a job moves between states, in jobs.Decide or the job, event, effect and retry types it reads.
tool: go
command: just verify-jobs-decide
covers:
  - internal/jobs/decide.go
  - internal/jobs/agreement.go
  - api/runner/v1/merge.go#MergeGateAllows
  - internal/jobs/job.go
  - internal/jobs/events.go
  - internal/jobs/effects.go
  - internal/jobs/retry.go
  - internal/jobs/files_unanswered.go
  - internal/jobs/usage_limit.go
sync_commit: 8966d60d7d5e229add68d8992856553b7756ba28
---

# jobs.Decide

This check holds eleven properties of `jobs.Decide` on every sequence of events that a job can
take. `TestDecideHoldsOnEveryBoundedSequence` in `internal/jobs/search_test.go` searches the
sequences breadth first from a new job. At each step it calls the real `jobs.Decide` and checks
the eleven properties. The test calls the code that it checks, so a change to `Decide` that breaks a
property fails here.

## Properties

Each property names the harm that a change does if it breaks the property.

### No illegal transition is accepted

A job takes an event only in a state that the table in the test allows. It moves only to a state
that the table allows. An event that `Decide` must refuse returns an `*IllegalError` and leaves
the job and its effects untouched. A gate approval with no checkpoint and a rerun while a run is
active are two examples.

An approval or a denial can name the run whose gate the person read. If another run paused at the gate
where the job waits, `Decide` refuses the event. A person who allows a held push must name the run whose
findings they read. If the push guard held no push, or held the push of another run, `Decide` refuses the
event. It also refuses when the checkpoint is not of the run whose push was held.

`Decide` refuses the files of a repository for a job that has files already, and files with no hash.
A read that the forge does not answer changes nothing for 10 minutes after the first one, and then fails the job.
`Decide` refuses it for a job that has files.

Every move reaches a well-formed job:

- Only a waiting job has a live gate.
- A live gate names the run that paused at it, and no other gate names a run.
- Only a working job resumes, waits for a merge gate run or waits to retry.
- A job that waits for a usage limit waits to retry.
- Only a working job waits for the files of its repository, and it holds no place meanwhile.
- Only a job in review waits to merge.
- Only a job that waits to merge waits for another job's merge.
- Only a failed job has a held push, and the held push names its run.
- Only a working or waiting job has a reply waiting.
- No job both resumes and waits for a merge gate run.

Harm if broken: a job moves where no code path expects it. A cancelled job starts running, or a
waiting job has no gate to approve. Or an approval passes a gate that nobody read. Or a person allows
the push of a run whose findings nobody read, or a change that the findings are not about.

### A resumed gate keeps its checkpoint

A run that stops at a gate keeps its own checkpoint. Once a person approves the gate, the job
resumes from the step after the gate, from that checkpoint. Once a person sends the job back, it
resumes from the step that the gate goes back to, from the same checkpoint. It never starts from an
empty workspace.

The job keeps the step and the checkpoint when a runner starts and when a reply arrives. It also
keeps them when Tsune reads the files of the repository, or gets no answer. It keeps them through each
retry after a lost runner or a failed run. It keeps them until a run settles the turn. No step on the
way drops a checkpoint.

A usage limit can stop a run that saved a checkpoint. Then the job moves to the step that hit the
limit, from that run's checkpoint, which holds the work since the gate.

A resumed run can fail its job, time out or lose its runner with no retry left. Then no step drops
every checkpoint, so a person can run the job again from the change that the run started from.

Harm if broken: an approved job runs its work again from scratch, or a retry restores the wrong
workspace. Or a job that was sent back loses the change that the person commented on. Or a run
that never reached a step deletes the change that a person approved.

### A rerun ends active work

A rerun happens in three ways:

- A person runs the job again, or replies to a job with no active run.
- PR Steward runs the job again.
- A run that ends while a reply waits runs the job again.

A rerun leaves nothing of the turn before it live. No merge waits on checks or on another job's
merge, and no merge gate verdict or merge gate run is left. No gate is open. No retry of the turn
before counts or waits on its backoff. No wait for the files of the repository goes on. A wait for a usage limit stays, because no turn resets the
limit.

PR Steward's run waits only on PR Steward's own backoff. A person's rerun starts afresh, unless it
names a step and a checkpoint. `Decide` refuses a rerun while a run is active, and the first
property checks that.

Harm if broken: the new run's pull request merges on the old run's verdict. Or the new turn gets
fewer retries than its pipeline allows, or two turns of one job run at once.

### A reply reaches a run

A reply to a job with an active run never stops the run or moves the job. The reply waits
(`Job.Replied`) for the job's next run. While a reply waits, a run that ends sends the job on to a
run that reads the log. That run is a retry, a gate with the reply still waiting, or a run
from the first step.

Every run but the merge gate run reads the log. Only a runner that takes a run that reads the log
reads the reply. Only the end of the job's turn drops the reply.

Harm if broken: a person's note sits in the log unread, or a reply cancels the work that the
person meant it to steer.

### A held push waits for a person

If the push guard held a run's push, the run fails its job at once. The failure says what the
guard held. The job gets no retry, unless a waiting reply runs the job again. Only a person who
runs the job again from the step that held the push lets the push through (`Job.PushAllowedBy`).
The job keeps what that person saw (`Job.PushAllowed`). Both hold only for that run and its retries.

The person names the run of the held push (`PushHeld.Run`), and only the checkpoint of that run goes out.
The first property checks both.

Harm if broken: a change that a person never saw reaches the forge. Or the job burns its retries
on a push that the guard holds each time.

### A run over budget never retries

A run can go over its budget, or a spent budget can keep it from starting. Then the run fails its
job at once with the cap it hit (`Job.OverBudget`). It counts no retry, whatever the pipeline's
retry policy, unless a waiting reply runs the job again. Only a failed job keeps what it went over.

Harm if broken: a job with nobody watching spends its budget again on every retry, so a loop costs
more than one budget.

### A comment acts once, and a bot within its rounds

A job keeps its place among the comments on the pull request that it acts on
(`Job.PRReadThrough`). Comments move the place to the last one read, and no other event moves it.
`Decide` refuses three kinds of comments:

- comments that the job read before
- comments from a stale look
- comments on a pull request that the job no longer follows

A review bot runs the job again only as often as its retry policy allows, and only from review.
The bot cannot stop the job. After that, its findings leave the pull request for a person, so
nothing waits to merge it.

Harm if broken: one comment starts a run at every look, or a review bot and an agent answer each
other forever.

### A verdict counts once, and only when a person answers it

A merge gate verdict waits for an answer (`Job.MergeGateAt`) only while the job still has it. It
never waits on an eval job, or on a job that works or waits at a gate. An event adds at most one
to `Job.Agreement`, and only for a verdict that waits. Then the verdict waits no more. The end of a
run, PR Steward, a review bot and a merge that Tsune made never add one.

Harm if broken: a person reads the agreement before they turn auto-merge on. That agreement then
counts Tsune agreeing with itself.

### A diagnosis follows only a fix run

Only PR Steward's requeue for a failed check gives a job a check to fix (`Job.FixingCheck`). The
job keeps the check only while it works or waits at a gate. A person who sends the job back from a
gate gives it other work, so the job drops the check.

A run's diagnosis moves the job only when the run succeeded in that turn with no reply waiting.
Then the diagnosis moves the job back to review with no merge gate run. The job watches the pull
request only with the diagnosis's watch. That watch runs the check again at the head that the merge
gate judged. Any other run's diagnosis counts for nothing.

Harm if broken: an agent says that a check is flaky. Its word sends a pull request that nobody
judged back to a watch that can merge it. Or a run that nobody sent to fix a check skips its merge
gate run.

### A held merge waits until a look ends the wait

A linked job that another job started `on_pr` merges only after that job merged. Only the engine
can tell whether that job merged. So while the job still waits to merge, only the engine's look at
the checks (`ChecksSeen`) starts the wait (`Job.AwaitsMerge`) or ends it. Any event that ends the wait
to merge ends this wait too. A job whose merge waits is in review, so it holds no place and no
runner.

Harm if broken: a pull request merges before the change that it uses is on the base branch of the
other repository. Or a job keeps a wait that nothing ends, and its pull request never merges.

### A job keeps the files of its repository until its work starts over

Only a read of the files (`FilesRead`) gives a job the hash of the files of its repository
(`Job.RepositoryFiles`). The job lets the hash go only when its work starts over. This happens when a
person runs the job again and names no step. It also happens when a run ends and no later run would read
a waiting reply. Each other event keeps the hash, such as a rerun by PR Steward or for a review bot. An
eval job keeps it through each event.

A job of any state can have a hash or none, so the hash adds nothing to the list of a well-formed job.
Apart from the reads, a job with a hash and a job with none take each event in the same way.

Harm if broken: the agents and skills of a job change while a person reviews it. Or new work runs with
old files. Or an eval compares two factories with different files of the repository.

## Bounds

The search starts from three jobs: a new job, a new automation's job and a new eval job. It tries
73 events at every step:

- each way a run can end
- each person's action
- each look at the pull request and its checks, with stale and busy variants
- a read of the files of the repository, with a hash and with none
- a read that the forge does not answer, at once and 10 minutes after the first one

The search runs to a fixed point. It reaches about 72,300 states and 5,147,000 steps in about
17 seconds.

Every run in the search spends nothing, so what a job has spent stays zero, and the states stay
few. For the same reason, `decide_test.go` covers a person who raises the budget, and the search
does not.

The search compares states with their times reduced to set or not set. That works because `Decide`
reads the clock only for three waits: a gate, the files of a repository and a usage limit. Each of those
events picks its own time. The comparison leaves out the agreement counts, because they only grow
and `Decide` never reads them. It also leaves out how a gate was decided, by whom and why, because
`Decide` only copies that.

The comparison leaves out the hash of the files of the repository too, because it would double the states.
So no job in the search has a hash. Instead, the property about the files gives each step to `Decide` again,
for the same job with a hash. It checks the hash, and that all else is as in the step with no hash.

The retry policies are small, and they still reach each cause of a retry without a larger state
space. In the search, a usage limit stops only a run with a checkpoint. So the search does not check
that the wait for a limit stays after a rerun.

| Cause of the retry | Retries |
| --- | --- |
| A lost runner | 2 |
| A failed run | 1 |
| A usage limit | 1 |
| PR Steward | 1 |
| A review bot | 1 |

The search stops at the first step that breaks a property, and names one property. After you fix it,
run the search again.

The search fails if it never takes a move that the table in the test allows. It also fails if it
never reaches the states that a property constrains. A retry of a run that resumes from an approved
gate is one such state. A run that ends while a reply waits, and that would end the job, is
another.

The search does not cover these things:

- the store, as it applies the effects
- how the engine finds the step after a gate (`judgedJob.stepAfterGate`), which each approval gives to
  `Decide`
- what the engine says about the commits on the job's branch (`Ending.ApprovalOutdated`,
  `Ending.UnshownCommits` and `Ending.EndUnknown`). `Decide` only keeps it as a flag of the gate and in the text of the job
- events that arrive at once (the store takes the job's row for each, so they never do)
- inputs outside the 73 events, such as other gate timeouts or retry policies
