import { expect, test, type Page } from '@playwright/test';

async function run(page: Page) {
  await page.getByTestId('run').click();
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });
}

/** Opens a Saved Query, which waits for Run, and runs it. */
async function openSaved(page: Page, name: string) {
  await page.getByTestId('saved-queries').getByRole('button', { name }).click();
  await expect(page.getByTestId('not-run')).toBeVisible();
  await run(page);
}

/** plumb opens on the Endpoint health board; swap it for an empty query in the same tab. */
async function writeQuery(page: Page) {
  await page.getByTestId('board').getByRole('button', { name: 'Write a query instead' }).click();
  await expect(page.getByTestId('not-run')).toBeVisible();
  await run(page);
}

test.beforeEach(async ({ page }) => {
  await page.goto('/');
  await expect(page.getByText('000000000000', { exact: false })).toBeVisible();
});

test('loads identity, environments and saved queries', async ({ page }) => {
  await expect(page.getByTestId('env-select')).toHaveValue('staging');
  await expect(page.getByTestId('saved-queries')).toContainText('Server errors by endpoint');
  await expect(page.getByTestId('board-table')).toBeVisible({ timeout: 15_000 });
  await writeQuery(page);
  await expect(page.getByTestId('results-table')).toBeVisible({ timeout: 15_000 });
});

test('opens on the Endpoint health board, sorts it, and drills into failing requests', async ({ page }) => {
  const board = page.getByTestId('board');
  const rows = board.getByTestId('board-row');
  await expect(rows.first()).toBeVisible({ timeout: 15_000 });
  await expect(board).toContainText('scanned');
  // The demo has Endpoints over the example thresholds.
  await expect(board.locator('tr.flagged').first()).toBeVisible();
  await expect(board.locator('td.over').first()).toBeVisible();

  // Sort by p99, slowest first; the sort is in the link.
  await board.getByRole('button', { name: /^p99/ }).click();
  await expect(board.locator('th[aria-sort="descending"]')).toContainText('p99');
  const p99s = await board.getByTestId('board-p99').allInnerTexts();
  const millis = p99s.map((v) => (v.endsWith(' s') ? parseFloat(v) * 1000 : parseFloat(v)));
  expect(millis).toEqual(millis.toSorted((a, b) => b - a));
  await page.reload();
  await expect(page.getByTestId('board').locator('th[aria-sort="descending"]')).toContainText('p99');

  // A failing Endpoint opens its failing Requests in a new tab, as a Request Set.
  const tabs = page.getByTestId('tabs').getByTestId('tab');
  const before = await tabs.count();
  const failing = page.getByTestId('board-row').filter({ has: page.getByTestId('board-failing') }).first();
  const endpoint = await failing.getByTestId('board-endpoint').innerText();
  await failing.getByTestId('board-failing').click();
  await expect(tabs).toHaveCount(before + 1, { timeout: 15_000 });
  await expect(page.getByTestId('filters')).toContainText('Request Set', { timeout: 15_000 });
  const crumbs = page.getByTestId('trail').getByTestId('crumb');
  await expect(crumbs).toHaveCount(2);
  await expect(crumbs.first()).toHaveText(`${endpoint} · 5xx`);
});

test('drills from errors by endpoint into the failing requests logs', async ({ page }) => {
  await openSaved(page, 'Server errors by endpoint');
  const table = page.getByTestId('results-table');
  await expect(table).toContainText('errors');

  // Click a route value in the first row and follow the declared follow-up.
  await table.locator('.row:not(.head)').first().getByRole('button', { name: /^\/v1\// }).click();
  const menu = page.getByTestId('value-menu');
  await expect(menu).toBeVisible();
  await menu.getByRole('menuitem', { name: /Logs of these failing requests/ }).click();

  await expect(page.getByTestId('filters')).toContainText('Request Set', { timeout: 15_000 });
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);
  await expect(table).toContainText('Application', { timeout: 15_000 });
  await expect(table).toContainText('Gateway');
  await expect(table).toContainText('Access');

  // Back to the first step through the Trail.
  await page.getByTestId('trail').locator('.crumb').first().click();
  await expect(table).toContainText('errors');
});

test('filters on a value, restores the trail from a link', async ({ page }) => {
  await openSaved(page, 'Application errors');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().click();
  const detail = page.getByTestId('detail');
  await expect(detail).toBeVisible();
  await detail.getByRole('button', { name: /"WEB"|"TASK"/ }).first().click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: 'Filter: = this value' }).click();
  await expect(page.getByTestId('filters')).toContainText('Execution Context');
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);

  const url = page.url();
  await page.goto('about:blank');
  await page.goto(url);
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);
  await expect(page.getByTestId('filters')).toContainText('Execution Context');
});

test('keeps data cells aligned with their column headers', async ({ page }) => {
  await openSaved(page, 'Application errors');
  const xs = await page.evaluate(() =>
    [...document.querySelectorAll('[data-testid=results-table] .row')].slice(0, 2).map((r) =>
      [...r.querySelectorAll(':scope > .cell')].map((c) => Math.round(c.getBoundingClientRect().x)),
    ),
  );
  expect(xs[1]).toEqual(xs[0]);
});

test('groups by a canonical field', async ({ page }) => {
  await openSaved(page, 'Application errors');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().click();
  await page.getByTestId('detail').getByRole('button', { name: /"WEB"|"TASK"/ }).first().click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: 'Group by Execution Context' }).click();
  await expect(table.locator('.row.head')).toContainText('count', { timeout: 15_000 });
});

