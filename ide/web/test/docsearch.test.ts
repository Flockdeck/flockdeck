// The docs site's search (cmd/docgen/assets/search.js), run on its own
// markup from the docs' layout in a page of its own: the keys, the results
// and what each result shows.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { Window } from "happy-dom";

const docgen = join(process.cwd(), "..", "..", "cmd", "docgen", "assets");
const script = readFileSync(join(docgen, "search.js"), "utf8");

/** The search box as the layout draws it, with the index at /search.json. */
function searchMarkup(): string {
  const layout = readFileSync(join(docgen, "layout.html.tmpl"), "utf8");
  const box = /<div class="search"[\s\S]*?<\/div>\s*<\/div>/.exec(layout);
  assert.ok(box, "the layout has no search box");
  return box[0].replace(/\{\{asset "search\.json"\}\}/, "/search.json");
}

const index = [
  { title: "Install", section: "Using Flockdeck", url: "/ide/install.html", text: "Run the install script, or download the archive for your system." },
  { title: "Pairing", section: "Using Flockdeck", url: "/ide/pairing.html", text: "Pair a phone or a laptop with your desktop." },
  { title: "Pairing", section: "Using Flockdeck", heading: "By email", url: "/ide/pairing.html#by-email", text: "Ask for a pairing link by email, then open it on the phone." },
  { title: "Phone", section: "Using Flockdeck", url: "/ide/phone.html", text: "The phone pairs once, then opens your desktop from the Home Screen." },
  { title: "Overview", section: "Self-hosting", url: "/self-hosting/overview.html", text: "The relay never sees your files." },
];

async function page() {
  const window = new Window({ url: "https://docs.example/ide/install.html" });
  const document = window.document as unknown as Document;
  document.body.innerHTML = `<header class="top">${searchMarkup()}</header><main><p>Text</p><textarea></textarea></main>`;
  const asked: string[] = [];
  const fetch = async (url: string) => (asked.push(url), { ok: true, status: 200, json: async () => index });
  new Function("document", "fetch", script)(document, fetch);
  const box = document.querySelector(".search") as HTMLElement;
  const input = box.querySelector("input")!;
  const panel = box.querySelector(".search-panel") as HTMLElement;
  const Keyboard = window.KeyboardEvent as unknown as typeof KeyboardEvent;
  const key = (target: EventTarget, k: string) => {
    const ev = new Keyboard("keydown", { key: k, bubbles: true, cancelable: true });
    target.dispatchEvent(ev);
    return ev;
  };
  const type = async (q: string) => {
    input.value = q;
    input.dispatchEvent(new (window.Event as unknown as typeof Event)("input"));
    await new Promise((r) => setTimeout(r, 0));
    await new Promise((r) => setTimeout(r, 0));
  };
  const options = () => [...box.querySelectorAll<HTMLElement>("[role=option]")];
  const selected = () => options().findIndex((o) => o.getAttribute("aria-selected") === "true");
  return { window, document, box, input, panel, key, type, options, selected, asked };
}

test("the docs search shows itself, and / goes to it except where text is being typed", async () => {
  const p = await page();
  assert.equal(p.box.hidden, false, "the script shows the box it can work");
  const slash = p.key(p.document.querySelector("p")!, "/");
  assert.equal(p.document.activeElement, p.input);
  assert.ok(slash.defaultPrevented, "the / is not typed into the box");
  p.input.blur();
  const area = p.document.querySelector("textarea")!;
  area.focus();
  const typed = p.key(area, "/");
  assert.equal(p.document.activeElement, area, "a / typed in a text box stays there");
  assert.ok(!typed.defaultPrevented);
});

