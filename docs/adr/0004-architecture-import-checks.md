# 0004 — Automatic import checks

- **Status:** Accepted
- **Date:** 2026-12-28

## Context

The folders only help if the imports respect them: subjects do not know HTTP or SQL, and generic web code does not know a subject. A reader misses one wrong import in a large diff. Go refuses import circles by itself, but not the other rules; TypeScript refuses nothing.

| Option | Trade-off |
|---|---|
| A. Reader only | No dependency, but the rule erodes silently |
| B. A script of ours for each language | No dependency, but parsing imports becomes our code to maintain |
| C. `golangci-lint` with `depguard` (Go) and `dependency-cruiser` (web) | Two development dependencies; the rules are short configuration files |

## Decision

Option C. `moon run :imports` runs both.

- **API** (`apps/api/.golangci.yml`): subjects import neither `httpapi` nor `store` (their tests may), and only `store` imports `database/sql`. Only `depguard` is on, because `go vet` and `gofmt` already have their own tasks.
- **Web** (`apps/web/.dependency-cruiser.cjs`): no circles between files or folders; `components/`, `hooks/` and `lib/` import neither `features/` nor `app/`; `features/` does not import `app/`; a subject imports no other subject, except `jobs`, which uses `printers`.

`golangci-lint` is pinned in `apps/api/golangci-lint.mod` and runs with `go tool`, like `air`. It has its own file so that its dependencies do not change the versions `air` uses. Installing it with proto would need a plugin file and an extra "trust" step on each machine.

There is no rule for server-only code in the web, because there is none yet. When it appears, the `server-only` package makes `next build` refuse it in the browser.

## Consequences

- A wrong import fails the check with the name of the rule.
- The first run on a machine downloads and compiles `golangci-lint`, which takes a few minutes; later runs take seconds.
- A new rule means editing one of the two configuration files.
- The check does not see bad names or a rule written in the wrong file. The reader of the pull request still does.
