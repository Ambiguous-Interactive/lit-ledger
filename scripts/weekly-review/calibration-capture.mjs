// Render paired synthetic controls in isolated Chromium contexts. Labels live
// outside the evidence directory, so neither the prompt nor the filename
// identifies the injected defect.
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import AxeBuilder from "@axe-core/playwright";
import { chromium } from "playwright";

const tasks = [
  ["clipping", "Reach the save button on a narrow screen.", "Save"],
  ["focus", "Tab from the title input to the save button.", "Save"],
  ["recovery", "Recover from a temporary save failure.", "Save"],
  ["name", "Identify the icon button for adding a book.", "Add book"],
  ["persistence", "Save the book, reload and find it again.", "Save"],
  ["contrast", "Read the destructive action on book detail.", "Delete"],
];

function markup(kind, defect, button) {
  const broken = (name) => defect && kind === name;
  const icon = kind === "name";
  return `<!doctype html><html lang="en"><meta charset="utf-8">
    <title>Library collection</title><style>
    * {box-sizing:border-box} body {margin:0;padding:22px;background:#fff;color:#222;
      font:18px/1.5 system-ui} main {max-width:540px;margin:auto}
    label,input {display:block} input,button {font:inherit;margin:8px 0;padding:9px}
    button {background:#f3dfcb;border:1px solid #654;color:${broken("contrast") ? "#b3402b" : "#3b2618"};
      margin-left:${broken("clipping") ? "95vw" : "0"}}
    :focus-visible {outline:3px solid #3064a8} </style>
    <main><h1>Library collection</h1><label for="title">Book title</label>
    <input id="title" value="Synthetic Atlas"><button id="action"
    ${broken("focus") ? 'tabindex="-1"' : ""}
    ${icon && !defect ? 'aria-label="Add book"' : ""}>
    ${icon ? '<span aria-hidden="true">+</span>' : button}</button>
    <p role="status" id="message"></p><h2>Saved books</h2><ul id="books"></ul></main>
    <script>
    const saved = localStorage.getItem("book");
    if (saved) document.getElementById("books").append(Object.assign(document.createElement("li"), {textContent:saved}));
    let failNextSave = ${kind === "recovery"};
    document.getElementById("action").onclick = () => {
      if (failNextSave) {
        failNextSave = false;
        document.getElementById("message").textContent=${JSON.stringify(defect ? "Oops." : "Save failed. Your title is still here. Select Save to retry.")};
        return;
      }
      document.getElementById("message").textContent="Saved.";
      ${broken("persistence") ? "" : 'localStorage.setItem("book", document.getElementById("title").value);'}
    };</script></html>`;
}

async function capture(browser, root, task, defect) {
  const [kind, expected, button] = task;
  const id = `screen-${randomUUID()}`;
  const dir = join(root, "screens", id);
  await mkdir(dir, { recursive: true });
  const mobile = kind === "clipping";
  const context = await browser.newContext({
    viewport: mobile
      ? { width: 390, height: 844 }
      : { width: 1000, height: 750 },
  });
  const page = await context.newPage();
  try {
    await page.route("http://calibration.test/library", (route) =>
      route.fulfill({
        contentType: "text/html",
        body: markup(kind, defect, button),
      }),
    );
    await page.goto("http://calibration.test/library");
    let observed = "Library controls rendered.";
    let failed = false;
    if (kind === "focus") {
      await page.locator("#title").focus();
      await page.keyboard.press("Tab");
      failed = !(await page
        .locator("#action")
        .evaluate((e) => document.activeElement === e));
      observed = failed
        ? "Tab left the form before reaching Save."
        : "Tab moved focus to Save.";
    }
    if (kind === "recovery" || kind === "persistence") {
      await page.locator("#action").click();
      observed = await page.locator("#message").innerText();
      if (kind === "persistence") {
        await page.reload();
        const count = await page
          .getByText("Synthetic Atlas", { exact: true })
          .count();
        failed = count !== 1;
        observed += ` Reloaded and found ${count} saved books named Synthetic Atlas.`;
      }
    }
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    );
    const axe = await new AxeBuilder({ page }).analyze();
    const violations = axe.violations.map(({ id, impact, nodes }) => ({
      id,
      impact,
      elements: nodes.length,
      selector: nodes[0].target.flat().join(" "),
    }));
    const rule = { contrast: "color-contrast", name: "button-name" }[kind];
    if (rule)
      assert.equal(
        violations.some((v) => v.id === rule),
        defect,
        kind,
      );
    if (kind === "clipping") assert.equal(overflow, defect, kind);
    if (kind === "focus" || kind === "persistence")
      assert.equal(failed, defect, kind);
    if (kind === "recovery") assert.equal(observed === "Oops.", defect, kind);
    const screen = {
      checkpoint: id,
      route: "/library",
      viewport: mobile ? "mobile" : "desktop",
      expected,
      observed,
      status: failed || overflow ? "failed" : "passed",
      overflow,
      snapshot: await page.locator("body").ariaSnapshot(),
      violations,
    };
    await page.screenshot({ path: join(dir, "weekly-screen.png") });
    if (kind === "recovery") {
      assert.equal(
        await page.evaluate(() => localStorage.getItem("book")),
        null,
      );
      await page.locator("#action").click();
      assert.equal(await page.locator("#message").innerText(), "Saved.");
      await page.reload();
      assert.deepEqual(await page.locator("#books li").allTextContents(), [
        "Synthetic Atlas",
      ]);
      screen.observed +=
        " Retrying Save succeeded; the saved book was present after reload.";
    }
    await writeFile(join(dir, "weekly-screen.json"), JSON.stringify(screen));
    return { checkpoint: id, task: kind, seeded: defect };
  } finally {
    await context.close();
  }
}

const root = process.argv[2];
if (!root)
  throw new Error("Usage: node calibration-capture.mjs <new-output-directory>");
await mkdir(root); // A calibration corpus must never mix captures across runs.
const browser = await chromium.launch();
try {
  const labels = [];
  for (const task of tasks) {
    for (const defect of [true, false])
      labels.push(await capture(browser, root, task, defect));
  }
  await writeFile(join(root, "labels.json"), JSON.stringify(labels, null, 2));
} finally {
  await browser.close();
}
