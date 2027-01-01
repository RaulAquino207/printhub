# Architecture

PrintHub lets authorized users on a private network upload a PDF, choose a printer and the options it supports, submit a print job and follow its status.

Status labels used in this document: **Implemented**, **Simulated**, **Planned**, **Not yet verified**.

## Overview

```mermaid
flowchart LR
  B["Browser"] --> W["Web<br/>apps/web"]
  B -->|"JSON, session cookie"| H["HTTP entry<br/>internal/httpapi"]
  subgraph API["API, one Go program (apps/api)"]
    H --> S["Subjects<br/>auth, job, printer, document"]
    H --> K["Worker<br/>internal/worker"]
    K --> S
    S -.->|"small interfaces"| D
    H & K --> D["Store<br/>internal/store"]
    K --> P["Provider<br/>mock or cups"]
  end
  D --> Q[("SQLite")]
  P -->|"IPP"| C["CUPS<br/>Raspberry Pi (Planned)"]
```

Subjects never import `httpapi` or `store`; only `store` writes SQL. `cmd/printhub-api` creates the parts and connects them. In the web, `features/<subject>/` holds each subject, `app/` only connects them to routes, and `components/`, `hooks/` and `lib/` know no subject. `moon run :imports` checks these rules ([ADR 0004](adr/0004-architecture-import-checks.md)).

The web and the API are separate applications in one monorepo. They are developed, built and (later) deployed independently ([ADR 0002](adr/0002-separate-frontend-and-api-deployments.md)) and talk over HTTP across origins ([ADR 0003](adr/0003-subdomain-routing-and-cors.md)).

## To change X, open Y

API paths are in `apps/api/internal`, web paths in `apps/web`.

| To change | Open |
|---|---|
| When a print job is accepted | `job/service.go` (`ValidateRequest`) |
| Which print options are valid | `printer/options.go` (`Validate`) |
| How a printer is registered, linked to a queue or removed | `printer/registry.go`, its rules in `printer/validate.go` and `store/printers.go` |
| Which photos are accepted | `printer/photo.go`; early checks in `features/printers/messages.ts` (`photoProblem`) |
| The print server address and its queues | `printer/server.go` |
| The job states and what can follow each one | `job/job.go` |
| When jobs are sent, checked, cancelled or cleaned up | `worker/worker.go` |
| How a PDF is checked and stored | `document/storage.go` |
| Sign-in and session length | `auth/auth.go` |
| How many wrong passwords are allowed | `auth/login_limiter.go` |
| First access, and the username and password rules | `auth/setup.go` |
| An API route or its JSON | `httpapi/router.go`, then the file of the subject |
| A table or a query | `store/migrations/` (always a new file), then `store/<subject>.go` |
| Backup and restore | `store/backup.go`, `../cmd/printhub-api/commands.go` |
| The simulated print server | `printing/mock` |
| How PrintHub talks to CUPS | `printing/cups` |
| A setting (environment variable) | `../cmd/printhub-api/main.go` and the README |
| The new print job screen | `features/jobs/new-print-job.tsx` |
| The print queue screen | `features/jobs/print-queue.tsx` |
| The printers screen | `features/printers/printers-screen.tsx`, with one file per part |
| The photo or icon of a printer | `features/printers/printer-image.tsx`; choosing it in `features/printers/photo-field.tsx` |
| The text of the printers screen and its errors | `features/printers/messages.ts` |
| The text or icon of a printer status | `features/printers/printer-status.tsx` |
| The text or icon of a job status, or an error message | `features/jobs/messages.ts`, `features/jobs/job-status-label.tsx` |
| Colors, spacing and fonts | `app/globals.css`, with the shared Relevo color tokens and `.auth-relevo` title styles for the entry pages |
| Light/dark theme button | `components/theme-toggle.tsx` in the app and entry headers. The button and the D shortcut share the theme provider configured in `app/layout.tsx`. |
| Page layouts and the not-found page | `app/(auth)/layout.tsx` frames sign-in and first access. `app/(app)/layout.tsx` and `app/not-found.tsx` share `app/app-shell.tsx`. Both frames use the session from `app/layout.tsx`. |

## Components

