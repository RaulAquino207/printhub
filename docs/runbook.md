# Runbook

How to operate PrintHub. Run every command from the repository root.

## Deploy

There is no production deploy yet (roadmap milestones 14 to 16): PrintHub runs on your computer, as shown under **Run** in the [README](../README.md#run). To get a new version, follow **Update** there.

## Back up

Everything to keep is in one folder, and the commands below call it `DATA`. If you set `PRINTHUB_DATA_DIR`, put that folder there, as an absolute path. The backup leaves out the uploaded documents, so **a restore never prints anything**: a job that was still waiting shows up as failed, and you send it again.

1. Stop the app: `Ctrl+C` in the terminal that runs `moon run api:dev web:dev`.
2. Copy the folder:

```bash
DATA=apps/api/data
mkdir -m 700 -p ~/printhub-backups
tar -czf ~/printhub-backups/printhub-$(date +%F).tar.gz --exclude documents -C "$DATA" .
```

A second backup on the same day replaces the first one.

## Restore

On a new computer, first follow **Run** in the [README](../README.md#run), so that the data folder exists.

1. Stop the app.
2. Run this with the date of the backup you want. It unpacks into a new folder and changes your data only if the backup is good:

```bash
DATA=apps/api/data
BACKUP=~/printhub-backups/printhub-2026-12-28.tar.gz
NEW=$(mktemp -d ~/printhub-backups/new.XXXXXX)
tar -xzf "$BACKUP" -C "$NEW" && test -f "$NEW/printhub.db" &&
  mv "$DATA" ~/printhub-backups/data-before-restore-$(date +%F-%H%M%S) &&
  mv "$NEW" "$DATA" && echo "Restored"
```

3. If it does not say `Restored`, stop here. Your data is still in `DATA` or, if the last move failed, in `data-before-restore-…`.
4. Start the app, sign in and check the print queue. Then delete the `data-before-restore-…` folder.

**Last tested restore:** 2026-12-28, on Linux with temporary copies, for the default folder and for a `PRINTHUB_DATA_DIR`. A user and a finished job came back identical, a waiting job came back as failed without printing, and a missing or damaged backup left the data untouched.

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
| `database schema version … is newer than this binary supports` | The code is older than the data: go back to the newer code, or restore the backup made before the update |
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
