import type { Browser, BrowserContext, Route } from "playwright";
import type { Variant } from "../combobox/server.ts";
import type { Action, Pair, Trace } from "../../packages/contracts/model.ts";
import { actions } from "../../packages/explorer/grammar.ts";
import {
  Session,
  contextOptions,
} from "../../packages/scheduler-browser/session.ts";
import { fixture, type Family } from "./catalog.ts";

// The only documents are local literals. Matching requests terminate in
// Playwright. Other requests reach the existing synthetic sink or fail closed.
class ComponentSession extends Session {
  reconnect = false;
  override async intercept(route: Route) {
    const request = route.request();
    if (
      request.isNavigationRequest() &&
      request.method() === "GET" &&
      request.url() === this.origin + this.data.path &&
      request.frame() === this.page.mainFrame()
    ) {
      const document = this.allowed[0];
      if (!document) throw Error("Missing fixture");
      await route.fulfill({
        status: 200,
        contentType: "text/html; charset=utf-8",
        body: document,
        headers: {
          "Content-Security-Policy":
            "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; form-action 'none'; base-uri 'none'",
        },
      });
      return;
    }
    await super.intercept(route);
  }
  override async frame(action: Action | null) {
    if (this.reconnect) {
      if (!action) {
        await this.page.context().setOffline(true);
        await this.page
          .locator("html[data-online=false]")
          .waitFor({ state: "attached" });
      } else {
        await this.page
          .locator("html[data-queued='1']")
          .waitFor({ state: "attached" });
        await this.page.context().setOffline(false);
        await this.page
          .locator("html[data-online=true]")
          .waitFor({ state: "attached" });
      }
    }
    // The handler may finish before Chromium moves focus off a newly disabled
    // or hidden control. Observe the browser's actual focus after that move.
    // The same bounded barrier waits for any in-flight receipt acknowledgement.
    const settled = await this.page.waitForFunction(() => {
      const active = document.activeElement;
      return (
        !document.documentElement.hasAttribute("data-busy") &&
        !active?.matches(":disabled") &&
        !active?.closest("[hidden]")
      );
    });
    await settled.dispose();
    const frame = await super.frame(action);
    if (this.reconnect) frame.events.unshift(action ? "online" : "offline");
    return frame;
  }
}
export const clicks: typeof actions = (state, _inputs, history) =>
  actions(state, [], history).filter((x) => x.action.kind === "click");

async function replaySide(
  context: BrowserContext,
  family: Family,
  variant: Variant,
  steps: Action[],
  port: number,
): Promise<Trace> {
  const { data, html, reconnect } = fixture(family, variant);
  const session = new ComponentSession(
    await context.newPage(),
    `http://127.0.0.1:${port}`,
    data,
    [html],
  );
  session.reconnect = reconnect;
  const trace: Trace = [await session.open(context)];
  for (const step of steps) {
    const current = trace.at(-1);
    if (!current) throw Error("Missing observation");
    // Deleting a prerequisite during reduction can make an exact target
    // unreachable. Stop at the last real checkpoint, never substitute a control.
    if (
      !clicks(current.state, [], []).some(
        ({ action }) =>
          action.kind === "click" &&
          step.kind === "click" &&
          step.role === action.role &&
          step.name === action.name,
      )
    )
      break;
    trace.push(await session.step(step));
  }
  return trace;
}

export async function replayComponent(
  browser: Browser,
  family: Family,
  variant: Variant,
  steps: Action[],
  signal?: AbortSignal,
): Promise<Pair> {
  signal?.throwIfAborted();
  const base = await browser.newContext(contextOptions);
  try {
    const candidate = await browser.newContext(contextOptions);
    let closing: Promise<unknown> | undefined;
    const close = () => {
      closing ??= Promise.all([candidate.close(), base.close()]);
    };
    signal?.addEventListener("abort", close, { once: true });
    try {
      signal?.throwIfAborted();
      const outcomes = await Promise.allSettled([
        replaySide(base, family, "base", steps, 4301),
        replaySide(candidate, family, variant, steps, 4302),
      ] as const);
      signal?.throwIfAborted();
      const [a, b] = outcomes;
      if (a.status === "rejected") throw a.reason;
      if (b.status === "rejected") throw b.reason;
      return { base: a.value, candidate: b.value };
    } finally {
      signal?.removeEventListener("abort", close);
      close();
      await closing;
    }
  } finally {
    if (browser.contexts().includes(base)) await base.close();
  }
}