test("the docs search lists matching parts with their page, section and a snippet, best first", async () => {
  const p = await page();
  await p.type("pairing email");
  assert.deepEqual(p.asked, ["/search.json"], "the index is fetched once, from the docs' own host");
  const first = p.options()[0];
  assert.equal(first.querySelector(".search-title")!.textContent, "Pairing › By email");
  assert.equal(first.querySelector(".search-where")!.textContent, "Using Flockdeck");
  assert.equal(first.querySelector("a")!.getAttribute("href"), "/ide/pairing.html#by-email");
  const marks = [...first.querySelectorAll(".search-snippet mark")].map((m) => m.textContent);
  assert.deepEqual(marks, ["pairing", "email"], "the terms are marked in the snippet");
  assert.equal(p.options().length, 1, "every term has to be in a result");
  assert.equal(p.input.getAttribute("aria-expanded"), "true");

  await p.type("phone");
  const titles = p.options().map((o) => o.querySelector(".search-title")!.textContent);
  assert.equal(titles[0], "Phone", "a term in the page's title ranks it first");
  assert.equal(titles.length, 3);

  await p.type("kubernetes");
  assert.equal(p.options().length, 0);
  assert.equal(p.box.querySelector<HTMLElement>(".search-none")!.hidden, false, "it says when nothing matches");
  assert.deepEqual(p.asked, ["/search.json"]);
});

test("the docs search moves through its results with the arrows, opens one with Enter and closes with Escape", async () => {
  const p = await page();
  p.input.focus();
  await p.type("phone");
  assert.equal(p.selected(), -1, "nothing is marked until an arrow is pressed");
  p.key(p.input, "ArrowDown");
  assert.equal(p.selected(), 0);
  assert.equal(p.input.getAttribute("aria-activedescendant"), p.options()[0].id);
  p.key(p.input, "ArrowDown");
  p.key(p.input, "ArrowDown");
  assert.equal(p.selected(), 2);
  p.key(p.input, "ArrowDown");
  assert.equal(p.selected(), 0, "down from the last goes round to the first");
  p.key(p.input, "ArrowUp");
  assert.equal(p.selected(), 2, "up from the first goes round to the last");

  const opened: string[] = [];
  p.document.addEventListener("click", (ev) => {
    const a = (ev.target as Element).closest("a");
    if (a) (opened.push(a.getAttribute("href")!), ev.preventDefault());
  });
  const enter = p.key(p.input, "Enter");
  assert.ok(enter.defaultPrevented);
  assert.deepEqual(opened, [p.options()[2].querySelector("a")!.getAttribute("href")], "Enter opens the marked result");

  await p.type("install");
  p.key(p.input, "Enter");
  assert.equal(opened[1], "/ide/install.html", "with none marked, Enter opens the first");

  p.key(p.input, "Escape");
  assert.equal(p.panel.hidden, true, "the first Escape closes the list");
  assert.equal(p.input.value, "install");
  assert.equal(p.input.getAttribute("aria-expanded"), "false");
  p.key(p.input, "Escape");
  assert.equal(p.input.value, "", "the second empties the box");
  p.key(p.input, "Escape");
  assert.notEqual(p.document.activeElement, p.input, "the third leaves it");
});

test("the docs search tries the index again after a failed fetch", async () => {
  const window = new Window({ url: "https://docs.example/" });
  window.document.body.innerHTML = searchMarkup();
  let tries = 0;
  const fetch = async () => (++tries === 1 ? { ok: false, status: 503, json: async () => [] } : { ok: true, status: 200, json: async () => index });
  new Function("document", "fetch", script)(window.document, fetch);
  const input = window.document.querySelector("input")!;
  const type = async (q: string) => {
    input.value = q;
    input.dispatchEvent(new window.Event("input"));
    await new Promise((r) => setTimeout(r, 0));
    await new Promise((r) => setTimeout(r, 0));
  };
  await type("relay");
  assert.equal(window.document.querySelectorAll("[role=option]").length, 0);
  await type("relay ");
  assert.equal(tries, 2);
  assert.equal(window.document.querySelectorAll("[role=option]").length, 1);
});
