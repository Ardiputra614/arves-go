// Opens the katalog example's ARVES Panel in real headless Chrome, on desktop
// and phone sizes, light and dark, and fails on JavaScript errors, blocked
// files (CSP), failed requests, sideways scrolling on phones, or controls that
// do nothing. Screenshots go to ./shots for the CI artifact.
import puppeteer from "puppeteer";
import { mkdirSync } from "node:fs";

// A few small JPEGs are also printed into the log, for reviewers who cannot
// download artifacts.
const printed = new Set(["desktop-light_admin_", "desktop-dark_admin_products", "desktop-light_admin_products_create", "phone-light_admin_products", "phone-dark_menu_open"]);
async function logShot(page, name) {
  if (!printed.has(name)) return;
  const b64 = await page.screenshot({ type: "jpeg", quality: 45, encoding: "base64" });
  console.log(`SHOT-BEGIN ${name}\n${b64}\nSHOT-END`);
}

const base = process.env.BASE_URL || "http://127.0.0.1:8099";
const pass = process.env.KATALOG_ADMIN_PASSWORD;
const pages = ["/admin/", "/admin/products", "/admin/products?q=kopi", "/admin/products/create", "/admin/categories", "/"];
const sizes = { desktop: { width: 1440, height: 900 }, phone: { width: 390, height: 844, isMobile: true, hasTouch: true } };
const problems = [];
const settle = () => new Promise((r) => setTimeout(r, 400)); // let slide animations finish, as a person would
mkdirSync("shots", { recursive: true });

const browser = await puppeteer.launch({ args: ["--no-sandbox"] });
for (const [sizeName, viewport] of Object.entries(sizes)) {
  for (const scheme of ["light", "dark"]) {
    const ctx = await browser.createBrowserContext(); // own cookies, like a fresh visitor
    const page = await ctx.newPage();
    await page.setViewport(viewport);
    await page.emulateMediaFeatures([{ name: "prefers-color-scheme", value: scheme }]);
    const tag = `${sizeName}-${scheme}`;
    page.on("console", (m) => { if (m.type() === "error") problems.push(`${tag} console: ${m.text()}`); });
    page.on("pageerror", (e) => problems.push(`${tag} js error: ${e.message}`));
    page.on("requestfailed", (r) => problems.push(`${tag} request failed: ${r.url()} ${r.failure()?.errorText}`));
    page.on("response", (r) => { if (r.status() >= 400 && !r.url().includes("favicon")) problems.push(`${tag} ${r.status()} ${r.url()}`); });

    await page.goto(base + "/login", { waitUntil: "networkidle0" });
    await page.type('input[name="email"]', "admin@katalog.test");
    await page.type('input[name="password"]', pass);
    await Promise.all([page.waitForNavigation({ waitUntil: "networkidle0" }), page.click("button")]);
    if (!page.url().includes("/admin")) problems.push(`${tag} login did not reach /admin: ${page.url()}`);

    for (const path of pages) {
      await page.goto(base + path, { waitUntil: "networkidle0" });
      const sideways = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      if (sideways > 1) problems.push(`${tag} ${path} scrolls sideways by ${sideways}px`);
      const dark = await page.evaluate(() => document.documentElement.classList.contains("dark"));
      if (path.startsWith("/admin") && dark !== (scheme === "dark")) problems.push(`${tag} ${path} theme does not follow the device`);
      const name = `${tag}${path.replace(/[^a-z0-9]+/gi, "_")}`;
      await page.screenshot({ path: `shots/${name}.png`, fullPage: true });
      await logShot(page, name);
    }

    // controls
    await page.goto(base + "/admin/products", { waitUntil: "networkidle0" });
    await page.keyboard.down("Control"); await page.keyboard.press("k"); await page.keyboard.up("Control");
    if (await page.$eval("#cmd", (el) => el.hidden)) problems.push(`${tag} Ctrl+K did not open the command palette`);
    await page.keyboard.press("Escape");
    if (sizeName === "desktop") {
      await page.click("#mini");
      await settle();
      if (!(await page.evaluate(() => document.body.classList.contains("mini")))) problems.push(`${tag} sidebar did not collapse`);
      await page.click("#mini");
      await settle();
    } else {
      await page.click("#menu");
      await settle();
      if (!(await page.evaluate(() => document.body.classList.contains("open")))) problems.push(`${tag} phone menu did not open`);
      await page.screenshot({ path: `shots/${tag}_menu_open.png` });
      await logShot(page, `${tag}_menu_open`);
      await page.mouse.click(viewport.width - 20, viewport.height / 2); // tap the dimmed area beside the menu
      if (await page.evaluate(() => document.body.classList.contains("open"))) problems.push(`${tag} tapping beside the menu did not close it`);
      await settle();
    }
    const before = await page.evaluate(() => document.documentElement.classList.contains("dark"));
    await page.click("#theme");
    const after = await page.evaluate(() => document.documentElement.classList.contains("dark"));
    if (before === after) problems.push(`${tag} theme button did nothing`);
    await ctx.close();
  }
}

// realtime: a visitor's page hears an admin's write through public/js/arves.js
{
  const vctx = await browser.createBrowserContext();
  const visitor = await vctx.newPage();
  visitor.on("pageerror", (e) => problems.push(`realtime js error: ${e.message}`));
  await visitor.goto(base + "/", { waitUntil: "networkidle0" });
  const heard = visitor.evaluate(() => new Promise((ok) => {
    const t = setTimeout(() => ok("nothing"), 8000);
    window.Arves.listen("categories", "created", () => { clearTimeout(t); ok("created"); });
  }));
  await settle(); // let the WebSocket open
  const actx = await browser.createBrowserContext();
  const admin = await actx.newPage();
  await admin.goto(base + "/login", { waitUntil: "networkidle0" });
  await admin.type('input[name="email"]', "admin@katalog.test");
  await admin.type('input[name="password"]', pass);
  await Promise.all([admin.waitForNavigation({ waitUntil: "networkidle0" }), admin.click("button")]);
  await admin.goto(base + "/admin/categories/create", { waitUntil: "networkidle0" });
  await admin.type('input[name="name"]', "Realtime");
  await admin.type('input[name="slug"]', "realtime-cek");
  await Promise.all([admin.waitForNavigation({ waitUntil: "networkidle0" }), admin.click("form button.btn:not(.ghost)")]);
  const got = await heard;
  if (got !== "created") problems.push(`realtime: visitor heard ${got} after the admin added a category`);
  else console.log("realtime: visitor's page heard the new category over WebSocket");
  await vctx.close();
  await actx.close();
}
await browser.close();
if (problems.length) {
  console.error(problems.join("\n"));
  process.exit(1);
}
console.log("panel looks fine in Chrome: desktop and phone, light and dark");