test('asks for confirmation before a long production query', async ({ page }) => {
  await writeQuery(page);
  await page.getByTestId('env-select').selectOption('production');
  await expect(page.getByRole('alert').first()).toContainText('PRODUCTION');
  await page.getByTestId('range-button').click();
  await page.getByTestId('range-pop').getByRole('button', { name: '14d' }).click();
  await expect(page.getByRole('alertdialog')).toContainText('over the 7d confirmation limit');
  await page.getByTestId('confirm-run').click();
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });
});

test('live tail streams new entries', async ({ page }) => {
  await writeQuery(page);
  await page.getByTestId('tail-toggle').click();
  const tail = page.getByTestId('live-tail');
  await expect(tail).toContainText('live', { timeout: 10_000 });
  // Entries show in the same table as query results, with the Log Source columns.
  const table = tail.getByTestId('tail-table');
  await expect(table.locator('.row:not(.head)').first()).toBeVisible({ timeout: 10_000 });
  await expect(table.locator('.row.head')).toContainText('@timestamp');
  await table.locator('.row:not(.head)').first().click();
  await expect(tail.getByTestId('detail')).toBeVisible();
});

test('edits the team config from the settings menu', async ({ page }) => {
  await page.getByTestId('settings-button').click();
  await page.getByTestId('open-team-config').click();
  const dialog = page.getByTestId('team-config');
  await expect(dialog).toBeVisible();

  const cap = dialog.getByTestId('cfg-cap');
  await expect(cap).toHaveValue('200');
  await cap.fill('5000');
  await dialog.getByTestId('cfg-save').click();
  await expect(dialog.getByTestId('cfg-problems')).toContainText('1 to 1000');

  await cap.fill('250');
  await dialog.getByLabel('Label of staging').fill('Staging (e2e)');
  await dialog.getByTestId('cfg-save').click();
  await expect(page.getByText('Saved plumb.yaml')).toBeVisible();
  await expect(page.getByTestId('env-select')).toContainText('Staging (e2e)', { timeout: 10_000 });

  // The text view shows the saved file, comments included.
  await dialog.getByTestId('cfg-tab-file').click();
  await expect(dialog.getByTestId('cfg-file')).toHaveValue(/requestSetCap: 250/);
  await expect(dialog.getByTestId('cfg-file')).toHaveValue(/# Team configuration for plumb/);
});

test('adds, hides and removes Environments in the team config', async ({ page }) => {
  await page.getByTestId('settings-button').click();
  await page.getByTestId('open-team-config').click();
  const dialog = page.getByTestId('team-config');
  const newEnv = dialog.getByTestId('cfg-env-new');

  await newEnv.fill('staging');
  await dialog.getByTestId('cfg-env-add').click();
  await expect(dialog.getByTestId('cfg-env-problem')).toContainText('already listed');

  await newEnv.fill('qa');
  await newEnv.press('Enter');
  await expect(dialog.getByLabel('Label of qa')).toBeVisible();
  await dialog.getByLabel('Hide staging').check();
  await dialog.getByTestId('cfg-save').click();
  await expect(page.getByText('Saved plumb.yaml')).toBeVisible();
  await expect(page.getByTestId('env-select')).not.toContainText(/staging/i, { timeout: 10_000 });

  await dialog.getByTestId('cfg-tab-file').click();
  await expect(dialog.getByTestId('cfg-file')).toHaveValue(/qa: \{\}/);
  await expect(dialog.getByTestId('cfg-file')).toHaveValue(/hidden: true/);
  await dialog.getByTestId('cfg-tab-settings').click();

  await dialog.getByRole('button', { name: 'Remove qa' }).click();
  await dialog.getByLabel('Hide staging').uncheck();
  await dialog.getByTestId('cfg-save').click();
  await expect(page.getByTestId('env-select')).toContainText(/staging/i, { timeout: 10_000 });
  await expect(dialog.getByLabel('Label of qa')).toHaveCount(0);
});

test('adds, edits and removes Log Sources in the team config', async ({ page }) => {
  await page.getByTestId('settings-button').click();
  await page.getByTestId('open-team-config').click();
  const dialog = page.getByTestId('team-config');
  const newSource = dialog.getByTestId('cfg-source-new');

  await newSource.fill('gateway');
  await dialog.getByTestId('cfg-source-add').click();
  await expect(dialog.getByTestId('cfg-source-problem')).toContainText('already a Log Source');

  await newSource.fill('jobs');
  await newSource.press('Enter');
  await dialog.getByTestId('cfg-save').click();
  await expect(dialog.getByTestId('cfg-problems')).toContainText('jobs: every condition needs a field.');

  await dialog.getByLabel('Field of condition 1 of jobs').fill('job_id');
  await dialog.getByLabel('Test of condition 1 of jobs').selectOption('present');
  await dialog.getByLabel('Label of jobs').fill('Jobs');
  await dialog.getByLabel('Label of gateway').fill('Gateway (e2e)');
  await dialog.getByTestId('cfg-save').click();
  await expect(page.getByText('Saved plumb.yaml')).toBeVisible();

  await dialog.getByTestId('cfg-tab-file').click();
  await expect(dialog.getByTestId('cfg-file')).toHaveValue(/- name: jobs\n\s+label: Jobs\n\s+match:\n\s+present: \[job_id\]/);
  await expect(dialog.getByTestId('cfg-file')).toHaveValue(/label: Gateway \(e2e\)/);
  await dialog.getByTestId('cfg-tab-settings').click();

  // Canonical Fields still map gateway: the server refuses to drop it.
  await dialog.getByRole('button', { name: 'Remove gateway' }).click();
  await dialog.getByTestId('cfg-save').click();
  await expect(dialog.getByTestId('cfg-save-error')).toContainText('unknown Log Source "gateway"');

  await dialog.getByTestId('cfg-tab-settings').click(); // reload from the file
  await dialog.getByRole('button', { name: 'Remove jobs' }).click();
  await dialog.getByLabel('Label of gateway').fill('Gateway');
  await dialog.getByTestId('cfg-save').click();
  await expect(page.getByText('Saved plumb.yaml')).toBeVisible();
  await expect(dialog.getByLabel('Label of jobs')).toHaveCount(0);
});

test('picks Log Sources from a dropdown in the query editor and Live Tail', async ({ page }) => {
  await writeQuery(page);
  const button = page.getByTestId('sources-button');
  await expect(button).toHaveText(/All sources \(3\)/);
  await button.click();
  const list = page.getByTestId('sources-list');
  await list.getByRole('checkbox', { name: 'Access' }).uncheck();
  await expect(button).toHaveText(/Gateway, Application/);
  await list.getByRole('checkbox', { name: 'Access' }).check();
  await expect(button).toHaveText(/All sources/);
  await list.getByRole('button', { name: 'Show only Gateway' }).click();
  await expect(list).toBeHidden();
  await expect(button).toHaveText(/^Gateway/);

  await page.getByTestId('tail-toggle').click();
  const tail = page.getByTestId('live-tail');
  await tail.getByTestId('tail-sources-button').click();
  await page.getByTestId('tail-sources-list').getByRole('checkbox', { name: 'Application' }).uncheck();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('tail-sources-list')).toBeHidden();
  await expect(tail.getByTestId('tail-sources-button')).toHaveText(/Access, Gateway/);
});

