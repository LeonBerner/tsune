# Measure the router

The `core` router skill must earn its place. One command in the Tsune repository builds the
variants of a factory, starts an eval of each over the same jobs, and compares them.

1. Choose the jobs to replay.
   With no job named, each variant would choose the jobs that its own changes touch. Then the
   evals would not replay the same work.
2. Run the command where `tsune eval start` reaches your control plane:

   ```sh
   python3 scripts/measure_router.py --factory templates/playbooks --skills skills --trials 3 \
     j_3f9a2c1d7b6e4a00 j_8c1d0e2f4a5b6c7d j_51d2a8e09c3b7f41
   ```

   It reaches the control plane with `$TSUNE_URL` and `$TSUNE_TOKEN`. For a control plane
   with SQLite that runs from `~/.tsune`, it needs neither. The command lays the folder of `--factory` over the
   built-in files in `examples/factory`, as Tsune does.

   To measure your own factory, name its folder, such as `~/.tsune`. From the folder of `config.yaml`, the command
   copies only the factory files. First it checks the folder as `tsune setup check` does, and it stops if the settings
   name a secret in the factory. Set the variables that `config.yaml` needs, such as the one in `token_env`. Without
   them, the command stops, or it cannot check a named folder for secrets and only prints a warning.
3. Read the comparison of the variants.
   If the command stops part of the way, run it again. It starts only the trials that are
   missing, then waits and compares again.

## Check the variants first

1. Add `--dry-run`:

   ```text
   $ python3 scripts/measure_router.py --factory templates/playbooks --skills skills --dry-run j_3f9a2c1d7b6e4a00
   router     the factory over the built-in files, with the skills in skills
   implement  agents/implement.md without the router
   baseline   agents/implement.md without the router, and no skills/

   $ tsune eval start --dry-run --factory $VARIANTS/router --folder-only
   The candidate factory in $VARIANTS/router loads: 1 pipeline, 6 agents and 18 files in skills/. Started nothing.
   ...
   Dry run: 3 variants load. Without --dry-run, each replays 1 job in 1 trial.
   ```

   It builds every variant, and checks that each loads with `tsune eval start --dry-run`. That
   makes the check that `eval start` makes, and reaches no control plane.

## Measure a pull request that changes skills

1. Check out the pull request in the Tsune repository.
2. Run the command with `--skills skills`, and the same jobs and `--trials` as the last run:

   ```sh
   gh pr checkout <number>
   python3 scripts/measure_router.py --factory templates/playbooks --skills skills --trials 3 \
     j_3f9a2c1d7b6e4a00 j_8c1d0e2f4a5b6c7d j_51d2a8e09c3b7f41
   ```

   The runs of the `router` variant carry the pull request's skills in place of the factory's own. The folder of
   the `implement` variant has them too, so it starts a new eval. But its runs carry only the skills that a step
   still names. The `baseline` variant has no skills, so it makes the same eval as before and
   starts nothing new. Only the variants that the pull request changed run again.
3. Read whether the router with the new skills still beats the variants without it.

## measure_router.py flags

| Flag | Default | What it does |
| --- | --- | --- |
| `--factory` | required | The factory directory to vary, such as `templates/playbooks`. It needs only the files that differ from the built-in ones |
| `--trials` | `1` | How many times each eval replays each job, from 1 to 5 |
| `--skills` | the factory's own | A folder of skills to use in place of the factory's own |
| `--prune` | off | Add one variant for each principle, without it |
| `--holdout-command 'go test ./...'` | none | Run the held-out tests with this command in every variant |
| `--dry-run` | off | Build the variants, check that each loads, and start nothing |
| `--tsune` | `tsune` | The `tsune` binary, when it is not on `PATH` |

## Router variants

The command builds three variants of the factory in a temporary directory:

| Variant | What it is |
| --- | --- |
| `router` | The built-in files with the factory over them. A step that starts `implement` must name `core`, or the command stops, because there is no router to measure. |
| `implement` | `agents/implement.md` with the prompt from before the router ([`scripts/implement-without-router.txt`](../../scripts/implement-without-router.txt)) under the factory's own front matter. The steps that start `implement` name no skill. The skills stay, and a step that reviews still names them. |
| `baseline` | That prompt, no `skills/` folder at all, and no step that names a skill. |

It starts an eval of each with `tsune eval start --trials --folder-only`, so that no built-in skill
returns to a variant that has none. Then it runs `tsune eval compare --wait` on the three.

`--prune` adds one variant for each file in `skills/core/references/principles`. The variant has
no such file, and no table row or sentence that links to it. The command compares each of these
variants with the router. A principle whose variant ties with the router is one that the results
do not need.

`--holdout-command` ends the steps of each pipeline with a merge gate run of its own, with
`tsune holdout -- go test ./...`. The command is then part of every variant alike, and a pipeline
that extends one inherits the step. The comparison judges the variants by the held-out tests
wherever they ran them for the same jobs.

The variants come out the same every time, so the same factory makes the same evals. A rerun
after an interruption, or with more `--trials`, is safe.

## Limits of the router comparison

- The `implement` variant is not the built-in `implement` agent. It has the prompt from before the router, which
  also says how to plan and test.
- With `templates/playbooks`, the `implement` and `baseline` variants measure the same thing. No step names a skill in
  either of them, and a run carries only the skills that a step names. They differ only for a factory with another step
  that names a skill, such as a review.
- The command finds a step that starts `implement` by `agent: implement`. It does not find one that starts the
  agent in a script.
- A pipeline with a review step that follows the core skill in review mode, as `agents/review.md`
  does, loses it in `baseline` too. A difference there can come from the review as well as from
  `implement`.
- The merge gate reads no skill.
- One set of jobs measured again and again tunes the router to those jobs. Keep some jobs back,
  and measure the last version of your change on them.
