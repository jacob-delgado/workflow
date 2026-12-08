import { defineConfig, devices } from '@playwright/test'

const isCI = Boolean(process.env.CI)

// desktopChrome is the device every Chromium project runs. Where the Chromium
// build Playwright pins cannot be installed, as in a Claude Code cloud session,
// PLAYWRIGHT_CHROMIUM_EXECUTABLE names the Chromium to launch instead; unset,
// Playwright launches its own.
export const desktopChrome = {
  ...devices['Desktop Chrome'],
  launchOptions: { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE },
}

const hermeticURL = 'http://localhost:4173'
export const mockURL = 'http://localhost:4174'

// mockServer serves the VITE_MOCK build, which fills every section from the
// mockup's fixtures. It writes web/dist, not the embed directory the
// production build writes, so the two builds never overwrite each other and
// the binary never embeds a mockup. It builds and previews in a mode of its
// own, since Vite 8.4 refuses a second build or preview of a project in one
// mode while the first runs, and the hermetic server's run beside it.
export const mockServer = {
  command:
    'yarn vite build --mode mock --outDir dist --emptyOutDir && ' +
    'yarn vite preview --mode mock --outDir dist --port 4174 --strictPort',
  env: { VITE_MOCK: 'true' },
  url: mockURL,
  reuseExistingServer: !isCI,
  timeout: 120_000,
}

// engineTimeout is a spec's budget in Firefox and WebKit. A "reachable and
// clean" spec Tabs round the page and runs axe over it, and on a CI runner
// WebKit spends 20 to 30 seconds of Playwright's default 30 on one at 1440 px:
// such a spec timed out inside axe on a pull request that changed no web code.
// Chromium keeps the default.
const engineTimeout = 60_000

// engineProjects are an engine's two runs of every spec: on the production
// build, and on the populated one for the specs tagged @populated. Chromium's
// pair is the one below; Firefox and desktop Safari's WebKit, the other two
// engines of the browsers the page supports (browserslist in package.json),
// run the same specs, so what holds in one engine is held in all three.
function engineProjects(name: string, device: (typeof devices)[string]) {
  return [
    {
      name,
      grepInvert: /@populated/,
      timeout: engineTimeout,
      use: { ...device, baseURL: hermeticURL },
    },
    {
      name: `${name}-mock`,
      grep: /@populated/,
      timeout: engineTimeout,
      use: { ...device, baseURL: mockURL },
    },
  ]
}

// This e2e run has no backend. It serves two builds of the SPA with Vite
// preview, which proxies nothing: the production build, whose specs answer the
// API themselves (page.route) and otherwise see the shell and its empty
// states, every route a spec leaves alone refused by the test that
// e2e/support/fixtures.ts makes; and a VITE_MOCK build, which fills every
// section from the mockup's fixtures, so the axe scan and the screenshots see
// what a populated cockpit draws. A spec meant for the populated build carries
// the @populated tag, and runs only there. The specs under e2e/server drive
// writes against a running `workflow --web` instead, in a run of their own
// (playwright.server.config.ts), so this one leaves them out. It leaves out
// the spec under e2e/docs too, which writes the docs' screenshots in a run of
// its own (playwright.docs.config.ts).
export default defineConfig({
  testDir: 'e2e',
  testIgnore: ['server/**', 'docs/**'],
  fullyParallel: true,
  // Every core on CI, where nothing else runs beside the two preview servers,
  // and they only serve static files. Playwright's default, half the cores,
  // kept a four-core runner at two workers through the run's longest phase. A
  // developer's machine keeps the default.
  workers: isCI ? '100%' : undefined,
  forbidOnly: isCI,
  retries: 0,
  // list for the console; the HTML report (with retained traces) is uploaded as
  // a CI artifact on failure, so a red run is debuggable without a re-run; and
  // the JSON report is what CI counts for the pull request comment.
  reporter: isCI
    ? [['list'], ['html', { open: 'never' }], ['json', { outputFile: 'reports/e2e.json' }]]
    : 'list',
  use: {
    trace: 'retain-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      grepInvert: /@populated/,
      use: { ...desktopChrome, baseURL: hermeticURL },
    },
    {
      name: 'mock',
      grep: /@populated/,
      use: { ...desktopChrome, baseURL: mockURL },
    },
    ...engineProjects('firefox', devices['Desktop Firefox']),
    ...engineProjects('webkit', devices['Desktop Safari']),
  ],
  webServer: [
    {
      command: 'yarn build && yarn preview --port 4173 --strictPort',
      url: hermeticURL,
      reuseExistingServer: !isCI,
      timeout: 120_000,
    },
    mockServer,
  ],
})
