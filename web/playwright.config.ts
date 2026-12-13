import { defineConfig, devices } from '@playwright/test';

const PORT = 7979;

// Runs the real binary (built with `make build`) in demo mode against a
// throwaway copy of the example team config and a throwaway personal DB.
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
  webServer: {
    command: `sh -c 'D=$(mktemp -d) && cp -R ../examples/team-config/. "$D" && exec ../bin/plumb serve --demo --no-open --port ${PORT} --config "$D" --db "$D/plumb.db"'`,
    url: `http://localhost:${PORT}/`,
    reuseExistingServer: false,
    timeout: 30_000,
  },
});