test('saves the current query as a Saved Query', async ({ page }) => {
  await writeQuery(page);
  await page.getByTestId('query-text').fill('filter status >= 400\n| stats count(*) as n by route');
  await page.getByRole('button', { name: 'Save as Saved Query…' }).click();
  const dialog = page.getByRole('dialog', { name: 'Save as Saved Query' });
  await dialog.getByLabel('Name', { exact: true }).fill('E2E client errors');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('saved-queries')).toContainText('E2E client errors');
});

test('folds Saved Queries named like folders and remembers it', async ({ page }) => {
  await writeQuery(page);
  for (const name of ['E2E SSO/title-1', 'E2E SSO/title-2']) {
    await page.getByRole('button', { name: 'Save as Saved Query…' }).click();
    const dialog = page.getByRole('dialog', { name: 'Save as Saved Query' });
    await dialog.getByLabel('Name', { exact: true }).fill(name);
    await dialog.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dialog).toBeHidden();
  }
  const list = page.getByTestId('saved-queries');
  const folder = list.getByTestId('query-folder').filter({ hasText: 'E2E SSO' });
  const title = list.getByRole('button', { name: 'title-1' });
  await expect(folder).toHaveAttribute('aria-expanded', 'true');
  await expect(folder).toContainText('2');
  await expect(title).toBeVisible();

  await folder.click();
  await expect(title).toBeHidden();
  await page.reload();
  await expect(folder).toHaveAttribute('aria-expanded', 'false');
  await expect(title).toBeHidden();

  // Search finds what is in a closed folder, by its full name.
  const search = page.getByPlaceholder('Search queries or tags');
  await search.fill('sso/title-1');
  await expect(list.getByRole('button', { name: 'E2E SSO/title-1' })).toBeVisible();
  await search.fill('');

  await folder.click();
  await expect(title).toBeVisible();
});

test('opens a Saved Query without running it, in one tab, keeping its draft', async ({ page }) => {
  const runs: string[] = [];
  await expect(page.getByTestId('board-table')).toBeVisible({ timeout: 15_000 });
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/api/runs')) runs.push(r.url());
  });
  const tabs = page.getByTestId('tabs').getByTestId('tab');
  const before = await tabs.count();
  const list = page.getByTestId('saved-queries');
  const text = page.getByTestId('query-text');

  await list.getByRole('button', { name: 'Application errors' }).click();
  await expect(page.getByTestId('not-run')).toBeVisible();
  await page.getByTestId('range-button').click();
  await page.getByTestId('range-pop').getByRole('button', { name: '3d', exact: true }).click();
  await text.fill('fields @message\n| limit 7');
  await list.getByRole('button', { name: 'Errors by type' }).click();
  await expect(tabs).toHaveCount(before + 2);

  // The same Saved Query again: back to its tab, still waiting, with what was typed.
  await list.getByRole('button', { name: 'Application errors' }).click();
  await expect(tabs).toHaveCount(before + 2);
  await expect(text).toContainText('limit 7');
  await page.reload();
  await expect(page.getByTestId('not-run')).toBeVisible();
  await expect(text).toContainText('limit 7');
  expect(runs).toEqual([]);

  await text.press('ControlOrMeta+Enter');
  await expect(page.getByTestId('status')).toContainText('7 rows', { timeout: 15_000 });

  // History opens without running too.
  const ran = runs.length;
  await page.getByTestId('sidebar').getByRole('button', { name: 'History' }).click();
  await page.getByTestId('sidebar').getByRole('listitem').getByRole('button').first().click();
  await expect(tabs).toHaveCount(before + 3);
  await expect(text).toContainText('limit 7');
  expect(runs).toHaveLength(ran);
});

