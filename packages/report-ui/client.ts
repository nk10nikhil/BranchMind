import type { Report } from "../replay/analyze.ts";
import type { Action, Trace } from "../contracts/model.ts";
function el<T extends HTMLElement = HTMLElement>(id: string) {
  const node = document.getElementById(id);
  if (!node) throw Error("Unknown control");
  return node as T;
}
const {
  report: r,
  id,
  archive,
}: { report: Report; id: string; archive: string } = JSON.parse(
  new TextDecoder().decode(
    Uint8Array.from(
      atob(el<HTMLTemplateElement>("evidence").content.textContent ?? ""),
      (c) => c.charCodeAt(0),
    ),
  ),
);
function text(id: string, value: string) {
  el(id).textContent = value;
}
function item(tag: string, content: string, style = "") {
  const node = document.createElement(tag);
  node.textContent = content;
  node.className = style;
  return node;
}
function describe(action: Action | null) {
  if (!action) return "Initial load";
  switch (action.kind) {
    case "fill":
      return `Type “${action.value}”`;
    case "release":
      return `Deliver ${action.id}`;
    case "key":
      return action.key;
    case "tick":
      return `Wait ${action.ms} ms`;
    default:
      return `${action.kind} ${action.name}`;
  }
}
function row(label: string, content: string, style = "") {
  const line = item("div", "", "line");
  line.append(item("span", label, style), item("code", content));
  return line;
}
const f = r.finding;
let first = f?.diff.divergence ?? r.reviewDiff?.divergence ?? 0;
const confirmed = r.classification === "confirmed";
const flaky = r.classification === "flaky";
const replay =
  r.stats.reason === "replayed" || r.stats.reason === "signature-changed";
const finite = !replay && r.scope === "selection-v1";
const scope = replay
  ? "Saved steps only"
  : finite
    ? "Finite selection"
    : "General editing";
const expected = f?.diff.expected,
  actual = f?.diff.actual;
let pair = f?.minimal ?? r.review;
let index = Math.max(0, first);
let timer: number | undefined;
const button = (id: string) => el<HTMLButtonElement>(id);
const select = (id: string) => el<HTMLSelectElement>(id);
const replayCommand = `./branchmind replay ${id} --finding 1`;
text("project", r.project);
const passed = r.classification === "passed";
if (!confirmed) el("classification").className = passed ? "good" : "faint";
text(
  "classification",
  confirmed ? "◆ Confirmed regression" : passed ? "✓ Passed" : r.classification,
);
text(
  "confidence",
  confirmed
    ? `${f?.attempts.length} of 3 replays matched`
    : passed
      ? "Search complete"
      : `Stopped · ${r.stats.reason}`,
);
text(
  "outcome",
  flaky
    ? "Results varied across replays"
    : expected && actual
      ? `${actual.label} submitted instead of ${expected.label}`
      : `${finite ? scope : "Comparison"} ${r.classification}`,
);
text(
  "summary",
  confirmed
    ? `The earlier response arrived last. The suggestions diverged at step ${first}, and both submissions returned HTTP 200.`
    : flaky
      ? f?.failedRecheck
        ? "The final recheck differed from the retained trace. Compare it with the original sequence before drawing conclusions."
        : "The confirmation attempts did not reproduce a stable difference. Compare the individual sequences below."
      : finite
        ? "Only distinct queries and submissions after all responses settle are in scope. Repeated edits and early submissions are excluded."
        : "Inspect the explored states and remaining budget before making a merge decision.",
);
el("export").hidden = !archive;
if (archive)
  el<HTMLAnchorElement>("export").href =
    `data:application/zip;base64,${archive}`;