| Component | Location | Responsibility | Status |
|---|---|---|---|
| Web | `apps/web` | Next.js App Router UI in pt-BR: new print job, print queue, printers | Implemented: shell, API status, new print job flow (upload, options, live status, cancel), approximate document preview (pdf.js), JPG/PNG converted to PDF in the browser, print queue, print server and printer registration with photos |
| API | `apps/api` | Go + Chi HTTP API: printers, capabilities, uploads, jobs, auth | Implemented |
| Database | SQLite file owned by the API (`PRINTHUB_DATA_DIR/printhub.db`) | Jobs and their history, the print server address, the registered printers and their photos, users and sessions. The state of each printer comes from the provider, not from the database | Implemented |
| Authentication | `apps/api/internal/auth` + `/api/v1/auth/*` | One account, created in the web app with a code from the API log; bcrypt passwords, 30-day sessions in an HttpOnly cookie, CSRF checks | Implemented |
| Job worker | `apps/api/internal/worker`, one goroutine in the API process | Moves jobs through their lifecycle, talks to the provider, recovers interrupted jobs, removes finished documents | Implemented |
| Mock provider | `apps/api/internal/printing/mock` | A simulated print server that answers at any address: queues, capabilities, success, failure, offline, cancellation | Implemented (Simulated): jobs take 2 s queued + 5 s printing; the queue `mock-faulty` always fails |
| CUPS provider | `apps/api/internal/printing/cups` | IPP to a CUPS server: its queues, their capabilities, Print-Job, job status, cancel | Implemented; tested against the development CUPS container (virtual queues), not against printers |
| Print bridge | Raspberry Pi Zero WH | CUPS + drivers next to the printers | Not yet verified — see [hardware.md](hardware.md) |
| Power controller | Separate component | Smart plugs via Home Assistant | Future, disabled |

## Boundaries

| API (source of truth) | Web (presentation) |
|---|---|
| Registered printers, the print server, capabilities, validation of print options | Layout, navigation, pt-BR copy |
| Upload limits, PDF content validation, storage outside any public path | Early client-side checks (size/type) for fast feedback only |
| Job state machine, worker, restart reconciliation | Polling and rendering of job state; loading, empty and error states |
| Users, sessions, authorization, CORS policy | Login form; sends credentialed requests |
| Printing provider and future power controller | No business rules |

The contract is versioned JSON under `/api/v1`. The web adapts the options it shows to the capabilities it receives and never branches on printer model names.

## Domain model

- **Print server** — one address, `http(s)://host[:port]`, saved in the database. It may be off: the API starts anyway and asks it again on every request, so nothing needs a restart.
- **Printer** — registered by the user: `ID` (random), `Name` and `Destination` (the print server and one of its queues). `Model`, `Status` and capabilities come from the provider each time. Has many jobs. Two printers never share a queue.
- **Photo** — optional, one per printer: a JPEG, PNG or still WebP of up to 5 MB and 25 megapixels, recognized by its content. An incomplete file is refused, so it never replaces a good photo. JPEG and PNG are decoded to check that; the standard library cannot decode WebP, so there every part that the image needs must be present and complete, but damage inside the compressed data or the metadata is not noticed. It is stored in the database, so a backup has it. Its version changes with every new photo and is part of the address the web uses, so the browser never shows the old one.

| Printer status | Meaning |
|---|---|
| `online` | Accepts jobs |
| `offline` | The queue exists but does not accept jobs |
| `unlinked` | Registered without a queue |
| `queue_missing` | The print server answered that the queue does not exist. The link is kept, so it works again if the queue comes back |
| `server_unreachable` | The print server is not configured or gave no usable answer within 3 seconds |

- **Capabilities** — color, paper sizes, duplex, max copies, page ranges, orientations. Reported by the provider, not hardcoded.
- **Options** — what the user chose; validated against the printer's capabilities.
- **Job** — `ID`, printer snapshot (ID, name, model, simulated), document metadata, options, status, provider job ID, failure reason, history of status transitions.