test('updates a Saved Query without running it', async ({ page }) => {
  const list = page.getByTestId('saved-queries');
  await list.getByRole('button', { name: 'Slowest endpoints' }).click();
  const text = page.getByTestId('query-text');
  await text.fill('stats max(latency) as worst by route');
  await page.getByTestId('revert-saved').click();
  await expect(text).not.toContainText('worst');
  await text.fill('stats max(latency) as worst by route');

  await page.getByTestId('update-saved').click();
  const dialog = page.getByRole('dialog', { name: 'Update Saved Query' });
  await expect(dialog.getByLabel('Name', { exact: true })).toHaveValue('Slowest endpoints');
  await dialog.getByLabel('Name', { exact: true }).fill('Worst endpoints (e2e)');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  await expect(list).toContainText('Worst endpoints (e2e)');
  await expect(list).not.toContainText('Slowest endpoints');
  await expect(page.getByRole('tab', { selected: true })).toHaveText('Worst endpoints (e2e)');
  await expect(page.getByTestId('not-run')).toBeVisible();

  // Another tab opened from the file has the new text.
  await page.getByRole('button', { name: 'Close Worst endpoints (e2e)' }).click();
  await list.getByRole('button', { name: 'Worst endpoints (e2e)' }).click();
  await expect(text).toHaveText('stats max(latency) as worst by route');
  await expect(page.getByTestId('revert-saved')).toHaveCount(0);
});

test('deletes a Saved Query after asking, unless something uses it', async ({ page }) => {
  await writeQuery(page);
  await page.getByRole('button', { name: 'Save as Saved Query…' }).click();
  const save = page.getByRole('dialog', { name: 'Save as Saved Query' });
  await save.getByLabel('Name', { exact: true }).fill('E2E to delete');
  await save.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(save).toBeHidden();

  const list = page.getByTestId('saved-queries');
  const row = list.getByRole('listitem').filter({ hasText: 'E2E to delete' });
  await row.getByRole('button', { name: 'E2E to delete' }).click();
  await expect(page.getByTestId('update-saved')).toBeVisible();
  const text = await page.getByTestId('query-text').innerText();

  const dialog = page.getByRole('alertdialog', { name: 'Delete Saved Query' });
  await row.getByRole('button', { name: 'Delete', exact: true }).click();
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(row).toBeVisible();

  await row.getByRole('button', { name: 'Delete', exact: true }).click();
  await dialog.getByRole('button', { name: 'Delete' }).click();
  await expect(dialog).toBeHidden();
  await expect(row).toHaveCount(0);
  // Its tab stays, as a query of its own.
  await expect(page.getByRole('tab', { selected: true })).toHaveText('E2E to delete');
  expect(await page.getByTestId('query-text').innerText()).toBe(text);
  await expect(page.getByTestId('update-saved')).toHaveCount(0);

  // The board and follow-ups open this one.
  const used = list.getByRole('listitem').filter({ hasText: 'Logs of a Request Set' });
  await used.getByRole('button', { name: 'Delete', exact: true }).click();
  await dialog.getByRole('button', { name: 'Delete' }).click();
  await expect(dialog).toContainText('still in use');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(used).toBeVisible();
});

test('colors, checks and completes the query', async ({ page }) => {
  await page.getByTestId('board').getByRole('button', { name: 'Write a query instead' }).click();
  const text = page.getByTestId('query-text');
  await text.fill('fitler status >= 500');
  await expect(text.locator('.tok-command')).toHaveText('fitler');
  await expect(text.locator('.cm-lintRange-warning')).toHaveText('fitler', { timeout: 5_000 });

  await text.fill('');
  await text.pressSequentially('filt');
  const options = page.locator('.cm-tooltip-autocomplete');
  await expect(options).toContainText('filterIndex');
  await page.waitForTimeout(150); // CodeMirror ignores Enter right after the list opens
  await page.keyboard.press('Enter');
  await text.pressSequentially(' {{acc');
  await expect(options).toContainText('account');
  await page.waitForTimeout(150);
  await page.keyboard.press('Enter');
  await expect(text).toHaveText('filter {{account}}');
  await expect(page.getByTestId('param-account')).toBeVisible();
});