button("copy").hidden = !confirmed;
button("copy").onclick = async () => {
  try {
    await navigator.clipboard.writeText(replayCommand);
    text("copy", "Copied ✓");
    text("notice", "Replay command copied");
    setTimeout(() => text("copy", "Copy replay"), 2000);
  } catch {
    window.prompt("Copy this replay command", replayCommand);
  }
};
const theme = matchMedia("(prefers-color-scheme: dark)");
function applyTheme() {
  const value = select("theme").value;
  document.documentElement.dataset.theme =
    value === "system" ? (theme.matches ? "dark" : "light") : value;
}
select("theme").onchange = applyTheme;
theme.onchange = applyTheme;
applyTheme();
function side(id: "base" | "candidate", trace: Trace) {
  const frame = trace[index];
  if (!frame) return;
  const panel = el(id),
    base = id === "base",
    state = frame.state;
  const header = item("div", "", "row");
  header.append(
    item("div", base ? "●  Base" : "◆  Candidate", "side"),
    item("span", r.revisions[base ? 0 : 1]?.slice(0, 8) ?? "", "revision"),
  );
  const stage = item("div", "", "stage");
  const control = state.controls.find((x) => x.role === "combobox");
  const option = state.controls.find((x) => x.role === "option");
  const last = trace
    .slice(0, index + 1)
    .findLast(
      (x) => x.action?.kind === "fill" || x.action?.kind === "clear",
    )?.action;
  stage.append(
    item("strong", control?.name ?? "Input"),
    item("div", last?.kind === "fill" ? last.value : "Empty", "field"),
  );
  const changed = !base && index >= first && first >= 0;
  if (option)
    stage.append(
      item(
        "div",
        (option.selected === "true" ? "✓ " : "") + option.name,
        `option${changed ? " changed" : ""}`,
      ),
    );
  else if (state.selection)
    stage.append(
      item(
        "div",
        `Submitted · ${state.selection.label}`,
        `option ${changed ? "changed" : "good"}`,
      ),
    );
  else
    stage.append(
      item(
        "span",
        state.pending.length ? "Waiting for responses" : "No suggestions",
        "faint",
      ),
    );
  const info = item("div", "", "info");
  info.append(
    item(
      "span",
      state.selection ? "Submitted ID" : option ? "Suggestion ID" : "Pending",
      "faint",
    ),
    item(
      "code",
      state.selection?.id ??
        option?.entity ??
        (state.pending.join(", ") || "None"),
    ),
  );
  panel.replaceChildren(header, stage, info);
}
function paint() {
  if (!pair) return;
  const end = pair.base.length - 1;
  side("base", pair.base);
  side("candidate", pair.candidate);
  text("step", `Step ${index} / ${end}`);
  // Keep keyboard focus on the control that reached a boundary.
  button("prev").setAttribute("aria-disabled", String(index === 0));
  button("next").setAttribute("aria-disabled", String(index === end));
  const timeline = el("timeline");
  Array.from(timeline.children).forEach((b, i) => {
    b.setAttribute("aria-current", String(index === i));
  });
  const active = timeline.children[index];
  if (
    active instanceof HTMLElement &&
    timeline.scrollWidth > timeline.clientWidth
  )
    timeline.scrollLeft = active.offsetLeft - timeline.offsetLeft - 24;
  el("events").replaceChildren();
  for (const [i, frame] of pair.base.entries()) {
    if (i > index) break;
    for (const event of frame.events)
      el("events").append(
        row(
          `Step ${i}`,
          event.startsWith("submit") ? "Submitted on both sides" : event,
        ),
      );
  }
  if (!el("events").childElementCount)
    text("events", "No network activity yet.");
}
function pause() {
  window.clearTimeout(timer);
  timer = undefined;
  text("play", "Play");
}
function go(i: number) {
  if (!pair) return;
  pause();
  index = Math.max(0, Math.min(i, pair.base.length - 1));
  paint();
}
function play() {
  if (!pair) return;
  if (timer !== undefined) {
    pause();
    return;
  }
  if (index === pair.base.length - 1) go(0);
  text("play", "Pause");
  function tick() {
    if (!pair) return;
    index++;
    paint();
    if (index === pair.base.length - 1) pause();
    else schedule();
  }
  function schedule() {
    timer = window.setTimeout(tick, 1200 / Number(select("speed").value));
  }
  schedule();
}
function load() {
  if (!pair) return;
  const trace = pair;
  first = trace.base.findIndex(
    (frame, i) =>
      JSON.stringify(frame.state) !== JSON.stringify(trace.candidate[i]?.state),
  );
  button("jump").disabled = first < 0;
  const a = trace.base.at(-1)?.state.selection;
  const b = trace.candidate.at(-1)?.state.selection;
  const assertion = el("assertion");
  assertion.replaceChildren();
  if (a && b) {
    assertion.append(
      row(`Base · ${a.label}`, a.id, "good"),
      row(`Candidate · ${b.label}`, b.id, a.id === b.id ? "good" : "changed"),
      row("Rule", r.rule.id),
    );
  } else text("assertion", "No paired submission in this sequence.");
  const timeline = el("timeline");
  timeline.replaceChildren();
  pair.base.forEach((frame, i) => {
    const b = document.createElement("button");
    b.append(
      item("i", String(i).padStart(2, "0")),
      document.createTextNode(describe(frame.action)),
    );
    if (i === first) {
      b.className = "different";
      b.append(item("span", ", first divergence", "sr"));
    }
    b.onclick = () => go(i);
    timeline.append(b);
  });
  go(first);
}
function toggle(candidate: boolean) {
  el("base").parentElement?.classList.toggle("other", candidate);
  button("showBase").setAttribute("aria-pressed", String(!candidate));
  button("showCandidate").setAttribute("aria-pressed", String(candidate));
}
button("showBase").onclick = () => toggle(false);
button("showCandidate").onclick = () => toggle(true);
toggle(false);
button("prev").onclick = () => {
  if (index > 0) go(index - 1);
};
button("next").onclick = () => {
  if (pair && index < pair.base.length - 1) go(index + 1);
};
button("play").onclick = play;
button("jump").onclick = () => go(first);
const sequence = select("sequence");
if (f) {
  const traces = new Map([
    ["minimal", f.minimal],
    ["original", f.original],
  ]);
  function addTrace(
    key: string,
    label: string,
    trace: NonNullable<typeof pair>,
  ) {
    traces.set(key, trace);
    sequence.add(new Option(label, key));
  }
  for (const [i, trace] of f.attempts.entries())
    addTrace(`attempt-${i + 1}`, `Confirmation ${i + 1}`, trace);
  if (f.failedRecheck) addTrace("recheck", "Final recheck", f.failedRecheck);
  if (!confirmed) {
    sequence.value = "original";
    sequence.querySelector('option[value="minimal"]')?.remove();
    pair = f.original;
  }
  sequence.onchange = () => {
    pair = traces.get(sequence.value);
    load();
  };
} else sequence.hidden = true;
if (!pair) text("assertion", "No confirmed selection difference.");
// Clean and incomplete comparisons can have no trace. Keep run metadata
// reachable even when the entire replay toolbar is hidden.
if (!pair) el("copy").before(button("details"));
el("replay").hidden = !pair;
el("events").parentElement?.toggleAttribute("hidden", !pair);
load();
window.addEventListener("resize", () => {
  paint();
});
text(
  "graphStats",
  `${r.stats.states} paired states · ${r.transitions} total transitions`,
);
const nodes = r.stats.graph;
function graph() {
  const query = el<HTMLInputElement>("filter").value.toLowerCase();
  el("edges").replaceChildren();
  for (const [i, g] of nodes.entries()) {
    if (!describe(g.action).toLowerCase().includes(query)) continue;
    const tr = item("tr", "");
    for (const content of [
      String(i),
      String(g.from < 0 ? "—" : g.from),
      describe(g.action),
      g.difference ? "Yes" : "No",
    ])
      tr.append(item("td", content));
    el("edges").append(tr);
  }
}
el("filter").oninput = graph;
graph();
for (const [i, g] of nodes.entries()) {
  const label = `${g.from < 0 ? "Start" : g.from} → ${i}`;
  const b = document.createElement("button");
  b.textContent = label;
  b.className = g.difference ? "diff" : "";
  b.onclick = () => {
    for (const n of el("graph").children)
      n.setAttribute("aria-pressed", String(n === b));
    text(
      "node",
      `${label} · ${describe(g.action)} · ${g.difference ? "Difference" : "Matched"} · ${g.key.slice(0, 12)}`,
    );
  };
  el("graph").append(b);
}
el<HTMLButtonElement>("graph").querySelector("button")?.click();
text(
  "limitations",
  `Synthetic data · ${scope}. ${r.stats.remaining} queued paths and ${r.stats.untested} known response schedules remain untested. Screenshots and raw body capture were off.`,
);
for (const [term, value] of Object.entries({
  Run: id,
  Started: r.started,
  Chromium: r.browser,
  Seed: r.seed,
  Normalization: r.normalization,
  Dataset: r.dataset,
  Scope: scope,
  Base: r.revisions[0]?.slice(0, 40),
  Candidate: r.revisions[1]?.slice(0, 40),
  Search: `${r.stats.searchMs} ms`,
  Total: `${r.ms} ms`,
  "Stop reason": r.stats.reason,
  "State budget": r.budgets.states,
  "Transition budget": r.budgets.transitions,
  Pruned: r.stats.pruned,
  "Reduction probes": f?.reductions ?? 0,
  "Replay command": confirmed ? replayCommand : "Unavailable",
}))
  el("metadata").append(item("dt", term), item("dd", String(value)));
