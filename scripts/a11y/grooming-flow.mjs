// Drives a grooming session in a real browser as two people at once: Bob (maintainer, the
// facilitator) and Carol (contributor, a voter). It checks that Carol's page is live, that
// presence and votes appear on the other page without a reload, that cards stay hidden until
// the reveal, and that accepting settles the ticket. Needs Chrome (set CHROME if it is not in a
// usual place). It leaves a scratch session behind and sets the points of one APP ticket.
//
//   make demo && make demo-seed && make demo-grooming-ui
//   GSD_URL=http://localhost:8080 node grooming-flow.mjs [screenshot-dir]
import puppeteer from "puppeteer-core";
import { existsSync } from "node:fs";

const BASE = process.env.GSD_URL ?? "http://localhost:8080";
const OUT = process.argv[2];
const CHROME = process.env.CHROME ?? [
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser",
].find(existsSync);
if (!CHROME) throw new Error("Chrome not found: set CHROME to its path");
const browser = await puppeteer.launch({ executablePath: CHROME, headless: true });
const shot = (page, name) => (OUT ? page.screenshot({ path: `${OUT}/${name}.png` }) : Promise.resolve());
const log = (m) => console.log("ok  ", m);
const must = (c, m) => { if (!c) { console.log("FAIL", m); process.exitCode = 1; throw new Error(m); } log(m); };

async function person(email) {
  const ctx = await browser.createBrowserContext();
  const page = await ctx.newPage();
  await page.setViewport({ width: 1300, height: 1000 });
  page.on("pageerror", (e) => console.log("PAGE ERROR", email, e.message));
  await page.goto(BASE + "/", { waitUntil: "networkidle0" });
  await page.type('input[type="email"]', email);
  await page.type('input[type="password"]', "demo-password");
  await page.click('button[type="submit"]');
  await page.waitForFunction(() => document.querySelector("h1")?.textContent === "Projects");
  return page;
}
const text = (page) => page.evaluate(() => document.body.innerText);
const waitText = (page, t, ms = 8000) => page.waitForFunction((x) => document.body.innerText.toLowerCase().includes(x.toLowerCase()), { timeout: ms }, t);

let bob, carol;
try {
bob = await person("bob@demo.test");
await bob.goto(BASE + "/p/APP/grooming", { waitUntil: "networkidle0" });
await bob.click("button::-p-text(New session)");
await bob.type('dialog input', "E2E grooming " + Date.now());
await bob.click("dialog button[type=submit]");
await waitText(bob, "Facilitator Bob");
must(true, "Bob created a session and landed on it");
const url = bob.url();
await shot(bob, "1-empty");

await bob.click("button::-p-text(Add tickets)");
await bob.waitForSelector("dialog input[type=checkbox]");
const boxes = await bob.$$("dialog input[type=checkbox]");
await boxes[0].click(); await boxes[1].click();
await shot(bob, "2-picker");
await bob.click("dialog button::-p-text(Add 2 tickets)");
await bob.waitForFunction(() => !document.querySelector("dialog[open]"));
await waitText(bob, "2 tickets");
await bob.click("button::-p-text(Start session)");
await waitText(bob, "No ticket is open for voting");
await bob.click("button::-p-text(for voting)");
await waitText(bob, "Voting on");
must(true, "Bob started the session and opened the first ticket");

carol = await person("carol@demo.test");
await carol.goto(url, { waitUntil: "domcontentloaded" });
await waitText(carol, "Live");
must(!(await text(carol)).includes("Reconnecting"), "Carol's page is live (SSE connected)");
await waitText(bob, "Carol Contributor");
must(true, "Bob sees Carol join (presence)");

await carol.click('button[aria-label="5 points"]');
await waitText(bob, "Voted");
must(!(await text(bob)).includes("Everyone agrees"), "Bob sees that Carol voted, without a reload");
const bobText = await text(bob);
must(!/Carol Contributor\s*5/.test(bobText), "Carol's card is hidden from Bob before the reveal");
await bob.click('button[aria-label="8 points"]');
await shot(carol, "3-carol-voting");
await bob.click("button::-p-text(Reveal votes)");
await waitText(carol, "Average", 8000);
const ct = await text(carol);
must(ct.includes("6.5"), "Carol sees the reveal and the average 6.5 on her own, live");
await shot(carol, "4-carol-revealed");
await waitText(bob, "Suggested");
await shot(bob, "5-bob-revealed");
await bob.click("button::-p-text(Accept)");
await waitText(bob, "1 estimated");
must(true, "Bob accepted; the session shows 1 estimated");
await waitText(carol, "Estimated");
must(true, "Carol's queue shows the ticket as estimated, live");
await shot(bob, "6-accepted");
} catch (e) {
  console.log("ERR", e.message);
  await shot(bob, "fail-bob"); await carol?.screenshot({ path: OUT + "/fail-carol.png" });
  console.log("BOB:", (await text(bob)).slice(0, 1500));
  console.log("CAROL:", carol ? (await text(carol)).slice(0, 1500) : "");
  process.exitCode = 1;
}
await browser.close();
console.log(process.exitCode ? "\nFAILED" : "\nThe grooming flow works end to end.");
