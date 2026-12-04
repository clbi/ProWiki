# Guide screenshots

Regenerates the screenshots in `docs/images/guide` from a fresh demo install.

1. Start ProWiki on an empty database schema with `PROWIKI_DEV_MODE=true`,
   `PROWIKI_LOCAL_ACCOUNTS=false` and `PROWIKI_BOOTSTRAP_ADMIN_EMAIL=maria.svensson@example.com`,
   listening on http://localhost:8080.
2. `node scripts/guide/seed.js` creates the demo spaces, items, pages, risks and controls.
3. `node scripts/guide/shots.js` writes the screenshots (`node scripts/guide/shots.js board,item` for some).
4. Shrink them before committing, for example with `pngquant` or Pillow's `quantize(256)`.

Both scripts need Playwright with Chromium.
