// Takes the README screenshots of the dashboard with fake data: starts the
// frontend with the mocked runtime (vite.config.ts) and photographs each
// view with headless Chromium, light and dark, at the window's default
// size (900x600) and twice the pixels. Writes docs/screenshots/*.png.
//
// Run: task screenshots. The devcontainer has Chromium's libraries and the
// fonts of fonts.conf; the task fetches the browser.

import { mkdir } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { createServer } from "vite";

const out = fileURLToPath(new URL("../../docs/screenshots/", import.meta.url));
const sandbox = "reef/octopus";

// name, URL query, and what to click in the sidebar once loaded
const shots = [
  { name: "overview", query: `?sandbox=${sandbox}&tab=overview` },
  { name: "proposals", query: `?sandbox=${sandbox}&tab=proposals` },
  { name: "logs", query: `?sandbox=${sandbox}&tab=logs` },
  { name: "policy", query: `?sandbox=${sandbox}&tab=policy` },
  { name: "workspace", query: "", click: 'nav h2 .ws-name:text-is("reef")' },
  { name: "gateway", query: "", click: "button.gateway" },
];

const server = await createServer({
  configFile: fileURLToPath(new URL("vite.config.ts", import.meta.url)),
  logLevel: "warn",
});
await server.listen();
const base = server.resolvedUrls.local[0];
const browser = await chromium.launch({
  env: { ...process.env, FONTCONFIG_FILE: fileURLToPath(new URL("fonts.conf", import.meta.url)) },
});
await mkdir(out, { recursive: true });
try {
  for (const colorScheme of ["light", "dark"]) {
    const page = await browser.newPage({ viewport: { width: 900, height: 600 }, deviceScaleFactor: 2, colorScheme });
    page.on("pageerror", (err) => console.error(`page error: ${err.message}`));
    page.on("console", (msg) => msg.type() === "error" && console.error(`console: ${msg.text()}`));
    for (const shot of shots) {
      await page.goto(base + shot.query);
      await page.waitForSelector("nav button");
      if (shot.click) await page.click(shot.click);
      await page.waitForTimeout(400);
      const file = `${out}${shot.name}-${colorScheme}.png`;
      await page.screenshot({ path: file });
      console.log(file);
    }
    await page.close();
  }
} finally {
  await browser.close();
  await server.close();
}
