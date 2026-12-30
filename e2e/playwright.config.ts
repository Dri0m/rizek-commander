const { defineConfig } = require('@playwright/test')
const fs = require('node:fs')
const path = require('node:path')

const repoRoot = path.resolve(__dirname, '..')
const localGoModCache = path.join(repoRoot, '.gomodcache')
const goModVersionMatch = fs
  .readFileSync(path.join(repoRoot, 'go.mod'), 'utf8')
  .match(/^go\s+(\S+)/m)
const defaultGoToolchain = goModVersionMatch
  ? `go${goModVersionMatch[1]}`
  : undefined
const startPath = path.join(repoRoot, '.e2e-work/basic')
const configPath = path.join(repoRoot, '.e2e-work/config')
// Thumbnail cache and temporary files for the tagged build. Kept apart from
// configPath because every test deletes configPath while the app is running
// (the tagged build then reloads preferences from disk).
const e2eStatePath = path.join(repoRoot, '.e2e-work/state')
const fakeNetworkMountPath = path.join(startPath, 'fake-network/Public')
const fakeSFTPRootPath = path.join(startPath, 'fake-sftp')
const fakeNetworkLocations = JSON.stringify([
  {
    Name: 'Test NAS Public',
    URL: 'smb://test-nas.local/Public',
    MountPath: fakeNetworkMountPath,
  },
])

module.exports = defineConfig({
  testDir: './tests',
  globalTeardown: './scripts/normalize-wailsjs.js',
  timeout: 30_000,
  expect: {
    timeout: 10_000,
  },
  reporter: [
    ['list'],
    [
      'html',
      { open: 'never', outputFolder: path.join(repoRoot, 'playwright-report') },
    ],
  ],
  // Tests share one sandboxed Wails fixture and mutate it throughout the run.
  // Spec filenames are numbered because they run in that order.
  workers: 1,
  use: {
    baseURL: 'http://localhost:34115',
    timezoneId: 'Europe/Prague',
    trace: 'retain-on-failure',
  },
  webServer: {
    command:
      'node e2e/scripts/prepare-fixture.mjs && ./.bin/wails dev -tags rizek_e2e -nocolour',
    cwd: repoRoot,
    env: {
      ...process.env,
      ...(process.env.GOTOOLCHAIN || !defaultGoToolchain
        ? {}
        : { GOTOOLCHAIN: defaultGoToolchain }),
      GOCACHE: process.env.GOCACHE || '/private/tmp/rizek-gocache',
      ...(!process.env.GOMODCACHE && fs.existsSync(localGoModCache)
        ? { GOMODCACHE: localGoModCache }
        : {}),
      RIZEK_FS_MODE: 'sandbox',
      RIZEK_FS_SANDBOX_ROOT: startPath,
      RIZEK_FAKE_NETWORK_LOCATIONS: fakeNetworkLocations,
      RIZEK_FAKE_SFTP_ROOT: fakeSFTPRootPath,
      RIZEK_CONFIG_DIR: configPath,
      RIZEK_E2E_STATE_DIR: e2eStatePath,
      RIZEK_E2E_ADAPTIVE_STORE_MEMORY_BYTES: '32768',
      RIZEK_E2E_ADAPTIVE_PROCESS_MEMORY_BYTES: '65536',
      RIZEK_E2E_DIRECTORY_ENTRY_THRESHOLD: '64',
      RIZEK_E2E_TRASH_FAIL_BASENAME: 'delete-trash-failure.txt',
      RIZEK_START_HIDDEN: '1',
      RIZEK_START_PATH: startPath,
    },
    url: 'http://localhost:34115',
    reuseExistingServer: false,
    gracefulShutdown: { signal: 'SIGINT', timeout: 5_000 },
    timeout: 120_000,
  },
})
