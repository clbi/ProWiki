# 0009: Pluggable attachment storage

Status: accepted (2026-12-08)

## Context
ADR 0002 keeps attachments in Postgres, with an S3-compatible bucket as an
option. Organisations on Microsoft 365 want files in SharePoint, where their
retention, backup and eDiscovery already apply, and self-hosted installs often
have a mounted volume or network share. Switching backend must not break
files uploaded earlier, and superadmins need a way to move files.

## Decision
- One `attachments.Store` interface (put, get, delete by key) with four
  backends: Postgres (`db`, the default), a folder on the server (`local`),
  S3-compatible storage (`s3`, our own SigV4 client) and a SharePoint or
  OneDrive document library (`sharepoint`, Microsoft Graph with app-only
  client credentials; no SDK).
- Every attachment row records the backend that holds its content. New files
  go to the backend chosen in the system settings (`attachmentStorage`, env
  `PROWIKI_ATTACHMENT_STORAGE`); files are always read from their own backend,
  so every backend that holds files must stay configured. The settings refuse
  to remove such a backend.
- Each backend is configured independently as a system setting with sealed
  secrets (ADR on system settings, PROWIKI_SECRET_KEY). SharePoint can reuse
  the app registration of an Entra identity provider.
- Files are moved between backends by a background job in batches (copy,
  verify SHA-256, switch the row, delete the old copy), started from the
  settings page or with `prowiki storage migrate`. Only one migration runs at
  a time; failed files are skipped and counted.
- ProWiki stays the only way to open files: objects are stored by attachment
  id, permissions are checked by ProWiki, and downloads stream through it.

## Consequences
- Installs without settings behave as before; an install with only an S3
  bucket keeps storing in S3.
- SharePoint needs an Entra app with `Sites.Selected` (granted on the site)
  or `Sites.ReadWrite.All`. Files in the library are named by id, not by
  their original names, so the library is storage, not a place to browse.
- The local backend needs a folder shared by every replica.
- Backups must include every backend that holds files.
