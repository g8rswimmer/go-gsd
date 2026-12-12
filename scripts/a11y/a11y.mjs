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
  ["Sprint board", "/p/WEB"], ["Planning", "/p/WEB/backlog"], ["Grooming sessions", "/p/WEB/grooming"], ["Retros", "/p/APP/retros"], ["Retros with history and trends", "/p/OPS/retros"], ["Retro settings", "/p/APP/settings/retros"],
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
    // A running grooming session with one vote cast, so its page shows the deck and the voting state.
    // It is left in place ("Accessibility audit" in WEB) and reused by later runs.
    const sessionPath = await page.evaluate(async () => {
      const call = (method, path, body) =>
        fetch("/api/v1" + path, { method, headers: { "Content-Type": "application/json" }, body: body ? JSON.stringify(body) : undefined });
      const list = (await (await call("GET", "/projects/WEB/grooming-sessions")).json()).items;
      let s = list.find((x) => x.name === "Accessibility audit");
      if (!s) {
        s = await (await call("POST", "/projects/WEB/grooming-sessions", { name: "Accessibility audit" })).json();
        const keys = (await (await call("GET", "/projects/WEB/tickets")).json()).items.slice(0, 2).map((t) => t.key);
        await call("POST", `/grooming-sessions/${s.id}/tickets`, { keys });
        await call("POST", `/grooming-sessions/${s.id}/start`);
        await call("POST", `/grooming-sessions/${s.id}/tickets/${keys[0]}/open`);
        await call("PUT", `/grooming-sessions/${s.id}/tickets/${keys[0]}/vote`, { points: 5 });
      }
      // The demo data's closed session (history, a second round, a skipped ticket), if it was seeded.
      const app = (await (await call("GET", "/projects/APP/grooming-sessions")).json()).items.find((x) => x.name === "Sprint 2 grooming");
      // A retro for the demo's closed Sprint 1, left in place like the grooming session above.
      let retro = null;
      const sprint1 = (await (await call("GET", "/projects/APP/sprints")).json()).items.find((x) => x.name === "Sprint 1");
      if (sprint1) {
        await call("POST", `/sprints/${sprint1.id}/retro`); // 409 if it already exists
        const r = await call("GET", `/sprints/${sprint1.id}/retro`);
        if (r.ok) {
          const id = (await r.json()).id;
          retro = `/p/APP/retros/${id}`;
          // A few cards and a pulse answer, so the Write and Discuss steps have something to show.
          if ((await (await call("GET", `/retros/${id}/board`)).json()).cards.length === 0) {
            for (const [column, body] of [["keep", "Pairing sessions helped"], ["keep", "Short stand-ups"], ["stop", "Too many status meetings"]]) {
              await call("POST", `/retros/${id}/cards`, { column, body });
            }
            await call("PUT", `/retros/${id}/pulse`, { score: 4 });
          }
          // An action, so the Actions step has a table to audit.
          if ((await (await call("GET", `/retros/${id}/actions`)).json()).items.length === 0) {
            const owner = (await (await call("GET", "/projects/APP/members")).json()).items[0].user.id;
            await call("POST", `/retros/${id}/actions`, { title: "Cut the status meetings to two a week", assignee_id: owner });
          }
        }
      }
      return { active: `/p/WEB/grooming/${s.id}`, closed: app ? `/p/APP/grooming/${app.id}` : null, retro };
    });
    const sessionPages = [["Grooming session", sessionPath.active], ...(sessionPath.closed ? [["Grooming session (closed)", sessionPath.closed]] : []), ...(sessionPath.retro ? [["Retro", sessionPath.retro]] : [])];
    for (const [name, path] of [...PAGES, ...sessionPages]) {
      // A grooming session or a retro holds a live stream open, so the network never goes idle.
      const live = path.includes("/grooming/") || /\/retros\/\d+/.test(path);
      await page.goto(BASE + path, { waitUntil: live ? "domcontentloaded" : "networkidle0" });
      if (live) await page.waitForFunction(() => !document.body.innerText.includes("Loading..."), { timeout: 10000 });
      await new Promise((r) => setTimeout(r, 400));
      await audit(page, `${scheme} ${device}: ${name}`);
      if (name === "Retro") {
        // Every step of the retro, before and after the reveal (the tabs not shown are hidden from the audit).
        const steps = async (when) => {
          for (const tab of ["Last actions", "Write", "Discuss", "Actions", "Sprint goal", "Close"]) {
            await page.click(`button[role=tab]::-p-text(${tab})`);
            await new Promise((r) => setTimeout(r, 300));
            await audit(page, `${scheme} ${device}: ${name}, ${tab}${when}`);
          }
        };
        await steps("");
        await page.evaluate(async (p) => {
          const id = p.split("/").pop();
          await fetch(`/api/v1/retros/${id}/reveal`, { method: "POST" }); // 400 once it is revealed
        }, path);
        await page.reload({ waitUntil: "domcontentloaded" });
        await page.waitForFunction(() => !document.body.innerText.includes("Loading..."), { timeout: 10000 });
        await steps(" (revealed)");
      }
    }
    await ctx.close();
  }
}
await browser.close();
console.log(violations ? `\n${violations} violation(s)` : "\nno violations");
process.exit(violations ? 1 : 0);
