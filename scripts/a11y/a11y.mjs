// Runs axe-core (WCAG 2.0/2.1 A and AA) over every page of a running demo, in the
// dark and the light theme, at desktop and phone width, and exits non-zero on any
// violation. Needs Chrome: set CHROME to its path if it is not in a usual place.
//
//   make demo && make demo-seed && make a11y
//   GSD_URL=http://localhost:8080 node a11y.mjs
import puppeteer from "puppeteer-core";
import { createRequire } from "node:module";
import { existsSync, readFileSync } from "node:fs";

const require = createRequire(import.meta.url);
const axeSource = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");
const BASE = process.env.GSD_URL ?? "http://localhost:8080";
const CHROME = process.env.CHROME ?? [
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser",
].find(existsSync);
if (!CHROME) throw new Error("Chrome not found: set CHROME to its path");

const PAGES = [
  ["Projects", "/"], ["Board", "/p/GSD"], ["Backlog", "/p/GSD/backlog"], ["Ticket list", "/p/GSD/tickets"],
  ["Project reports", "/p/GSD/reports"], ["All reports", "/reports"], ["Ticket", "/t/GSD-3"], ["Notifications", "/notifications"],
  ["Sprint board", "/p/WEB"], ["Planning", "/p/WEB/backlog"],
  ["Settings: access", "/p/GSD/settings/access"], ["Settings: workflow", "/p/GSD/settings/workflow"],
  ["Settings: board", "/p/GSD/settings/board"], ["Settings: components", "/p/GSD/settings/components"],
  ["Settings: templates", "/p/GSD/settings/templates"], ["Settings: integrations", "/p/GSD/settings/integrations"],
  ["People", "/people"], ["Account", "/account"],
];
const TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"];

const browser = await puppeteer.launch({ executablePath: CHROME, headless: true });
let violations = 0;

async function audit(page, label) {
  await page.evaluate(axeSource);
  const result = await page.evaluate((tags) => window.axe.run(document, { runOnly: { type: "tag", values: tags } }), TAGS);
  for (const v of result.violations) {
    violations += v.nodes.length;
    console.log(`FAIL ${label}: ${v.id} (${v.impact}) ${v.help}`);
    for (const n of v.nodes.slice(0, 4)) console.log(`       ${n.target.join(" ")}  ${n.failureSummary?.split("\n")[1] ?? ""}`);
  }
  if (result.violations.length === 0) console.log(`ok   ${label}`);
}

for (const scheme of ["dark", "light"]) {
  for (const [width, device] of [[1300, "desktop"], [400, "phone"]]) {
    const ctx = await browser.createBrowserContext();
    const page = await ctx.newPage();
    await page.setViewport({ width, height: 900 });
    await page.emulateMediaFeatures([{ name: "prefers-color-scheme", value: scheme }]);
    await page.goto(BASE + "/", { waitUntil: "networkidle0" });
    await audit(page, `${scheme} ${device}: Sign in`);
    await page.type('input[type="email"]', "admin@demo.test");
    await page.type('input[type="password"]', "demo-password");
    await page.click('button[type="submit"]');
    await page.waitForFunction(() => document.querySelector("h1")?.textContent === "Projects");
    for (const [name, path] of PAGES) {
      await page.goto(BASE + path, { waitUntil: "networkidle0" });
      await new Promise((r) => setTimeout(r, 400));
      await audit(page, `${scheme} ${device}: ${name}`);
    }
    await ctx.close();
  }
}
await browser.close();
console.log(violations ? `\n${violations} violation(s)` : "\nno violations");
process.exit(violations ? 1 : 0);
