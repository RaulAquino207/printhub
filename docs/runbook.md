# Runbook

How to operate PrintHub. Run every command from the repository root.

## Deploy

There is no production deploy yet (roadmap milestones 14 to 16): PrintHub runs on your computer, as shown under **Run** in the [README](../README.md#run). To get a new version, follow **Update** there.

## Back up and restore

There is no tested procedure yet.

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
| `database schema version … is newer than this binary supports` | The code is older than the data: go back to the newer code |
| Checks fail after an update | Run `proto install` again: the pinned tool versions may have changed |
| Forgotten password | There is no reset command yet. Create another user with `user add` |

A failed job shows its reason in the print queue. In the logs and in the API it is one of these codes:

| Reason | Meaning and next step |
|---|---|
| `printer_unavailable` | The printer was offline. Turn it on and print again |
| `document_missing` | The uploaded file is gone. Send it again |
| `submit_failed` | The printing provider refused the job. The log has the cause |
| `interrupted` | The API stopped while sending the job. Check whether it was printed before you send it again |
| `provider_lost_job` | The provider no longer knows the job, for example after CUPS was reset. Check the paper, then send it again |
| `printer_error` | The printer reported an error. Check paper, ink and jams |

For the Raspberry Pi and the real printers, see the [print bridge runbook](runbooks/raspberry-pi-print-bridge.md).