test('fills variables typed into a query, guessing their type', async ({ page }) => {
  await writeQuery(page);
  await page.getByTestId('query-text').fill('filter {{account}} and status >= {{min_status}}\n| stats count(*) as n by route');

  const account = page.getByTestId('param-account');
  const minStatus = page.getByTestId('param-min_status');
  await expect(account.getByLabel('Type of account')).toHaveValue('field:account');
  await expect(minStatus.getByLabel('Type of min_status')).toHaveValue('int');

  await account.getByRole('textbox').fill('7');
  await minStatus.getByRole('textbox').fill('400');
  await page.getByRole('button', { name: 'Show generated query' }).click();
  const compiled = page.locator('.compiled pre');
  await expect(compiled).toContainText('status >= 400');
  await expect(compiled).not.toContainText('{{');

  // Changing the type is remembered and used by the next compile.
  await account.getByLabel('Type of account').selectOption('string');
  await page.getByRole('button', { name: 'Hide generated query' }).click();
  await page.getByRole('button', { name: 'Show generated query' }).click();
  await expect(compiled).toContainText('filter "7" and status >= 400');

  await account.getByLabel('Type of account').selectOption('field:account');
  await page.getByTestId('run').click();
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });

  // Saving keeps the declarations, so the Saved Query opens with its inputs.
  await page.getByRole('button', { name: 'Save as Saved Query…' }).click();
  const dialog = page.getByRole('dialog', { name: 'Save as Saved Query' });
  await dialog.getByLabel('Name', { exact: true }).fill('E2E account errors');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await page.getByTestId('saved-queries').getByRole('button', { name: 'E2E account errors' }).click();
  await expect(page.getByTestId('param-account').getByLabel('Type of account')).toHaveValue('field:account');
  await expect(page.getByTestId('param-min_status').getByLabel('Type of min_status')).toHaveValue('int');
});

test('collapses and resizes panels, and remembers the layout', async ({ page }) => {
  await openSaved(page, 'Application errors');

  // Collapse the histogram and the sidebar.
  await page.getByTestId('collapse-histogram').click();
  await expect(page.getByTestId('histogram').locator('.chart')).toHaveCount(0);
  await page.getByTestId('collapse-sidebar').click();
  await expect(page.getByTestId('saved-queries')).toBeHidden();

  // Drag the editor splitter down by 80px.
  const editor = page.getByTestId('editor');
  const before = (await editor.boundingBox())!.height;
  const bar = (await page.getByTestId('splitter-editor').boundingBox())!;
  await page.mouse.move(bar.x + bar.width / 2, bar.y + bar.height / 2);
  await page.mouse.down();
  await page.mouse.move(bar.x + bar.width / 2, bar.y + bar.height / 2 + 80, { steps: 5 });
  await page.mouse.up();
  const after = (await editor.boundingBox())!.height;
  expect(after).toBeGreaterThan(before + 60);

  // Collapsed state and sizes survive a reload.
  await page.reload();
  await expect(page.getByTestId('saved-queries')).toBeHidden();
  await expect(page.getByTestId('histogram').locator('.chart')).toHaveCount(0);
  expect((await page.getByTestId('editor').boundingBox())!.height).toBeCloseTo(after, -1);

  // Collapsed editor keeps the Run button; reset restores everything.
  await page.getByTestId('collapse-editor').click();
  await expect(page.getByTestId('query-text')).toBeHidden();
  await expect(page.getByTestId('run')).toBeVisible();
  await page.getByTestId('settings-button').click();
  await page.getByTestId('reset-layout').click();
  await expect(page.getByTestId('saved-queries')).toBeVisible();
  await expect(page.getByTestId('query-text')).toBeVisible();
});

test('starts a fresh query and closes steps of the Trail', async ({ page }) => {
  await openSaved(page, 'Application errors');
  const crumbs = page.getByTestId('trail').getByTestId('crumb');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().click();
  await page.getByTestId('detail').getByRole('button', { name: /"WEB"|"TASK"/ }).first().click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: 'Filter: = this value' }).click();
  await expect(crumbs).toHaveCount(2);

  // Middle-click closes a step and goes back to the previous one.
  await crumbs.nth(1).click({ button: 'middle' });
  await expect(crumbs).toHaveCount(1);
  await expect(crumbs.first()).toHaveClass(/active/);
  await expect(crumbs.first()).toHaveText('Application errors');

  // A new tab opens on the board, which can give way to an empty ad-hoc query.
  const tabs = page.getByTestId('tabs').getByTestId('tab');
  const before = await tabs.count();
  await page.getByTestId('new-query').click();
  await expect(tabs).toHaveCount(before + 1);
  await expect(crumbs).toHaveCount(1);
  await expect(crumbs.first()).toHaveText('Endpoint health');
  await writeQuery(page);
  await expect(crumbs).toHaveCount(1);
  await expect(crumbs.first()).toHaveText('Ad-hoc query');
  await expect(page.getByTestId('query-text')).toHaveText('sort @timestamp desc');
});

test('keeps each query in its own tab and switches between them', async ({ page }) => {
  const tabs = page.getByTestId('tabs').getByTestId('tab');
  const crumbs = page.getByTestId('trail').getByTestId('crumb');

  await openSaved(page, 'Application errors');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().click();
  await page.getByTestId('detail').getByRole('button', { name: /"WEB"|"TASK"/ }).first().click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: 'Filter: = this value' }).click();
  await expect(crumbs).toHaveCount(2);

  // Another Saved Query opens next to it instead of replacing it.
  await openSaved(page, 'Server errors by endpoint');
  await expect(tabs.filter({ hasText: 'Application errors' })).toHaveCount(1);
  await expect(page.getByRole('tab', { selected: true })).toHaveText('Server errors by endpoint');
  await expect(crumbs).toHaveCount(1);

  // Switching back restores the whole Trail of that tab.
  await tabs.filter({ hasText: 'Application errors' }).click();
  await expect(crumbs).toHaveCount(2);
  await expect(crumbs.first()).toHaveText('Application errors');
  await expect(crumbs.nth(1)).toHaveClass(/active/);

  // The tabs survive a reload.
  const count = await tabs.count();
  await page.reload();
  await expect(tabs).toHaveCount(count);
  await expect(page.getByRole('tab', { selected: true })).toHaveText('Application errors');

  // Closing a tab shows the one before it; closing the last step of a tab closes the tab.
  await page.getByRole('button', { name: 'Close Server errors by endpoint' }).click();
  await expect(tabs).toHaveCount(count - 1);
  await crumbs.nth(1).click({ button: 'middle' });
  await crumbs.first().click({ button: 'middle' });
  await expect(tabs).toHaveCount(count - 2);
  await expect(tabs.filter({ hasText: 'Application errors' })).toHaveCount(0);
});

