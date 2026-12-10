// Drives a sprint retrospective in a real browser as two people: Bob (maintainer, the
// facilitator) and Carol (contributor). It checks what each may see and do on the screens.
// Needs Chrome (set CHROME if it is not in a usual place). It removes the retro it starts.
//
//   make demo && make demo-seed && make demo-retro-ui
//   GSD_URL=http://localhost:8080 node retro-flow.mjs [screenshot-dir]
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
  page.on("dialog", (d) => d.accept()); // the delete confirmation
  await page.goto(BASE + "/", { waitUntil: "networkidle0" });
  await page.type('input[type="email"]', email);
  await page.type('input[type="password"]', "demo-password");
  await page.click('button[type="submit"]');
  await page.waitForFunction(() => document.querySelector("h1")?.textContent === "Projects");
  return page;
}
const text = (page) => page.evaluate(() => document.body.innerText);
const waitText = (page, t, ms = 8000) =>
  page.waitForFunction((x) => document.body.innerText.toLowerCase().includes(x.toLowerCase()), { timeout: ms }, t);

let bob, carol;
try {
  bob = await person("bob@demo.test");
  // Start from a clean slate: no retro on Sprint 1 left by an earlier run.
  await bob.goto(BASE + "/p/APP/retros", { waitUntil: "networkidle0" });
  while ((await bob.$$("tbody tr")).length > 0) {
    await bob.click("tbody tr a");
    await waitText(bob, "Delete retro");
    await bob.click("button::-p-text(Delete retro)");
    await waitText(bob, "Start a retro for");
  }

  await bob.goto(BASE + "/p/APP/retros", { waitUntil: "networkidle0" });
  must((await text(bob)).includes("No retrospectives yet"), "the Retros tab starts empty and offers Start retro");
  await shot(bob, "1-list-empty");
  await bob.select(".start-retro select", await bob.$eval(".start-retro option", (o) => o.value)); // the first candidate
  await bob.click("button::-p-text(Start retro)");
  await waitText(bob, "Facilitator Bob");
  must((await text(bob)).includes("Retro: "), "Bob started a retro and landed on it");
  must((await text(bob)).toLowerCase().includes("collecting"), "it is collecting, with Bob as facilitator");
  await shot(bob, "2-retro");
  const url = bob.url();

  // The Sprint data step opens first, with the numbers worked out for Sprint 1.
  await waitText(bob, "Say/do ratio");
  const data = await text(bob);
  must(data.includes("Not completed (2)") && data.includes("Completed (4)"), "the data step lists 4 completed and 2 not completed tickets");
  must(data.includes("New work that came in (1)"), "it shows the one ticket that came in late");
  must(/Sprint 2/.test(data), "the unfinished tickets say they went to Sprint 2");
  must(data.includes("Bottleneck"), "the time-in-lane table flags the bottleneck");
  must(await bob.$$eval("svg[role=img], svg[aria-label]", (n) => n.length) >= 3, "the charts are drawn");
  await shot(bob, "2b-data");
  await bob.click("button[role=tab]::-p-text(Sprint goal)");

  const radios = await bob.$$('input[name="goal"]');
  await radios[1].click(); // partly met
  await bob.type('form[aria-labelledby="goal-heading"] textarea', "Onboarding slipped to the next sprint");
  await bob.click("button::-p-text(Save goal check)");
  await waitText(bob, "Saved");
  must(true, "Bob recorded the sprint goal check");

  carol = await person("carol@demo.test");
  await carol.goto(url, { waitUntil: "networkidle0" });
  await waitText(carol, "Say/do ratio");
  must((await text(carol)).includes("Not completed (2)"), "Carol sees the same sprint data");
  await carol.click("button[role=tab]::-p-text(Sprint goal)");
  await waitText(carol, "Partly met");
  const ct = await text(carol);
  must(ct.includes("Onboarding slipped"), "Carol sees the goal check and its note");
  must(!ct.includes("Save goal check") && !ct.includes("Delete retro"), "Carol has no facilitator controls");
  // Write: each person's cards are hidden from the other until Bob reveals them.
  await bob.goto(url, { waitUntil: "networkidle0" });
  await bob.click("button[role=tab]::-p-text(Write)");
  await waitText(bob, "Nobody else can see your cards");
  await bob.type('textarea[placeholder="Add a card to Keep doing"]', "Pairing is great");
  await bob.click("button::-p-text(Add card)");
  await waitText(bob, "1 card written");
  must((await text(bob)).includes("Reveal cards"), "Bob, the facilitator, is offered Reveal cards");
  await shot(bob, "5-write-bob");

  await carol.goto(url, { waitUntil: "networkidle0" });
  await carol.click("button[role=tab]::-p-text(Write)");
  await waitText(carol, "Nobody else can see your cards");
  await carol.type('textarea[placeholder="Add a card to Stop doing"]', "Too many status meetings");
  await carol.click('section[aria-labelledby="heading-stop"] form button[type=submit]');
  await waitText(carol, "1 card written · 1 yours");
  const cw = await text(carol);
  must(cw.includes("Too many status meetings") && !cw.includes("Pairing is great"), "Carol sees her own card and not Bob's");
  must(cw.includes("1 card written · 0 yours"), "but sees that one card was written in Keep doing");
  must(!cw.includes("Reveal cards"), "Carol is not offered Reveal cards");
  const scores = await carol.$$('input[name="pulse"]');
  await scores[3].click(); // 4, Good
  await waitText(carol, "1 person answered");
  must((await text(carol)).includes("once 3 people have answered"), "the pulse shows no average with one answer");
  await shot(carol, "6-write-carol");

  // Reveal, then Discuss: everyone sees every card with its author, and spends dots.
  await bob.reload({ waitUntil: "networkidle0" });
  await bob.click("button[role=tab]::-p-text(Write)");
  await waitText(bob, "2 cards written so far");
  await bob.click("button::-p-text(Reveal cards)");
  await waitText(bob, "cards are revealed");
  await bob.click("button[role=tab]::-p-text(Discuss)");
  await waitText(bob, "dots left");
  const bd = await text(bob);
  must(bd.includes("Carol Contributor") && bd.includes("Too many status meetings"), "after the reveal Bob sees Carol's card with her name");
  must(bd.includes("You have 3 of 3 dots left"), "Bob has three dots");
  await bob.click('button[aria-label^="Add a dot to: Pairing"]');
  await waitText(bob, "You have 2 of 3 dots left");
  must(true, "Bob put a dot on a card");
  await shot(bob, "7-discuss-bob");

  await carol.reload({ waitUntil: "networkidle0" });
  await carol.click("button[role=tab]::-p-text(Discuss)");
  await waitText(carol, "dots left");
  const cd = await text(carol);
  must(cd.includes("Pairing is great") && cd.includes("Bob Maintainer"), "Carol now sees Bob's card with his name");
  must(!cd.includes("Merge into") && !cd.includes("Reveal cards"), "Carol has no facilitator controls on the cards");
  await carol.click('button[aria-label^="Add a dot to: Too many"]');
  await waitText(carol, "You have 2 of 3 dots left");
  await carol.click('button[aria-label^="Add a dot to: Too many"]');
  await carol.click('button[aria-label^="Add a dot to: Too many"]');
  await waitText(carol, "You have 0 of 3 dots left");
  must(await carol.$eval('button[aria-label^="Add a dot to: Pairing"]', (b) => b.disabled), "with no dots left the plus buttons are disabled");
  await shot(carol, "8-discuss-carol");

  await carol.goto(BASE + "/p/APP/retros", { waitUntil: "networkidle0" });
  must(!(await text(carol)).includes("Start retro"), "Carol is not offered Start retro");
  await shot(carol, "3-carol-list");

  await bob.goto(BASE + "/p/APP/settings/retros", { waitUntil: "networkidle0" });
  await bob.$eval('input[type="number"]', (el) => { el.value = ""; });
  await bob.type('input[type="number"]', "10");
  await bob.click("button::-p-text(Save)");
  await waitText(bob, "Saved");
  must(true, "Bob changed the action due days in Settings");
  await bob.reload({ waitUntil: "networkidle0" });
  must(await bob.$eval('input[type="number"]', (el) => el.value) === "10", "the setting stuck after a reload");
  await bob.$eval('input[type="number"]', (el) => { el.value = ""; });
  await bob.type('input[type="number"]', "14");
  await bob.click("button::-p-text(Save)");
  await waitText(bob, "Saved");
  await shot(bob, "4-settings");

  await bob.goto(url, { waitUntil: "networkidle0" });
  await bob.click("button::-p-text(Delete retro)");
  await waitText(bob, "Start a retro for");
  must(true, "Bob deleted the retro");
} catch (e) {
  console.log("ERR", e.message);
  if (bob) { await shot(bob, "fail-bob"); console.log("BOB:", (await text(bob)).slice(0, 1200)); }
  if (carol) { await shot(carol, "fail-carol"); }
  process.exitCode = 1;
}
await browser.close();
console.log(process.exitCode ? "\nFAILED" : "\nThe retro screens work end to end.");
