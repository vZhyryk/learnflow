# CI and advisory review

## Workflows

| Workflow | Runs on | Jobs |
| --- | --- | --- |
| `ci.yml` | pull requests to `main`, pushes to `main` | `backend` (govulncheck, interface checks, golangci-lint with vet, race tests, Sonar), `backend integration` (coverage gate), `frontend` (audit report only, lint, type check, build, Sonar), `config checks`, `secret scan`, `docker` (api, worker, migrate, frontend), `gemini` |
| `push.yml` | pushes to other branches without an open pull request | `backend (fast)`, `frontend (fast)`, `secret scan (fast)`, `gemini`; backend and frontend run only when the branch changes them |
| `gemini-review.yml` | called by both | the review |

`config checks`: actionlint, CI script tests and `mypy --strict`, migration check (pull requests), Prometheus and Alertmanager config.

The migration check fails when an applied migration changes in anything but whitespace, or a new one comes without `init.sql`, `explain_init.sql` and `DATABASE_SCHEMA.dbml`.

Both Sonar steps wait for the quality gate, so a red gate fails the job. Actions are pinned to commit SHAs. The frontend has no tests yet, so CI runs none.

There is no CD: images are built to prove they build and are not published or deployed.

## Gemini review

Advisory: it never fails a run. It starts after the other jobs pass and is skipped for forks, drafts, Dependabot and a missing `GEMINI_API_KEY`.

| | Pull request | Push |
| --- | --- | --- |
| Model | `gemini-helium`, then `gemini-3.8-flash` | `gemini-3.5-flash-lite` |
| Severities | critical, high, medium | critical, high |
| Output | PR comment and run summary | run summary |

- **Input:** the `base...head` diff of code and config files, with whole changed functions. Tests, lock files, schema copies and `.env*` are left out.
- **Requests:** up to 150 000 characters of diff each; a module that fits into one is not split. Files in different requests are reviewed independently.
- **Prompt:** `SYSTEM` in `gemini_api.py` (business rules first) plus `.github/review/common.md` and the rules for the file types in the request.
- **Filter:** a finding is kept only if it quotes a changed line of the file it names. This does not prove the conclusion is right.
- **Memory:** `.gemini-state.json` in the Actions cache holds reviewed changes and reported findings, per pull request or branch. `[full-review]` in the head commit message repeats everything.
- **Failures:** rate limits and server errors are retried; a missing model or a spent daily quota moves to the next model. Files that could not be reviewed are listed and tried on the next run.
- **Deadline:** 600 s per run.

Optional repository variables: `GEMINI_MODEL`, `GEMINI_PUSH_MODEL`, `GEMINI_MAX_BATCH_CHARS`. The script also reads `GEMINI_THINKING` (`medium`) and `GEMINI_DEADLINE_SECONDS`.

## Scripts (`.github/scripts`, standard library only)

| File | Does |
| --- | --- |
| `gemini_review.py` | runs the review |
| `changes.py` | picks files, builds diffs and requests |
| `gemini_api.py` | prompt, request, retries, reply parsing |
| `report.py` | filters findings, writes the report |
| `check_migrations.py` | migration check |
| `utils.py` | `git` call |

```bash
python3 -m unittest discover -s .github/scripts
python3 .github/scripts/check_migrations.py --base origin/main
GEMINI_API_KEY=... python3 .github/scripts/gemini_review.py --base origin/main   # spends quota
```

A local review writes `review.md` and `.gemini-state.json` to the current directory; do not commit them.
