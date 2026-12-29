# PrintHub

Self-hosted web application for managing document printing in a private HomeLab: upload a PDF, pick a printer, choose the options it supports, submit, and follow the job.

PrintHub is also a learning project (Go, Next.js, Moonrepo, CUPS/IPP, DevOps), so decisions are documented along with their reasoning.

## Status

It works on your computer, with **simulated** printers or a CUPS server. It has not printed on real hardware yet, and there is no production deploy. See [docs/roadmap.md](docs/roadmap.md).

## Stack

| Area | Choice |
|---|---|
| Monorepo | Moonrepo v2 + proto |
| API (`apps/api`) | Go, Chi, SQLite |
| Web (`apps/web`) | Next.js (App Router), TypeScript, Tailwind CSS, shadcn/ui (Base UI), Lucide |
| Printing | CUPS / IPP, via a Raspberry Pi Zero WH print bridge (planned) |

## Run

Once per machine, install [proto](https://moonrepo.dev/proto), which installs the tool versions pinned in [`.prototools`](.prototools):

```bash
curl -fsSL https://moonrepo.dev/install/proto.sh | bash   # then open a new terminal
proto install                  # moon, Go, Node.js and pnpm
moon setup
```

Then, every time:

```bash
moon run api:dev web:dev       # http://localhost:3000, with the API on http://localhost:8080
```

The first time, open <http://localhost:3000> and create your account. The page asks for the `setup_code` that the API printed in the terminal. Forgot the password later? See the [runbook](docs/runbook.md#forgotten-password).

Then open **Impressoras**, save the address of the print server and register a printer. The default print server is simulated: any address works, such as `http://localhost:631`, and nothing is printed on paper.

Both reload when a file changes; `Ctrl+C` stops them. How the tools fit together: [proto-and-moon.md](docs/learning/infra/proto-and-moon.md).

### Settings

All are optional environment variables.

| Variable | Default | Purpose |
|---|---|---|
| `PRINTHUB_API_ADDR` | `localhost:8080` | Address the API listens on |
| `PRINTHUB_DATA_DIR` | `data` (relative to `apps/api` when run by moon) | Directory of the SQLite database `printhub.db`; created with `0700` |
| `PRINTHUB_MAX_UPLOAD_MB` | `50` | Largest PDF accepted, in MiB |
| `PRINTHUB_PRINTING_PROVIDER` | `mock` | `mock` (a simulated print server) or `cups` (a real one). Its address is saved in the database, not here |
| `PRINTHUB_CUPS_SIMULATED` | `false` | Marks every CUPS printer as simulated; set it for the development CUPS container |
| `PRINTHUB_LOG_LEVEL` | `info` | `debug` also logs successful `GET` requests, which are mostly the web app polling |
| `PRINTHUB_COOKIE_SECURE` | `false` | Set to `true` whenever the API is served over HTTPS, so the session cookie is HTTPS-only |
| `NEXT_PUBLIC_API_URL` (web) | `http://localhost:8080` | API base URL used by the browser; inlined at build time |
| `NEXT_PUBLIC_MAX_UPLOAD_MB` (web) | `50` | Upload limit for client-side feedback; keep it equal to `PRINTHUB_MAX_UPLOAD_MB` |
| `PRINTHUB_CORS_ALLOWED_ORIGINS` | `http://localhost:3000` | Comma-separated browser origins allowed to call the API with credentials; `*` is rejected ([ADR 0003](docs/adr/0003-subdomain-routing-and-cors.md)) |
| `PRINTHUB_WEB_DEV_HOSTS` (web) | — | Comma-separated hostnames, without scheme or port, allowed to open the **dev** server besides `localhost` (e.g. `192.168.1.20`) |

### Printing through a real CUPS server (no printer needed)

It needs Docker.

```bash
moon run api:cups-up            # development CUPS with virtual queues on http://localhost:6631
moon run api:test-integration   # IPP integration tests against it
PRINTHUB_PRINTING_PROVIDER=cups PRINTHUB_CUPS_SIMULATED=true \
  moon run api:dev web:dev
moon run api:cups-down
```

Then open **Impressoras**, save `http://localhost:6631` as the print server and register a printer for each queue. The virtual queues print to `/dev/null`. See [docs/learning/infra/ipp-and-cups.md](docs/learning/infra/ipp-and-cups.md).

## Test

```bash
moon run :test :vet :typecheck :lint :imports :format :build
```

It runs every check of both apps; GitHub runs the same command on every pull request. The first `:imports` takes a few minutes, because Go downloads and compiles golangci-lint once. For one app, use its name: `moon run api:test`.

## Update

Make a [backup](docs/runbook.md#back-up) first, then:

```bash
git pull
proto install                  # only downloads what changed
moon run api:dev web:dev       # installs new packages and updates the database
```

## Documentation

- [Architecture](docs/architecture.md): the parts, and which file to open for each change
- [Runbook](docs/runbook.md): back up, restore, logs and what to do when it breaks
- [Architecture Decision Records](docs/adr/): why it is like this
- [Roadmap](docs/roadmap.md)
- [Hardware](docs/hardware.md) and the [Raspberry Pi print bridge runbook](docs/runbooks/raspberry-pi-print-bridge.md)
- [Learning notes](docs/learning/): the Go, HTTP, Next.js and infrastructure concepts used here
- [Agent instructions](AGENTS.md)