test('opens the timeline of a Request from its request id and switches views', async ({ page }) => {
  await openSaved(page, 'Application errors');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().click();
  await page.getByTestId('detail').getByRole('button', { name: /^"01M9/ }).first().click();
  await page.getByTestId('open-timeline').click();

  const panel = page.getByTestId('timeline-panel');
  await expect(panel).toContainText('Request', { timeout: 15_000 });
  await expect(page.getByTestId('timeline')).toBeVisible();
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);
  await expect(page.getByTestId('range-button')).toContainText('Step:');
  await expect(table).toContainText('Access');

  await page.getByTestId('view-table').click();
  await expect(panel).toBeHidden();
  await page.getByTestId('view-timeline').click();
  await expect(panel).toBeVisible();

  // The view is part of the link.
  const url = page.url();
  await page.goto('about:blank');
  await page.goto(url);
  await expect(page.getByTestId('timeline-panel')).toBeVisible({ timeout: 15_000 });
});

// Rows are clicked at their left edge: their middle can be a value, which opens the value menu.
test('shows every log around a Request entry, without its filters', async ({ page }) => {
  await openSaved(page, 'Application errors');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().click({ position: { x: 4, y: 4 } });
  const detail = page.getByTestId('detail');
  await detail.getByRole('button', { name: /^"01M9/ }).first().click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: 'Filter: = this value' }).click();
  await expect(page.getByTestId('filters')).toContainText('Request');
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });

  await table.locator('.row:not(.head)').first().click({ position: { x: 4, y: 4 } });
  await page.getByTestId('open-around').click();

  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(3);
  await expect(page.getByTestId('trail')).toContainText('Around');
  await expect(page.getByTestId('range-button')).toContainText('Step:');
  await expect(page.getByTestId('filters')).toBeHidden();
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });
  // The entry it was opened from is selected, among entries of other Requests and Log Sources.
  await expect(table.locator('.row.selected')).toHaveCount(1);
  await expect(page.getByTestId('detail')).toBeVisible();
  await expect(table).toContainText('Access');

  // The value menu offers it too.
  await table.locator('.row.selected .val').filter({ hasText: /\S/ }).nth(1).click();
  await expect(page.getByTestId('menu-open-around')).toBeVisible();
});

test('stacks the Requests of a Request Set and drills into one', async ({ page }) => {
  await page.getByTestId('range-button').click();
  await page.getByTestId('range-pop').getByRole('button', { name: '3d', exact: true }).click();
  await openSaved(page, 'Server errors by endpoint');
  const table = page.getByTestId('results-table');
  await table.locator('.row:not(.head)').first().getByRole('button', { name: /^\/v1\// }).click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: /Logs of these failing requests/ }).click();

  const panel = page.getByTestId('timeline-panel');
  await expect(panel).toContainText(/\d+ Requests/, { timeout: 15_000 });
  await panel.getByRole('combobox', { name: 'Sort Requests' }).selectOption('errors');
  await panel.getByRole('button', { name: 'Clock' }).click();
  await expect(panel.getByRole('button', { name: 'Clock' })).toHaveAttribute('aria-pressed', 'true');

  await page.getByTestId('timeline-request').first().dispatchEvent('click');
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(3);
  await expect(panel).toContainText(/Request \S+/, { timeout: 15_000 });
});

test('filters on a value picked from the field facets', async ({ page }) => {
  // Facets cover raw entries: an ad-hoc query lists them from every Log Source.
  await page.getByTestId('new-query').click();
  await writeQuery(page);
  const facet = page.getByTestId('facets').getByTestId('facet-execution_context');
  await expect(facet).toBeVisible();
  const first = facet.locator('button.value').first();
  const value = (await first.locator('.name').innerText()).trim();
  await first.click();
  const menu = page.getByTestId('value-menu');
  await expect(menu).toContainText('Execution Context');
  await menu.getByRole('menuitem', { name: 'Filter: = this value' }).click();
  await expect(page.getByTestId('filters')).toContainText(`Execution Context = ${value}`);
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);
  // After the new step runs, the facet holds only the chosen value.
  await expect(facet.locator('button.value')).toHaveCount(1, { timeout: 15_000 });
  await expect(facet).toContainText(value);
});

test('groups Application errors by message pattern and lists one pattern’s entries', async ({ page }) => {
  await openSaved(page, 'Application errors');
  // Application-only: its message column is the default field.
  await expect(page.getByTestId('pattern-field')).toHaveValue('message');
  // The raw JSON line has ids and timestamps to turn into tokens, and braces and quotes to escape.
  await page.getByTestId('pattern-field').selectOption('@message');
  await page.getByTestId('group-by-pattern').click();

  const patterns = page.getByTestId('pattern-table');
  await expect(patterns).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);
  await expect(page.getByTestId('trail')).toContainText('patterns of @message');
  const first = patterns.getByTestId('pattern-row').first();
  await expect(first).toBeVisible();

  // Survives a reload from the link.
  await page.reload();
  await expect(patterns.getByTestId('pattern-row').first()).toBeVisible({ timeout: 15_000 });

  const count = (await patterns.getByTestId('pattern-row').first().locator('.num').first().innerText()).trim();
  await expect(patterns.locator('mark.token').first()).toBeVisible();

  await patterns.getByTestId('pattern-entries').first().click();
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(3);
  await expect(page.getByTestId('trail')).toContainText('→ entries');
  await expect(page.getByTestId('results-table')).toBeVisible({ timeout: 15_000 });
  // Every entry of the pattern, and only those.
  await expect(page.getByTestId('status')).toContainText(`${count} rows`, { timeout: 15_000 });
});