button("details").onclick = () => el<HTMLDialogElement>("drawer").showModal();
const palette = el<HTMLDialogElement>("palette");
button("commands").onclick = () => palette.showModal();
for (const [key, label] of [
  ["jump", "Jump to first divergence"],
  ["copy", "Copy replay command"],
  ["details", "Inspect run details"],
  ["export", "Export Playwright test"],
] as const) {
  if (el(key).hidden || (key === "jump" && !pair)) continue;
  const b = document.createElement("button");
  b.textContent = label;
  if (key === "jump")
    palette.addEventListener("beforetoggle", () => {
      b.disabled = button("jump").disabled;
    });
  b.onclick = () => {
    palette.close();
    el(key).click();
  };
  el("options").append(b);
}
document.addEventListener("keydown", (e) => {
  if (
    document.querySelector("dialog[open]") ||
    e.target instanceof HTMLSelectElement ||
    e.target instanceof HTMLInputElement
  )
    return;
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    palette.showModal();
  }
  if (
    !pair ||
    e.altKey ||
    e.ctrlKey ||
    e.metaKey ||
    e.shiftKey ||
    (e.key !== "ArrowLeft" && e.key !== "ArrowRight")
  )
    return;
  e.preventDefault();
  go(index + (e.key === "ArrowLeft" ? -1 : 1));
  const timeline = el("timeline");
  if (timeline.contains(document.activeElement))
    timeline.querySelector<HTMLButtonElement>('[aria-current="true"]')?.focus();
});
