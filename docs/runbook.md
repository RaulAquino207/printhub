# Runbook

How to operate PrintHub. Run every command from the repository root.

## Deploy

There is no production deploy yet (roadmap milestones 14 to 16): PrintHub runs on your computer, as shown under **Run** in the [README](../README.md#run). To get a new version, follow **Update** there.

## Back up

Everything to keep is in one folder: the database (users, sessions, jobs) and the documents of unfinished jobs. The commands below call it `DATA`. If you set `PRINTHUB_DATA_DIR`, put that folder there, as an absolute path.

1. In the print queue, wait until every job is finished, or cancel it. A job saved as unfinished would **print again** after a restore.
2. Stop the app: `Ctrl+C` in the terminal that runs `moon run api:dev web:dev`.
3. Check that no job was left. This must print nothing; if it prints a file, start the app and go back to step 1:

```bash
DATA=apps/api/data
ls "$DATA/documents"
```

4. Copy the folder, in the same terminal:

```bash
mkdir -m 700 -p ~/printhub-backups
tar -czf ~/printhub-backups/printhub-$(date +%F).tar.gz -C "$DATA" .
```

A second backup on the same day replaces the first one.

## Restore

1. Stop the app.
2. Move the current data out of the way, then unpack the backup. Use the date of the file you want:

```bash
ls ~/printhub-backups
DATA=apps/api/data
mv "$DATA" ~/printhub-backups/data-before-restore-$(date +%F-%H%M)
mkdir -m 700 "$DATA"
tar -xzf ~/printhub-backups/printhub-2026-12-28.tar.gz -C "$DATA"
```

3. Before you start the app, run `ls "$DATA/documents"`. If it prints a file, the backup has an unfinished job, which prints as soon as the API starts.
4. Start the app, sign in and check the print queue. Then delete the `data-before-restore-…` folder.

**Last tested restore:** 2026-12-28, on Linux with temporary copies, for the default folder and for a `PRINTHUB_DATA_DIR`. One user and one finished job came back identical.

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
