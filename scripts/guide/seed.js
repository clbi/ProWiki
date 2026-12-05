// Seeds a realistic demo and captures guide screenshots.
const { chromium } = require('playwright');
const OUT = require('path').join(__dirname, '../../docs/images/guide/');
(async () => {
  const b = await chromium.launch();
  const errors = [];
  const ctxFor = async (email) => {
    const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2 });
    const p = await ctx.newPage();
    p.on('pageerror', (e) => errors.push(e.message));
    await p.goto('http://localhost:8080/login');
    await p.getByLabel('Development sign-in').fill(email);
    await p.getByRole('button', { name: 'Sign in' }).click();
    await p.getByTestId('current-user').waitFor();
    return p;
  };
  const mk = (p) => async (method, path, body) => {
    const [s, r] = await p.evaluate(async ([method, path, body]) => {
      const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-ProWiki-CSRF': '1' }, body: body ? JSON.stringify(body) : undefined });
      return [r.status, await r.json().catch(() => null)];
    }, [method, path, body]);
    if (s >= 400) console.log('FAIL', method, path, s, JSON.stringify(r).slice(0, 200));
    return r;
  };
  // Users appear on first sign-in.
  for (const e of ['ada.lindqvist@example.com', 'bo.nilsson@example.com', 'eva.berg@example.com']) (await ctxFor(e)).context().close();
  const p = await ctxFor('maria.svensson@example.com');
  const call = mk(p);
  const users = (await call('GET', '/users?q=example')).users;
  const uid = (n) => users.find((u) => u.email.startsWith(n)).id;
  const me = uid('maria'), ada = uid('ada'), bo = uid('bo'), eva = uid('eva');
  for (const [id, displayName] of [[me, 'Maria Svensson'], [ada, 'Ada Lindqvist'], [bo, 'Bo Nilsson'], [eva, 'Eva Berg']]) await call('PATCH', `/admin/users/${id}`, { displayName });

  const text = (t) => ({ type: 'text', text: t });
  const para = (...t) => ({ type: 'paragraph', content: t.map((x) => (typeof x === 'string' ? text(x) : x)) });
  const h = (level, t) => ({ type: 'heading', attrs: { level }, content: [text(t)] });
  const bullets = (...xs) => ({ type: 'bulletList', content: xs.map((x) => ({ type: 'listItem', content: [para(x)] })) });
  const doc = (...c) => ({ type: 'doc', content: c });

  const grp = await call('POST', '/groups', { name: 'Security team', description: 'Owns the ISMS and reviews risky changes' });
  if (grp?.id) for (const u of [ada, bo]) await call('POST', `/groups/${grp.id}/members`, { userId: u });
  // Product space with a delivery backlog.
  await call('POST', '/spaces', { key: 'PAY', name: 'Payments', type: 'product', description: 'Checkout, payment methods and payouts.' });
  for (const [u, role] of [[ada, 'editor'], [bo, 'editor'], [eva, 'viewer']]) await call('PUT', '/spaces/PAY/members', { principalType: 'user', principalId: u, role });
  const item = async (b) => call('POST', '/spaces/PAY/items', b);
  const move = (key, status) => call('POST', `/items/${key}/transition`, { status });
  const ini = await item({ type: 'initiative', title: 'Grow conversion in the Nordics', startDate: '2026-10-01', dueDate: '2027-06-30', assigneeId: me });
  const epics = [
    ['Swish and Vipps payments', '2026-11-02', '2027-01-29', ada, 'In progress'],
    ['One-click checkout', '2027-01-11', '2027-03-26', bo, 'Selected'],
    ['Payout reconciliation', '2026-10-05', '2026-12-18', ada, 'In review'],
    ['PSD3 readiness', '2027-02-15', '2027-05-28', me, 'Backlog'],
  ];
  const epicKeys = [];
  for (const [title, startDate, dueDate, a, st] of epics) {
    const e = await item({ type: 'epic', title, startDate, dueDate, assigneeId: a, parent: ini.key, priority: 'high' });
    epicKeys.push(e.key);
    if (st !== 'Backlog') await move(e.key, st);
  }
  const stories = [
    [0, 'story', 'Swish QR code at checkout', ada, 'In progress', 'high', ['swish', 'mobile'], 5],
    [0, 'story', 'Vipps deep link on Android', bo, 'In review', 'medium', ['vipps', 'mobile'], 3],
    [0, 'story', 'Refunds for Swish payments', ada, 'Selected', 'medium', ['swish'], 5],
    [0, 'bug', 'Swish callback times out under load', bo, 'In progress', 'highest', ['swish'], null],
    [1, 'story', 'Save card with network tokens', bo, 'Backlog', 'medium', ['cards'], 8],
    [1, 'story', 'Address autofill from BankID', eva, 'Backlog', 'low', ['checkout'], 5],
    [1, 'task', 'Threat model for stored cards', me, 'Selected', 'high', ['security'], null],
    [2, 'story', 'Match payouts to bank statements', ada, 'Done', 'high', ['finance'], 8],
    [2, 'story', 'Flag unmatched payouts', ada, 'In review', 'medium', ['finance'], 3],
    [2, 'bug', 'Currency rounding in payout report', bo, 'Done', 'medium', ['finance'], null],
    [3, 'task', 'Gap analysis against PSD3 draft', me, 'Backlog', 'medium', ['compliance'], null],
    [3, 'story', 'Strong customer authentication exemptions', eva, 'Backlog', 'low', ['compliance'], 5],
  ];
  const keys = [];
  for (const [ep, type, title, a, st, priority, labels, pts] of stories) {
    const it = await item({ type, title, assigneeId: a, parent: epicKeys[ep], priority, labels, fields: pts ? { story_points: pts } : undefined,
      dueDate: st === 'Done' ? undefined : epics[ep][2] });
    keys.push(it.key);
    if (st !== 'Backlog') await move(it.key, st);
  }
  await call('PATCH', `/items/${keys[0]}`, { description: doc(para('Show a Swish QR code on desktop checkout so customers can pay with their phone.'), h(3, 'Acceptance criteria'),
    bullets('The QR code refreshes before it expires', 'Payment status updates without reloading', 'Works in Chrome, Safari and Firefox')) });
  await call('POST', `/items/${keys[3]}/links`, { type: 'blocks', target: keys[0] });
  await call('POST', `/items/${keys[0]}/comments`, { body: doc(para('Design is ready in Figma. ', { type: 'mention', attrs: { id: bo, label: 'Bo Nilsson' } }, text(' can you check the polling interval?'))) });
  await call('POST', '/spaces/PAY/views', { kind: 'list', name: 'Mobile payments', query: 'label = mobile OR label = swish', config: {}, shared: true });

  // Ideas for discovery.
  const ideas = [
    ['Buy now, pay later with Klarna', 9000, 2, 80, 5], ['Pay by bank (open banking)', 4000, 2, 50, 8], ['Apple Pay express checkout', 12000, 1, 100, 3],
    ['Loyalty points at checkout', 3000, 1, 50, 5], ['Invoice payments for companies', 1500, 3, 80, 13],
  ];
  for (const [title, reach, impact, confidence, effort] of ideas) {
    const it = await item({ type: 'idea', title, fields: { reach, impact, confidence, effort } });
    if (title.startsWith('Buy now')) await call('PATCH', `/items/${it.key}`, { fields: { personal_data: true, security_impact: false, regulatory_scope: true } });
  }

  // Wiki pages.
  const home = await call('POST', '/spaces/PAY/pages', { title: 'Payments handbook', body: doc(para('Everything the payments team needs: how we work, how we release and who to ask.')) });
  const rel = await call('POST', '/spaces/PAY/pages', { parentId: home.id, title: 'Release process', body: doc(
    para('How a change reaches production. Every release follows the same path, and the board shows where each story is.'),
    { type: 'callout', attrs: { tone: 'warning' }, content: [para('Changes to card handling need an approved change request and a security review before release.')] },
    h(2, 'Flow'),
    { type: 'codeBlock', attrs: { language: 'mermaid' }, content: [text('flowchart LR\n  Story --> Review{Code review}\n  Review -->|approved| Staging --> Release\n  Review -->|changes| Story\n  Release --> Monitor')] },
    h(2, 'Stories in review'),
    { type: 'itemList', attrs: { space: 'PAY', query: 'status = "In review"', limit: 10 } },
  ) });
  await call('PUT', `/pages/${rel.id}/properties`, { ownerId: me, status: 'approved', classification: 'internal', reviewIntervalMonths: 12, reviewDate: '2027-06-01', custom: {} });
  const chart = (attrs) => ({ type: 'itemChart', attrs: { space: 'PAY', ...attrs } });
  const dash = await call('POST', '/spaces/PAY/pages', { parentId: home.id, title: 'Delivery dashboard', body: doc(
    para('Live numbers for the payments team. Charts count only the items you may see.'),
    chart({ title: 'Open stories, bugs and tasks', query: 'type IN (story, bug, task) AND statusCategory != done', chart: 'number' }),
    chart({ title: 'Work by status', query: 'type IN (story, bug, task)', chart: 'bar', by: 'status', split: 'type' }),
    chart({ title: 'Story points per assignee', query: 'statusCategory != done', chart: 'pie', by: 'assignee', measure: 'field:story_points' }),
    chart({ title: 'Type by priority', chart: 'table', by: 'type', split: 'priority' }),
  ) });
  await call('POST', '/spaces/PAY/pages', { parentId: home.id, title: 'On-call guide', body: doc(para('Who is on call and how to escalate.')) });
  await call('POST', '/spaces/PAY/pages', { parentId: home.id, title: 'Architecture decisions', body: doc(para('Short records of decisions and why we made them.')) });
  await call('POST', `/pages/${rel.id}/comments`, { body: doc(para('Should we add the canary step here?')), quote: 'Every release follows the same path' });

  // ISMS from template, with risks and controls.
  await call('POST', '/spaces', { key: 'ISMS', name: 'Information security', type: 'management-system', template: 'isms' });
  await call('POST', '/framework-library/iso27001-2022');
  await call('POST', '/framework-library/nis2');
  const risks = [
    ['Ransomware encrypts file servers', 'Cyber', 4, 5, 'mitigate', 2, 3], ['Phishing leads to account takeover', 'Cyber', 4, 4, 'mitigate', 2, 2],
    ['Payment provider outage', 'Supplier', 3, 4, 'transfer', 2, 3], ['Lost laptop with customer data', 'Physical', 3, 3, 'mitigate', 1, 3],
    ['Key developer leaves', 'People', 2, 3, 'accept', 2, 3], ['Misconfigured cloud storage', 'Cyber', 3, 5, 'mitigate', 1, 4],
  ];
  const riskKeys = [];
  for (const [title, category, l, i, treatment, rl, ri] of risks) {
    const it = await call('POST', '/spaces/ISMS/items', { type: 'risk', title });
    riskKeys.push(it.key);
    await call('PUT', `/items/${it.key}/risk`, { category, ownerId: [me, ada, bo][riskKeys.length % 3], threat: title, vulnerability: '', assets: 'Customer data',
      likelihood: l, impact: i, treatment, treatmentPlan: treatment === 'mitigate' ? 'Add controls and test them quarterly.' : '', residualLikelihood: rl, residualImpact: ri, reviewDate: '2027-03-01' });
  }
  const req = async (q) => (await call('GET', `/requirements?q=${encodeURIComponent(q)}&framework=iso27001-2022`)).requirements.map((r) => r.id).slice(0, 1);
  const controls = [
    ['C-01', 'Offline backups tested quarterly', 'Information backup', 'implemented', 'effective', 3, '2026-10-15'],
    ['C-02', 'Multi-factor authentication for all staff', 'Authentication information', 'implemented', 'effective', 12, '2026-03-01'],
    ['C-03', 'Phishing awareness training', 'Information security awareness', 'implemented', 'partially_effective', 6, '2026-05-10'],
    ['C-04', 'Disk encryption on laptops', 'User endpoint devices', 'implemented', 'effective', 12, '2026-08-20'],
    ['C-05', 'Supplier security reviews', 'Information security in supplier relationships', 'in_progress', '', 12, null],
    ['C-06', 'Cloud configuration monitoring', 'Monitoring activities', 'planned', '', 3, null],
  ];
  const ctl = [];
  for (const [ref, title, q, status, effectiveness, months, last] of controls) {
    ctl.push(await call('POST', '/spaces/ISMS/controls', { ref, title, status, effectiveness, ownerId: me, testFrequencyMonths: months, lastTestedAt: last, scheduleTests: false, requirementIds: await req(q) }));
  }
  const mitig = [[0, 0], [1, 1], [1, 2], [3, 3], [2, 4], [5, 5]];
  for (const [c, r] of mitig) await call('POST', `/controls/${ctl[c].id}/links`, { kind: 'mitigates', item: riskKeys[r] });

  // Privacy space from the PIMS template.
  await call('POST', '/spaces', { key: 'PRIV', name: 'Privacy', type: 'management-system', template: 'pims' });
  for (const [title, basis, subj] of [['Customer accounts', 'Contract', ['Customers']], ['Newsletter', 'Consent', ['Customers', 'Website visitors']], ['Payroll', 'Legal obligation', ['Employees']]])
    await call('POST', '/spaces/PRIV/items', { type: 'ropa', title, fields: { role: 'Controller', purpose: title, legal_basis: basis, data_subjects: subj } });

  // Automation rule.
  await call('POST', '/spaces/PAY/automation/rules', { name: 'Start work when a merge request opens', enabled: true, trigger: 'gitlab.mr.opened', condition: '', toStatus: '', integrationId: null, event: '',
    actions: [{ type: 'transition', status: 'In review' }, { type: 'comment', text: 'Merge request opened: {{url}}' }] });

  console.log(JSON.stringify({ keys, epicKeys, riskKeys, rel: rel.id, home: home.id, dash: dash.id }));
  require('fs').writeFileSync(require('path').join(require('os').tmpdir(), 'prowiki-guide-ids.json'), JSON.stringify({ keys, epicKeys, riskKeys, rel: rel.id, home: home.id, dash: dash.id }));
  console.log('errors', errors);
  await b.close();
})();
