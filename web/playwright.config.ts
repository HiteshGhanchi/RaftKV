// Browser tests (docs/design/P2-browser.md, W12): Chromium only, against the
// built site served by raftlab-site. Build first: npm run build, the wasm
// engine into bin/wasm, then the pages; see docs/ROADMAP.md.
//
// PW_CHROMIUM may name a Chromium binary to use instead of Playwright's own
// download (handy when a matching build is already on the machine).
import { defineConfig, devices } from "@playwright/test";

const PORT = 8090;

export default defineConfig({
  testDir: "e2e",
  timeout: 120_000,
  fullyParallel: false,
  workers: 1, // the timing test must not share the CPU with other tests
  retries: 0,
  reporter: process.env["CI"] ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL: `http://localhost:${PORT}/`,
    trace: "retain-on-failure",
    ...devices["Desktop Chrome"],
    ...(process.env["PW_CHROMIUM"] ? { launchOptions: { executablePath: process.env["PW_CHROMIUM"] } } : {}),
  },
  webServer: {
    // PW_STATIC=1 serves site/ as it is (CI tests the artifact it deploys);
    // otherwise the site is rebuilt from web/dist and bin/wasm first.
    // Without PW_STATIC the build includes draft pages, so the Learn tests run.
    command: `go run ./cmd/raftlab-site -out site -serve :${PORT}${process.env["PW_STATIC"] ? " -static" : " -drafts"}`,
    cwd: "..",
    url: `http://localhost:${PORT}/index.html`,
    reuseExistingServer: !process.env["CI"],
    timeout: 120_000,
  },
});
