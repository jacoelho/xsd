import { fileURLToPath } from "node:url";

import { defineConfig } from "@playwright/test";

const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
const siteURL = "http://127.0.0.1:8765/xsd/";

export default defineConfig({
  testDir: "./browser",
  fullyParallel: false,
  reporter: "line",
  timeout: 60_000,
  use: {
    baseURL: siteURL,
    trace: "retain-on-failure",
  },
  webServer: {
    command: "make web",
    cwd: repoRoot,
    reuseExistingServer: false,
    timeout: 120_000,
    url: siteURL,
  },
});