test('explores Jobs per name, drills into stuck ones and opens a Request Timeline', async ({ page }) => {
  await page.getByTestId('open-jobs').click();
  const names = page.getByTestId('jobs-names');
  await expect(names).toContainText('SyncOrderToWarehouse', { timeout: 15_000 });
  await expect(page.getByTestId('histogram')).toHaveCount(0);

  await page.getByTestId('jobs-panel').getByRole('button', { name: 'Stuck only' }).click();
  await expect(names.getByTestId('job-stuck').first()).not.toHaveText('0');
  await names.getByTestId('job-name').filter({ hasText: 'SyncOrderToWarehouse' }).click();

  const runs = page.getByTestId('jobs-runs');
  await expect(runs.getByTestId('job-status').first()).toHaveText('stuck');
  await expect(page.getByTestId('trail').locator('.crumb')).toHaveCount(2);

  // The drill-down and its filter come back from a link.
  const url = page.url();
  await page.goto('about:blank');
  await page.goto(url);
  await expect(page.getByTestId('jobs-runs').getByTestId('job-status').first()).toHaveText('stuck', { timeout: 15_000 });

  await page.getByTestId('jobs-runs').getByTestId('job-run').first().click();
  await expect(page.getByTestId('timeline-panel')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId('timeline-panel')).toContainText('job.started');
});

test('opens Saved Queries and looks up a pasted value from the command palette', async ({ page }) => {
  const tabs = page.getByTestId('tabs').getByTestId('tab');
  await expect(page.getByTestId('board-table')).toBeVisible({ timeout: 15_000 });
  const before = await tabs.count();

  // ⌘K / Ctrl+K, then a number: its integer fields come first; pick the Account.
  await page.keyboard.press('ControlOrMeta+k');
  const palette = page.getByTestId('palette');
  await expect(palette).toBeVisible();
  await page.getByTestId('palette-input').fill('35');
  await expect(palette.getByTestId('palette-item').first()).toContainText(' = 35');
  await palette.getByTestId('palette-item').filter({ hasText: 'Account = 35' }).click();
  await expect(palette).toBeHidden();
  await expect(tabs).toHaveCount(before + 1);
  await expect(page.getByTestId('filters')).toContainText('Account = 35');
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });

  // The header button, then a Saved Query by name, picked with the arrow keys.
  await page.getByTestId('open-palette').click();
  await page.getByTestId('palette-input').fill('errors endpoint');
  await expect(palette.getByTestId('palette-item').first()).toContainText('Server errors by endpoint');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowUp');
  await page.keyboard.press('Enter');
  await expect(tabs).toHaveCount(before + 2);
  await run(page);
  await expect(page.getByTestId('results-table')).toContainText('errors', { timeout: 15_000 });

  // Escape closes it without opening anything.
  await page.keyboard.press('ControlOrMeta+k');
  await page.keyboard.press('Escape');
  await expect(palette).toBeHidden();
  await expect(tabs).toHaveCount(before + 2);
});

test('shows facets for a Saved Query ending in fields and filters on one', async ({ page }) => {
  // Application errors projects columns with `fields`: no @message to parse.
  await openSaved(page, 'Application errors');
  const facets = page.getByTestId('facets');
  await expect(facets).toBeVisible();
  await expect(facets.getByTestId('facet-level')).toContainText('Level');
  await expect(facets.getByTestId('facet-message')).toBeVisible();
  // One Log Source on the step: its rows are attributed to it.
  await expect(facets.getByTestId(`facet-@source`)).toContainText('Application');

  const account = facets.getByTestId('facet-account');
  const first = account.locator('button.value').first();
  const value = (await first.locator('.name').innerText()).trim();
  await first.click();
  await page.getByTestId('value-menu').getByRole('menuitem', { name: 'Filter: = this value' }).click();
  await expect(page.getByTestId('filters')).toContainText(`Account = ${value}`);
  await expect(account.locator('button.value')).toHaveCount(1, { timeout: 15_000 });
  await expect(account).toContainText(value);
});