An unfinished job needs its printer: while there is one, the server answers `409 active_jobs_exist` to a new queue for its printer, to deleting the printer and to a new print server address. The name can always change. Creating a job checks the printer again in the same transaction that saves the job, so a printer changed during the upload gives `422` with `printerId`/`unavailable` instead of a job without a destination. Deleting a printer keeps its finished jobs, which carry their own copy of the printer. That copy has no photo: a job shows the current photo of its printer, or the icon when the printer is gone.

## Job lifecycle

Implemented in `apps/api/internal/job/job.go` as pure logic; the store saves it. Status values are lowercase in code and JSON.

```text
queued → processing → submitted → printing → completed
                          └──────────────────→ completed   (short jobs may finish unobserved)
any non-terminal status ──→ failed
queued, submitted, printing ──cancel──→ cancelled
```

| Status | Meaning |
|---|---|
| `queued` | Accepted by PrintHub, waiting for the worker |
| `processing` | The worker is validating the document and sending it to the provider. **Cannot be cancelled**: the outcome is submitted or failed |
| `submitted` | The provider accepted the job and returned its own job ID |
| `printing` | The provider reports the job as being processed |
| `completed` | The provider reports the job as finished. **This does not prove that paper came out**; the UI says "Enviado à impressora" |
| `failed` | Terminal, with a failure reason |
| `cancelled` | Terminal |

- Every status change goes through one method that validates first; a rejected change returns `*job.TransitionError` (matches `job.ErrInvalidTransition`) and leaves the job untouched.
- Each job keeps a history of `(status, time)` entries; creation and last update times are derived from it.
- Jobs persist in SQLite with a snapshot of their printer, saved after every transition. The worker's first pass after a restart recovers unfinished jobs: `queued` continues, `processing` → `failed: interrupted` (the provider may or may not have received it, and printing twice is worse), `submitted`/`printing` → ask the provider by provider job ID (`failed: provider_lost_job` if it no longer knows the job). Details: [sqlite-persistence.md](learning/go/sqlite-persistence.md), [goroutines-and-the-worker.md](learning/go/goroutines-and-the-worker.md).
- Failure reasons are stable codes: `printer_unavailable`, `document_missing`, `submit_failed`, `submit_timeout`, `interrupted`, `provider_lost_job`, `printer_error`.
- A print server that stops answering does not stop the queue: a submission fails with `submit_timeout` after 30 s without progress, or after 5 minutes in total. The document may still print, so PrintHub never sends it again by itself. Cancelling another job, or being refused for the one that is being sent, does not wait for the server.
- Documents are deleted once their job finishes; orphans are removed at startup.

## Print options

Implemented in `apps/api/internal/printer/options.go`: copies, color mode, paper size, orientation, duplex and page ranges (e.g. `1-3, 5`), validated against the printer's capabilities. Validation reports every invalid field with a stable reason code: `unsupported`, `out_of_range`, `invalid_format`, `capabilities_unknown`.

## API

