import { defineConfig, devices } from '@playwright/test';

const PORT = 7979;
/** A second server started without --config: it chooses its team config in the UI. */
const UNPINNED_PORT = 7980; // e2e/configsource.spec.ts uses it

// Runs the real binary (built with `make build`) in demo mode against a
// throwaway copy of the example team config and a throwaway personal DB.
// The second server has no --config, so it starts on its own copy of the
// example config (next to its throwaway DB) and can switch sources.
export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  use: {
    baseURL: `http://localhost:${PORT}`,
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } } }],
  webServer: [
    {
      command: `sh -c 'D=$(mktemp -d) && cp -R ../examples/team-config/. "$D" && exec ../bin/plumb serve --demo --no-open --port ${PORT} --config "$D" --db "$D/plumb.db"'`,
      url: `http://localhost:${PORT}/`,
      reuseExistingServer: false,
      timeout: 30_000,
    },
    {
      command: `sh -c 'D=$(mktemp -d) && unset PLUMB_CONFIG && exec ../bin/plumb serve --demo --no-open --port ${UNPINNED_PORT} --db "$D/plumb.db"'`,
      url: `http://localhost:${UNPINNED_PORT}/`,
      reuseExistingServer: false,
      timeout: 30_000,
    },
  ],
});
