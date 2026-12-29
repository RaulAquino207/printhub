# Runbook

How to operate PrintHub. Run every command from the repository root.

## Deploy

There is no production deploy yet (roadmap milestones 14 to 16): PrintHub runs on your computer, as shown under **Run** in the [README](../README.md#run). To get a new version, follow **Update** there.

## Back up

It works while the app is running:

```bash
mkdir -m 700 -p ~/printhub-backups
(cd apps/api && go run ./cmd/printhub-api backup "$HOME/printhub-backups/printhub-$(date +%F-%H%M).db")
```

The file has the users, sessions, printers with their photos, and print history, so keep it private. It does not have the PDFs of waiting jobs.

## Restore

Stop the app (Ctrl+C), then use the name of your file:

```bash
(cd apps/api && go run ./cmd/printhub-api restore "$HOME/printhub-backups/printhub-2026-12-28-2130.db")
```

- A damaged file is refused and nothing changes.
- Jobs that were not finished in the backup come back as failed (`interrupted`), so nothing old is printed. Check the paper before you send them again.
- Your previous data is moved to `apps/api/data/before-restore-…`. Start the app, check it, then delete that folder.

If you set `PRINTHUB_DATA_DIR`, set it for both commands too.

Last tested restore: 2026-12-29, on Linux with the simulated printers and a printer photo.

## Forgotten password

Delete the account and create it again. The print history stays:

```bash
(cd apps/api && go run ./cmd/printhub-api reset-account)
```

Then restart the app and open it: the first access page asks for the new `setup_code` in the terminal. If you set `PRINTHUB_DATA_DIR`, set it for this command too.

## Logs

Both apps write to the terminal that runs them; nothing is saved to a file. To also see successful `GET` requests:

```bash
PRINTHUB_LOG_LEVEL=debug moon run api:dev web:dev
```

Every job line has a `job_id`, so you can follow one job by its ID.

## When it breaks

| What you see | What to do |
|---|---|
| "API indisponível" in the web app | Run `curl localhost:8080/healthz`. No answer: the API is not running, so read its last lines in the terminal. `{"status":"ok"}`: the web app calls another address; check `NEXT_PUBLIC_API_URL` and `PRINTHUB_CORS_ALLOWED_ORIGINS` |
| `address already in use` | Another copy is running. Find it with `lsof -i :8080` (API) or `lsof -i :3000` (web) and stop it |
| The page opens on another device but its buttons do nothing, or it says "API indisponível" | That address must be in four [settings](../README.md#settings): `PRINTHUB_WEB_DEV_HOSTS`, `PRINTHUB_API_ADDR`, `NEXT_PUBLIC_API_URL` and `PRINTHUB_CORS_ALLOWED_ORIGINS` |
| `database schema version … is newer than this binary supports` | The code is older than the data: go back to the newer code, or restore the backup you made before the update |
| Checks fail after an update | Run `proto install` again: the pinned tool versions may have changed |
| The first access page asks for a code | Copy the `setup_code` from the API lines in the terminal. Each start of the API makes a new one, so use the last |
| You forgot your password | See [Forgotten password](#forgotten-password) |

A failed job shows its reason in the print queue. In the logs and in the API it is one of these codes:

| Reason | Meaning and next step |
|---|---|
| `printer_unavailable` | The printer was offline. Turn it on and print again |
| `document_missing` | The uploaded file is gone. Send it again |
| `submit_failed` | The printing provider refused the job. The log has the cause |
| `submit_timeout` | The print server stopped answering while it got the job. Check whether it was printed before you send it again. If it happens often, check the server and its network |
| `interrupted` | The API stopped while sending the job. Check whether it was printed before you send it again |
| `provider_lost_job` | The provider no longer knows the job, for example after CUPS was reset. Check the paper, then send it again |
| `printer_error` | The printer reported an error. Check paper, ink and jams |

For the Raspberry Pi and the real printers, see the [print bridge runbook](runbooks/raspberry-pi-print-bridge.md).
