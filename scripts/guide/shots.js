const { chromium } = require('playwright');
const OUT = require('path').join(__dirname, '../../docs/images/guide/');
const ids = require(require('path').join(require('os').tmpdir(), 'prowiki-guide-ids.json'));
const only = process.argv[2];
(async () => {
  const b = await chromium.launch();
  const errors = [];
  const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
  const p = await ctx.newPage();
  p.on('pageerror', (e) => errors.push(e.message));
  await p.goto('http://localhost:8080/login');
  await p.getByLabel('Development sign-in').fill('maria.svensson@example.com');
  await p.getByRole('button', { name: 'Sign in' }).click();
  await p.getByTestId('current-user').waitFor();
  await p.evaluate(async () => {
    const me = await (await fetch('/api/v1/me')).json()
    await fetch('/api/v1/admin/users/' + me.user.id, { method: 'PATCH', headers: { 'Content-Type': 'application/json', 'X-ProWiki-CSRF': '1' }, body: JSON.stringify({ displayName: 'Maria Svensson' }) })
  });
  const U = (path) => 'http://localhost:8080' + path;
  const shots = {
    home: async () => { await p.goto(U('/')); await p.waitForTimeout(800) },
    page: async () => { await p.goto(U(`/spaces/PAY/pages/${ids.rel}`)); await p.locator('.mermaid-diagram svg').waitFor(); await p.waitForTimeout(500) },
    'page-edit': async () => { await p.goto(U(`/spaces/PAY/pages/${ids.rel}?edit=true`)); await p.locator('.mermaid-diagram svg').waitFor(); await p.waitForTimeout(500) },
    'page-charts': async () => { await p.goto(U(`/spaces/PAY/pages/${ids.dash}`)); await p.getByTestId('embed-itemChart').nth(2).locator('svg[role="img"]').waitFor(); await p.waitForTimeout(500) },
    items: async () => { await p.goto(U('/spaces/PAY/items')); await p.waitForTimeout(800) },
    board: async () => { await p.goto(U('/spaces/PAY/board')); await p.waitForTimeout(800) },
    item: async () => { await p.goto(U(`/spaces/PAY/items/${ids.keys[0]}`)); await p.waitForTimeout(800) },
    ideas: async () => { await p.goto(U('/ideas')); await p.waitForTimeout(800) },
    timeline: async () => { await p.goto(U('/spaces/PAY/timeline?zoom=quarters')); await p.waitForTimeout(1000) },
    risks: async () => { await p.goto(U('/risks')); await p.waitForTimeout(800) },
    'risk-matrix': async () => { await p.goto(U('/risks?view=matrix')); await p.waitForTimeout(800) },
    controls: async () => { await p.goto(U('/spaces/ISMS/controls')); await p.waitForTimeout(800) },
    soa: async () => { await p.goto(U('/spaces/ISMS/soa?framework=iso27001-2022')); await p.waitForTimeout(800) },
    wheel: async () => { await p.goto(U('/wheel?year=2027')); await p.waitForTimeout(1000) },
    isms: async () => { await p.goto(U('/spaces/ISMS')); await p.waitForTimeout(800) },
    'new-space': async () => { await p.goto(U('/spaces')); await p.getByRole('button', { name: /New space/ }).click(); await p.getByLabel('Type').selectOption('management-system'); await p.waitForTimeout(500) },
    search: async () => { await p.goto(U('/search?q=swish')); await p.waitForTimeout(800) },
    automation: async () => { await p.goto(U('/spaces/PAY/settings')); await p.waitForTimeout(500); const t = p.getByRole('link', { name: 'Automation' }).or(p.getByRole('tab', { name: 'Automation' })); if (await t.count()) await t.first().click(); await p.waitForTimeout(800) },
    users: async () => { await p.goto(U('/settings/users')); await p.waitForTimeout(800) },
    ai: async () => { await p.goto(U('/settings/ai')); await p.waitForTimeout(800) },
  };
  for (const [name, fn] of Object.entries(shots)) {
    if (only && !only.split(',').includes(name)) continue;
    try { await fn(); await p.screenshot({ path: OUT + name + '.png' }) } catch (e) { console.log('shot failed', name, e.message.split('\n')[0]) }
  }
  console.log('errors', errors);
  await b.close();
})();