| Method | Path | Purpose |
|---|---|---|
| GET | `/healthz` | Liveness — **Implemented** |
| GET | `/api/v1/printers` | Registered printers with status and capabilities — **Implemented** |
| POST | `/api/v1/printers` | JSON `{name, queueName}` (`queueName` may be `null`) → `201`, or `409 queue_already_linked` — **Implemented** |
| GET | `/api/v1/printers/{id}` | One printer — **Implemented** |
| PUT | `/api/v1/printers/{id}` | Replaces `{name, queueName}` → `200`, `409 queue_already_linked` or `409 active_jobs_exist` — **Implemented** |
| DELETE | `/api/v1/printers/{id}` | → `204`, or `409 active_jobs_exist` — **Implemented** |
| GET | `/api/v1/printers/{id}/photo` | The image, or `404 photo_not_found`. The browser asks again before each use (`ETag`), so it does not open after signing out — **Implemented** |
| PUT | `/api/v1/printers/{id}/photo` | Multipart: `file` → `{photoVersion}`, or `413 file_too_large` — **Implemented** |
| DELETE | `/api/v1/printers/{id}/photo` | → `204`, also when there is none — **Implemented** |
| GET | `/api/v1/print-server` | `{url, simulated}`; `url` is `""` until it is set — **Implemented** |
| PUT | `/api/v1/print-server` | JSON `{url}` → saves it without contacting it, or `409 active_jobs_exist` — **Implemented** |
| POST | `/api/v1/print-server/test` | JSON `{url}` → `{reachable, simulated, queues}` without saving anything — **Implemented** |
| GET | `/api/v1/print-server/queues` | The same answer for the saved address — **Implemented** |
| POST | `/api/v1/jobs` | Multipart: `printerId`, `options` (JSON), `file` (PDF) → `201` queued job, processed in the background — **Implemented** |
| GET | `/api/v1/jobs` | List jobs, newest first: `?status=queued,printing` (comma-separated) and `?limit=` (default 50, max 200) — **Implemented** |
| GET | `/api/v1/jobs/{id}` | Job details, status and history — **Implemented** |
| POST | `/api/v1/jobs/{id}/cancel` | Cancel a job → `200`, `404`, or `409 job_not_cancellable` — **Implemented** |
| GET | `/api/v1/auth/setup` | `{open}`: whether the first account can still be created — **Implemented** |
| POST | `/api/v1/auth/setup` | JSON `{code, username, password}` → creates the only account and sets the session cookie; `409 setup_closed` when there is one — **Implemented** |
| POST | `/api/v1/auth/login` | JSON `{username, password}` → sets the session cookie; after 5 wrong passwords in a minute from one address, `429 too_many_attempts` with `Retry-After` — **Implemented** |
| POST | `/api/v1/auth/logout` | Ends the session and deletes the cookie — **Implemented** |
| GET | `/api/v1/auth/me` | The signed-in user — **Implemented** |

Every `/api/v1` route except login and setup requires a session (`401 unauthenticated`), and every non-GET request needs an allowed `Origin` plus `X-Requested-With` (`403 csrf_rejected`). `/healthz` is public. Details: [sessions-and-csrf.md](learning/http/sessions-and-csrf.md). Job status is fetched by polling.

### Conventions

- JSON field names are camelCase; empty lists are encoded as `[]`, never `null`.
- Printers carry `"simulated": true` when the print server is simulated; the web shows a "Simulada" badge.
- Every error has the same shape; `code` is stable and mapped to pt-BR messages by the web:

```json
{ "error": { "code": "printer_not_found", "message": "printer not found" } }
```

Validation errors (`422`) also list every invalid field with a stable reason, e.g. `file`/`not_pdf`, `file`/`unsupported_image`, `file`/`too_many_pixels`, `printerId`/`unavailable`, `colorMode`/`unsupported`:

```json
{ "error": { "code": "validation_failed", "message": "the request has invalid fields",
  "fields": [{ "field": "colorMode", "reason": "unsupported" }] } }
```

- Printers, also inside a job, carry `photoVersion`; it is `""` when there is no photo.
- Times are RFC 3339 in UTC.
- Uploaded documents are stored as `PRINTHUB_DATA_DIR/documents/<job id>.pdf` (mode `0600`), never under the client's filename; see [streams-and-uploads.md](learning/go/streams-and-uploads.md).

Example printer:

```json
{
  "id": "J3K7QW2M9XTB4RCV6NHD8PFZ5A",
  "name": "Escritório",
  "queueName": "mock-mono",
  "model": "Simulated (mirrors the real M1132)",
  "status": "online",
  "simulated": true,
  "photoVersion": "2026-12-29T03:00:00.123456789Z",
  "capabilities": {
    "colorModes": ["monochrome"],
    "paperSizes": ["A4", "Letter"],
    "orientations": ["portrait", "landscape"],
    "duplex": false,
    "pageRanges": true,
    "maxCopies": 99
  }
}
```

## Environments

| | Local (current phase) | Production (Planned) |
|---|---|---|
| Web origin | `http://localhost:3000` | `https://printhub.homelab` |
| API origin | `http://localhost:8080` | `https://api.printhub.homelab` |
| Orchestration | `moon run` with hot reload | Two Docker images, two Coolify services |
| Printing | Mock provider, or CUPS with virtual queues | CUPS provider → Raspberry Pi |
| Access | This machine | Tailscale + application authentication |

Production infrastructure (Docker images, Coolify, Traefik, TLS, DNS) is implemented only after explicit approval.
