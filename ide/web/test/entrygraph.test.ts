// What the entry chunk carries is what src/main.tsx imports, statically, at any
// depth. A view's code is loaded with import() when it shows, so it is not.
// The entry is what every page runs first; these stay out of it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";

const src = join(process.cwd(), "src");

/** The modules start reaches by static imports, as paths under src. */
function reached(start: string): Set<string> {
  const seen = new Set<string>();
  const visit = (file: string) => {
    const name = relative(src, file).replaceAll("\\", "/");
    if (seen.has(name)) return;
    seen.add(name);
    const code = readFileSync(file, "utf8");
    // import ... from "./x.ts" and export ... from "./x.ts"; not import type, and not import().
    for (const m of code.matchAll(/^(?:import|export)\s+(?!type\b)[^;]*?\sfrom\s+"(\.[^"]+)"|^import\s+"(\.[^"]+\.tsx?)"/gm)) {
      const to = resolve(dirname(file), m[1] ?? m[2]!);
      if (/\.tsx?$/.test(to) && to.startsWith(src) && existsSync(to)) visit(to);
    }
  };
  visit(join(src, start));
  return seen;
}

test("the entry carries neither the controls as a whole, the views' small pieces, the device texts, the session texts, the scratch languages, what the controller does rarely, the views' own helpers, the full button, the tab's mark, nor the limits' view words", () => {
  const entry = reached("main.tsx");
  assert.ok(entry.has("app/controller.ts") && entry.has("app/lazy.tsx") && entry.has("trees/forecast.ts") && entry.has("controls/PlainButton.tsx"), "the walk reaches the entry's own modules");
  const kept = ["controls/index.ts", "controls/Rows.tsx", "controls/Field.tsx", "app/bits.tsx", "devices/model.ts", "sessions/model.ts", "sessions/row.ts", "scratch/languages.ts"];
  // The controller loads these when first used: git in every repository at
  // once, closing a project, following renames on disk, the clashes' words.
  const rare = ["changes/allrepos.ts", "changes/messages.ts", "projects/close.ts", "files/renames.ts", "trees/clashes.ts", "trees/clashnotice.ts"];
  // What only views use, from modules the entry takes one thing of: the file
  // operations, the remote encodings, links that leave the page, polling.
  const views = ["files/ops.ts", "net/remote/text.ts", "app/links.ts", "app/viewreads.ts"];
  // A view that did not load offers to try again with a plain button; the tab's
  // mark and title follow the sessions from just after the first paint.
  const later = ["controls/Button.tsx", "app/favicon.ts", "limits/words.ts"];
  for (const k of [...kept, ...rare, ...views, ...later]) assert.ok(!entry.has(k), `${k} is in the entry`);
});

// PhoneShell is loaded with import() once the page is a phone's: what it
// reaches statically is the phone's first load.
test("the phone's first load carries neither the views' small pieces, the device texts beyond its connection's, the session texts beyond its list's, the controls it does not show, the file operations, the usage texts, the notices until there is one, nor what only a refused token, a tapped push or a moved session needs", () => {
  const phone = reached("phone/app/PhoneShell.tsx");
  assert.ok(phone.has("phone/app/Offline.tsx") && phone.has("devices/trouble.ts") && phone.has("sessions/row.ts"), "the walk reaches the phone's own modules");
  assert.ok(phone.has("controls/Announce.tsx") && phone.has("controls/Banner.tsx"), "the walk reaches the controls the phone shows");
  // Through controls/index.ts every control comes, the toggles and rows among them.
  // The notices load when there is one: a state file moved aside, a release
  // to offer, a session on another provider.
  const notices = ["app/StateNoticeList.tsx", "whatsnew/Offer.tsx", "providers/ProviderName.tsx"];
  // The icons beside the logo, the focus helpers beside refocus, the new
  // address's field, what a push tap opens, the limit and the roles' reads.
  const rare = ["controls/Icon.tsx", "controls/opener.ts", "app/newAddress.tsx", "phone/app/tapTarget.ts", "limits/state.ts", "team/roles.ts", "app/load.ts"];
  for (const kept of ["app/bits.tsx", "devices/model.ts", "sessions/model.ts", "controls/index.ts", "controls/Rows.tsx", "controls/Surfaces.tsx", "controls/Toggle.tsx", "controls/Buttons.tsx", "devices/RemoteChip.tsx", "files/ops.ts", "usage/model.ts", ...notices, ...rare]) {
    assert.ok(!phone.has(kept), `${kept} is in the phone's first load`);
  }
});

test("the desktop window's first load carries neither the results views, the session's branch tab, the review, the settings beyond the shortcuts, the worktrees' texts, the search, the notices until there is one, the sign-in, nor the scratch files", () => {
  const desk = reached("app/Shell.tsx");
  assert.ok(desk.has("editor/lsp/LanguageStatus.tsx") && desk.has("sessions/SessionTab.tsx") && desk.has("review/title.ts"), "the walk reaches what the status bar and tabs show");
  assert.ok(desk.has("settings/keys.ts") && desk.has("trees/shared.ts"), "the walk reaches the shortcuts and the shared folders' count");
  const later = ["settings/model.ts", "trees/model.ts", "search/search.ts", "app/StateNoticeList.tsx", "whatsnew/Offer.tsx", "providers/ProviderName.tsx", "claude/SignIn.tsx", "scratch/Scratches.tsx"];
  for (const k of ["editor/lsp/Results.tsx", "sessions/SessionBranch.tsx", "review/BranchSummary.tsx", "review/model.ts", ...later]) assert.ok(!desk.has(k), `${k} is in the desktop window's first load`);
});
