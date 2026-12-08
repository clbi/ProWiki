# Backups and restore

ProWiki backs itself up: the whole database and every attachment, encrypted
with a passphrase, to the server folder, S3 bucket or SharePoint library set
up under attachment storage. Superadmins set it up under
**Administration > System settings > Backups**. The design is in
[ADR 0010](adr/0010-encrypted-backups.md).

## What a backup holds

- Every table in ProWiki's schema, read in one consistent snapshot: pages,
  items, risks, controls, users, settings, the audit and security logs, and
  attachments kept in the database.
- The content of every attachment kept outside the database (server folder,
  S3 or SharePoint). An attachment that cannot be read is skipped, counted,
  and reported to superadmins.
- Sequence values, so ids continue where they left off after a restore.

Saved secrets (SMTP password, API keys, client secrets, the backup passphrase
itself) stay sealed with `PROWIKI_SECRET_KEY` inside the backup. **Keep a copy
of `PROWIKI_SECRET_KEY` with the passphrase**: a restored ProWiki needs both.

## Setting it up

1. Set up a storage under **Attachment storage**: a server folder, an S3
   bucket or a SharePoint library. It does not have to be the one new
   attachments go to. Backups go in a `backups/` folder inside it (after the
   S3 prefix or SharePoint folder). For protection against losing the
   storage itself, prefer a bucket or library separate from the attachments,
   with versioning or object lock if your provider has it.
2. Under **Backups**, choose where to save them, when (every day or one day a
   week, at an hour in UTC) and how many to keep (default 14).
3. Enter a passphrase of at least 16 characters, or press **Generate**.
   Save it in a password manager or vault **outside ProWiki** and tick the
   box. ProWiki stores it sealed and never shows it again. Without it no
   backup can be restored.
4. Press **Back up now** to check that it works.

Changing the passphrase applies to new backups. Older backups still need the
old passphrase, so keep it until they have been deleted by retention.

The settings can also come from the environment. Setting
`PROWIKI_BACKUP_TARGET` locks them in the app; the other variables go with
it and are refused without it, except `PROWIKI_BACKUP_PASSPHRASE`, which on
its own is only used by `prowiki backup restore` and leaves the saved
setting alone:

| Variable | Meaning |
|---|---|
| `PROWIKI_BACKUP_TARGET` | `local`, `s3` or `sharepoint`; turns backups on |
| `PROWIKI_BACKUP_PASSPHRASE` | Passphrase, at least 16 characters |
| `PROWIKI_BACKUP_SCHEDULE` | `daily` (default) or a weekday such as `sunday` |
| `PROWIKI_BACKUP_HOUR` | Hour of day in UTC, default `2` |
| `PROWIKI_BACKUP_KEEP` | Successful backups to keep, default `14` |

## Running

- Scheduled backups start within a minute of the hour. One that was missed
  because the server was down still starts if the server is back within six
  hours. With several replicas only one runs it.
- Only one backup runs at a time. A backup that stops making progress for ten
  minutes (such as when the server restarts mid-way, or a storage call hangs)
  is stopped and marked as failed, and reported like any failed backup.
- After a successful backup, the files of backups beyond the number to keep
  are deleted. Failed backups never count, so a run of failures does not
  delete good backups.
- Every backup is recorded in the security log (started, finished, failed).
  When one fails, every superadmin gets a notification, and an email if they
  have instant email on.
- `prowiki backup run` makes a backup from the command line and
  `prowiki backup list` lists them.

## Files in the storage

```
backups/prowiki-20261208-020000-a1b2c3/
  part-00001.age
  part-00002.age
  ...
  index.json
```

The parts joined in order are one file encrypted with
[age](https://age-encryption.org) using the passphrase (scrypt). Inside is a
gzip-compressed tar archive with `manifest.json`, the table data in Postgres
`COPY` text format, the attachments and `end.json`. `index.json` lists the
parts with their sizes and SHA-256 checksums and holds no data. A backup
without `index.json` did not finish.

You can check a backup without ProWiki using the age tool:

```sh
cat part-*.age | age -d > backup.tar.gz   # asks for the passphrase
tar tzf backup.tar.gz | head
```

## Restore

Restore into an **empty** database with the ProWiki version that made the
backup or a newer one. The restore first reads the whole backup to check the
passphrase and every part, then migrates the empty database to the backup's
version, loads every table in one transaction (so a failure leaves nothing
half done), puts attachments back and then applies newer migrations.

1. Get the backup's files. Copy the whole backup folder from the storage:
   - server folder: `cp -r /data/prowiki/backups/prowiki-20261208-020000-a1b2c3 ./restore`
   - S3: `aws s3 cp --recursive s3://bucket/prefix/backups/prowiki-20261208-020000-a1b2c3 ./restore`
   - SharePoint: download the folder from the document library.
2. Create an empty database (or schema) and point ProWiki at it with
   `PROWIKI_DATABASE_URL` (and `PROWIKI_DATABASE_SCHEMA` if you use one).
3. Set `PROWIKI_SECRET_KEY` to the backed-up server's value and
   `PROWIKI_BACKUP_PASSPHRASE` to the passphrase (or type it when asked).
4. Run the restore with the same image:

   ```sh
   docker run --rm -it -v "$PWD/restore:/restore:ro" \
     -e PROWIKI_DATABASE_URL -e PROWIKI_SECRET_KEY -e PROWIKI_BACKUP_PASSPHRASE \
     ghcr.io/clbi/prowiki backup restore --from /restore
   ```

   On Fly.io: `fly ssh console -C "/prowiki backup restore --from /data/restore"`
   after copying the files to a volume.
5. Start ProWiki as usual and check a few pages, items and attachments.

Options:

- `--name <backup name>` reads the backup straight from the backup storage
  instead of a folder, when its settings are available (from the environment,
  or from a database that still has them).
- `--replace` restores over a database that already has data, replacing
  everything in it. Without it the restore refuses to touch a database with
  users. A database on a newer version than the backup is emptied and rolled
  back to the backup's version first.
- `--files-to-db` keeps every attachment in the database instead of putting
  it back in its storage. Attachments whose storage cannot be reached from
  the restored settings (such as when `PROWIKI_SECRET_KEY` differs) are kept
  in the database anyway. Move them later under attachment storage.

The restore stops before changing anything, migrations included, if the
passphrase is wrong, a part is missing, cut short or damaged (checked against
`index.json`), or the backup is from a newer ProWiki. Attachments already put
back in their storage are removed again if loading the data fails. The
restore is recorded in the security log.

Test a restore regularly, for example quarterly into a scratch database, and
record it as evidence for your backup control.