test('filters Live Tail locally from a facet without restarting the stream', async ({ page }) => {
  await writeQuery(page);
  await page.getByTestId('tail-toggle').click();
  const tail = page.getByTestId('live-tail');
  await expect(tail).toContainText('live', { timeout: 10_000 });
  const table = tail.getByTestId('tail-table');
  await expect(table.locator('.row:not(.head)').first()).toBeVisible({ timeout: 10_000 });
  // Wait for entries from more than one Log Source, so showing one hides some.
  const sources = tail.getByTestId('facets').getByTestId('facet-@source');
  await expect(sources.locator('button.value')).not.toHaveCount(1, { timeout: 15_000 });
  const count = tail.getByTestId('tail-count');
  const before = Number((await count.innerText()).match(/^(\d+) shown/)![1]);

  const first = sources.locator('button.value').first();
  const value = (await first.locator('.name').innerText()).trim();
  await first.click();
  const menu = page.getByTestId('value-menu');
  await expect(menu.getByRole('menuitem', { name: /Filter: = this value \(restarts Live Tail\)/ })).toBeVisible();
  await menu.getByTestId('menu-tail-show').click();

  // A local filter: a chip, no new Trail step, and the buffered entries are kept.
  const chip = tail.getByTestId('tail-filter-chip');
  await expect(chip).toHaveText(new RegExp(`Log Source = ${value}`, 'i'));
  await expect(page.getByTestId('filters')).toHaveCount(0);
  await expect(count).toHaveText(/^\d+ shown of \d+/);
  const total = Number((await count.innerText()).match(/ of (\d+)/)![1]);
  expect(total).toBeGreaterThanOrEqual(before);
  await expect(table.locator('.row:not(.head)').first()).toBeVisible();
  await expect(sources.locator('button.value')).toHaveCount(1);
  await expect(tail.getByTestId('tail-sources-button')).toHaveText(new RegExp(value, 'i'));

  await chip.getByRole('button', { name: /Remove local filter/ }).click();
  await expect(chip).toHaveCount(0);
  await expect(count).not.toContainText(' of ');
  await expect(sources.locator('button.value')).not.toHaveCount(1);
});

test('compares a step with a Baseline: new error types, a link that keeps it, and an overlaid chart', async ({ page }) => {
  // The demo's production has an incident in its last hour that the hour before lacks.
  await page.getByTestId('env-select').selectOption('production');
  await openSaved(page, 'Errors by type');
  const select = page.getByTestId('compare-select');
  await expect(page.getByTestId('compare-table')).toHaveCount(0);

  await select.selectOption({ label: 'Previous period' });
  const table = page.getByTestId('compare-table');
  await expect(table).toBeVisible({ timeout: 15_000 });
  const added = table.locator('[data-testid="compare-row"][data-status="new"]');
  await expect(added.filter({ hasText: 'InventoryTimeoutError' })).toHaveCount(1);
  // Biggest change first, so the incident leads.
  await expect(table.getByTestId('compare-row').first()).toContainText('InventoryTimeoutError');
  // The Baseline is a second billed query: its bytes show next to the step's.
  await expect(page.getByTestId('compare-status')).toContainText('scanned');

  // Compare is part of the step: a link reopens it.
  await page.reload();
  await expect(page.getByTestId('compare-select')).toHaveValue('previous');
  await expect(page.getByTestId('compare-table')).toBeVisible({ timeout: 15_000 });

  await page.getByTestId('compare-select').selectOption({ label: 'Off' });
  await expect(page.getByTestId('compare-table')).toHaveCount(0);
  await expect(page.getByTestId('results-table')).toBeVisible();

  // A time series gets the Baseline drawn over it, lined up on the current range.
  await openSaved(page, 'Server errors over time');
  await page.getByTestId('compare-select').selectOption({ label: 'Same time yesterday' });
  await expect(page.getByTestId('series')).toContainText('errors (baseline)', { timeout: 15_000 });
});

test('opens an Account profile from the command palette and drills into its figures', async ({ page }) => {
  const tabs = page.getByTestId('tabs').getByTestId('tab');
  await expect(page.getByTestId('board-table')).toBeVisible({ timeout: 15_000 });
  const before = await tabs.count();

  await page.keyboard.press('ControlOrMeta+k');
  await page.getByTestId('palette-input').fill('35');
  await page.getByTestId('palette').getByTestId('palette-item').filter({ hasText: 'Profile of Account 35' }).click();
  await expect(tabs).toHaveCount(before + 1);

  // Account 35 is the demo's noisy one: Requests, 5xx, its API keys and errors.
  const profile = page.getByTestId('profile');
  await expect(profile).toContainText('Account 35');
  await expect(page.getByTestId('profile-requests')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId('profile-5xx')).toContainText('%');
  await expect(page.getByTestId('profile-counterparts')).toContainText('API key');
  await expect(page.getByTestId('profile-exceptions')).toBeVisible({ timeout: 15_000 });
  await expect(profile).toContainText('scanned');

  // An Endpoint opens that Account + Endpoint's entries in a new tab.
  const endpoint = page.getByTestId('profile-busiest').getByTestId('profile-endpoint').first();
  const name = (await endpoint.innerText()).trim();
  await endpoint.click();
  await expect(tabs).toHaveCount(before + 2);
  await expect(page.getByTestId('filters')).toContainText('Account = 35');
  await expect(page.getByTestId('filters')).toContainText(name);
  await expect(page.getByTestId('status')).toContainText('rows', { timeout: 15_000 });

  // An Account value in the facets opens its profile from the value menu.
  await page.getByTestId('facets').getByTestId('facet-account').locator('button.value').first().click();
  await page.getByTestId('menu-open-profile').click();
  await expect(tabs).toHaveCount(before + 3);
  await expect(page.getByTestId('profile')).toContainText('Account 35');
});
