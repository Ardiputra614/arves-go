// Opens the generated docs site in headless Chrome on desktop and phone,
// light and dark, and fails on JavaScript errors, missing files or sideways
// scrolling. Two small JPEGs go into the log for reviewers.
import puppeteer from "puppeteer";

const base = process.env.DOCS_URL || "http://127.0.0.1:8098";
const pages = ["/index.html", "/uji-layanan.html", "/cli-arves-tahap-3.html"];
const sizes = { desktop: { width: 1440, height: 900 }, phone: { width: 390, height: 844, isMobile: true, hasTouch: true } };
const printed = new Set(["desktop-light/uji-layanan.html", "phone-dark/index.html"]);
const problems = [];
const browser = await puppeteer.launch({ args: ["--no-sandbox"] });
for (const [sizeName, viewport] of Object.entries(sizes)) {
  for (const scheme of ["light", "dark"]) {
    const page = await browser.newPage();
    await page.setViewport(viewport);
    await page.emulateMediaFeatures([{ name: "prefers-color-scheme", value: scheme }]);
    const tag = `${sizeName}-${scheme}`;
    page.on("pageerror", (e) => problems.push(`${tag} js error: ${e.message}`));
    page.on("response", (r) => { if (r.status() >= 400 && !r.url().includes("favicon")) problems.push(`${tag} ${r.status()} ${r.url()}`); });
    for (const p of pages) {
      await page.goto(base + p, { waitUntil: "networkidle0" });
      const sideways = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
      if (sideways > 1) problems.push(`${tag} ${p} scrolls sideways by ${sideways}px`);
      if (printed.has(`${tag}${p}`)) {
        const b64 = await page.screenshot({ type: "jpeg", quality: 45, encoding: "base64" });
        console.log(`SHOT-BEGIN docs-${tag}${p.replace(/[^a-z]/g, "_")}\n${b64}\nSHOT-END`);
      }
    }
    await page.close();
  }
}
await browser.close();
if (problems.length) {
  console.error(problems.join("\n"));
  process.exit(1);
}
console.log("docs site looks fine in Chrome: desktop and phone, light and dark");
