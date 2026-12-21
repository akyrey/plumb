import { execFileSync } from 'node:child_process';
import { cpSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { expect, test, type Page } from '@playwright/test';

// The server started without --config (playwright.config.ts): plumb sets up
// its own team config from the example and switches source from the UI.
test.use({ baseURL: 'http://localhost:7980' });

/** A git repository holding the example team config, with requestSetCap changed so it can be told apart. */
function teamRepo(): string {
  const repo = mkdtempSync(join(tmpdir(), 'plumb-e2e-repo-'));
  cpSync(resolve('../examples/team-config'), repo, { recursive: true });
  const main = join(repo, 'plumb.yaml');
  writeFileSync(main, readFileSync(main, 'utf8').replace('requestSetCap: 200', 'requestSetCap: 333'));
  const git = (...args: string[]) =>
    execFileSync('git', ['-c', 'user.name=e2e', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgsign=false', ...args], { cwd: repo });
  git('init', '--quiet', '--initial-branch', 'main');
  git('add', '-A');
  git('commit', '--quiet', '-m', 'team config');
  return repo;
}

async function openSource(page: Page) {
  await page.getByTestId('settings-button').click();
  await page.getByTestId('open-config-source').click();
  const dialog = page.getByTestId('team-config');
  await expect(dialog.getByTestId('cfg-source')).toBeVisible();
  return dialog;
}

test('starts without a team config folder, then reads one from git, read-only', async ({ page }) => {
  await page.goto('/');
  // plumb's own copy of the example config is in use: its Saved Queries show.
  await expect(page.getByTestId('saved-queries')).toContainText('Server errors by endpoint');

  const dialog = await openSource(page);
  await expect(dialog.getByTestId('cfg-source-kind')).toHaveText("plumb's own");
  await expect(dialog.getByTestId('cfg-source-apply')).toBeDisabled();

  await dialog.getByTestId('cfg-source-git').check();
  await dialog.getByTestId('cfg-source-url').fill(teamRepo());
  await dialog.getByTestId('cfg-source-branch').fill('main');
  await dialog.getByTestId('cfg-source-apply').click();
  await expect(dialog.getByTestId('cfg-source-kind')).toHaveText('Git repository (read-only)', { timeout: 15_000 });
  await expect(dialog.getByText('read-only', { exact: true })).toBeVisible();

  // The editors show the repository's values but cannot save them.
  await dialog.getByTestId('cfg-tab-settings').click();
  await expect(dialog.getByTestId('cfg-read-only')).toBeVisible();
  await expect(dialog.getByTestId('cfg-cap')).toHaveValue('333');
  await expect(dialog.getByTestId('cfg-cap')).toBeDisabled();
  await expect(dialog.getByTestId('cfg-save')).toHaveCount(0);
  await dialog.getByTestId('cfg-tab-file').click();
  await expect(dialog.getByTestId('cfg-file')).toHaveAttribute('readonly', '');
  await expect(dialog.getByTestId('cfg-file-save')).toHaveCount(0);

  // Pulling an unchanged repository keeps it in use.
  await dialog.getByTestId('cfg-tab-source').click();
  await dialog.getByTestId('cfg-source-pull').click();
  await expect(page.getByText(/Team config pulled: commit/)).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();

  // Saved Queries are added in the repository, not from plumb.
  await page.getByTestId('board').getByRole('button', { name: 'Write a query instead' }).click();
  await expect(page.getByRole('button', { name: 'Save as Saved Query…' })).toBeDisabled();

  // Back to plumb's own, which can be edited again.
  const again = await openSource(page);
  await again.getByTestId('cfg-source-managed').check();
  await again.getByTestId('cfg-source-apply').click();
  await expect(again.getByTestId('cfg-source-kind')).toHaveText("plumb's own", { timeout: 15_000 });
  await again.getByTestId('cfg-tab-settings').click();
  await expect(again.getByTestId('cfg-cap')).toHaveValue('200');
  await expect(again.getByTestId('cfg-cap')).toBeEnabled();
});

test('reports a repository it cannot clone and keeps the current config', async ({ page }) => {
  await page.goto('/');
  const dialog = await openSource(page);
  await dialog.getByTestId('cfg-source-git').check();
  await dialog.getByTestId('cfg-source-url').fill(join(tmpdir(), 'plumb-e2e-missing-repo'));
  await dialog.getByTestId('cfg-source-apply').click();
  await expect(dialog.getByTestId('cfg-source-error')).toContainText('git clone', { timeout: 15_000 });
  await expect(dialog.getByTestId('cfg-source-kind')).toHaveText("plumb's own");
});
