# Measure the router

The `core` router skill of `templates/playbooks` must earn its place. One command in the Tsune repository builds
the variants of a factory, starts an eval of each over the same jobs, and compares them.

1. Choose the jobs to replay.
   With no job named, each variant would choose the jobs that its own changes touch. Then the
   evals would not replay the same work.
2. Run the command where `tsune eval start` reaches your control plane:

   ```sh
   python3 scripts/measure_router.py --factory templates/playbooks --trials 3 \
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
   $ python3 scripts/measure_router.py --factory templates/playbooks --dry-run j_3f9a2c1d7b6e4a00
   router    the factory over the built-in files
   baseline  the router variant with no skills/, and no step that names a skill
   built-in  only the built-in files, with nothing of the factory

   $ tsune eval start --dry-run --factory $VARIANTS/router --folder-only
   The candidate factory in $VARIANTS/router loads: 1 pipeline, 6 agents and 18 files in skills/. Started nothing.
   ...
   Dry run: 3 variants load. Without --dry-run, each replays 1 job in 1 trial.
   ```

   It builds every variant, and checks that each loads with `tsune eval start --dry-run`. That
   makes the check that `eval start` makes, and reaches no control plane.

## Measure a pull request that changes skills

1. Check out the pull request in the Tsune repository.
2. Run the command with the same jobs and `--trials` as the last run:

   ```sh
   gh pr checkout <number>
   python3 scripts/measure_router.py --factory templates/playbooks --trials 3 \
     j_3f9a2c1d7b6e4a00 j_8c1d0e2f4a5b6c7d j_51d2a8e09c3b7f41
   ```

   The runs of the `router` variant carry the skills of the pull request. The other two variants have no skills, so
   they make the same evals as before and start nothing new. Only the variants that the pull request changed run again.
3. Read whether the router with the new skills still beats the variants without it.

## measure_router.py flags

| Flag | Default | What it does |
| --- | --- | --- |
| `--factory` | required | The factory directory to vary, such as `templates/playbooks`. It needs only the files that differ from the built-in ones |
| `--trials` | `1` | How many times each eval replays each job, from 1 to 5 |
| `--skills` | the factory's own | A folder of skills to use in place of the factory's own, such as another version of `templates/playbooks/skills` |
| `--prune` | off | Add one variant for each principle, without it |
| `--holdout-command 'go test ./...'` | none | Run the held-out tests with this command in every variant |
| `--dry-run` | off | Build the variants, check that each loads, and start nothing |
| `--tsune` | `tsune` | The `tsune` binary, when it is not on `PATH` |

## Router variants

The command builds three variants of the factory in a temporary directory:

| Variant | What it is |
| --- | --- |
| `router` | The built-in files with the factory over them. A step that starts `implement` must name `core`, or the command stops, because there is no router to measure. |
| `baseline` | The same with no `skills/` folder, so with no `core` and no principles. No step names a skill. |
| `built-in` | Only the built-in files, with nothing of the factory. This is what a person has who copies no template. |

It starts an eval of each with `tsune eval start --trials --folder-only`, so that each variant is the whole
factory. Then it runs `tsune eval compare --wait` on the three.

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

- In `baseline`, the prompts stay as they are. So the `implement` agent of `templates/playbooks` still says to follow
  the `core` skill, which it does not get. Compare `router` with `built-in` too, because that agent names no skill.
- `built-in` has none of the harnesses, models, prices and prompts of the factory. If your own factory changes these,
  a difference can come from them as well as from the router.
- `built-in` has only the pipeline `default`. The control plane refuses its eval if a job ran another pipeline. It also
  refuses it if your own `default` needs a stronger `isolation`, or a `runs_on` label. So choose jobs that ran `default`.
  The command starts this eval first, and stops if it is refused, so that you pay for no eval that it cannot compare.
- The command finds a step that starts `implement` by `agent: implement`. It does not find one that starts the
  agent in a script.
- A pipeline with a review step that follows the core skill in review mode, as `agents/review.md`
  does, loses it in `baseline` too. A difference there can come from the review as well as from
  `implement`.
- The merge gate reads no skill.
- One set of jobs measured again and again tunes the router to those jobs. Keep some jobs back,
  and measure the last version of your change on them.
