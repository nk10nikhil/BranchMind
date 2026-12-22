import { EventEmitter, once } from "node:events";
import type { Browser, BrowserContext, Page, Route } from "playwright";
import type {
  Action,
  Dataset,
  Frame,
  RecordValue,
  Trace,
} from "../contracts/model.ts";
import { snapshot } from "../snapshot/read.ts";

export function local(origin: string) {
  if (
    !/^http:\/\/127\.0\.0\.1:[1-9]\d{0,4}$/.test(origin) ||
    new URL(origin).origin !== origin ||
    Number(new URL(origin).port) < 1024
  )
    throw Error("Expected loopback origin with explicit unprivileged port");
  return origin;
}
export async function fixtureDocument(
  origin: string,
  path: string,
  allowed: readonly string[],
  signal?: AbortSignal,
) {
  const timeout = AbortSignal.timeout(3000);
  const response = await fetch(local(origin) + path, {
    redirect: "error",
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
  });
  if (
    response.status !== 200 ||
    !response.body ||
    response.headers.has("content-encoding")
  ) {
    await response.body?.cancel();
    throw Error("Invalid fixture response");
  }
  const chunks: Uint8Array[] = [];
  let size = 0;
  for await (const chunk of response.body) {
    size += chunk.byteLength;
    if (size > 65536) throw Error("Oversized fixture response");
    chunks.push(chunk);
  }
  const body = Buffer.concat(chunks).toString("utf8");
  if (!allowed.includes(body))
    throw Error("Fixture identity changed or not approved");
  return body;
}
export const contextOptions = {
  locale: "en-US",
  timezoneId: "UTC",
  viewport: { width: 1280, height: 800 },
  serviceWorkers: "block" as const,
  acceptDownloads: false,
};
export class Session {
  page: Page;
  data: Dataset;
  origin: string;
  allowed: readonly string[];
  pending = new Map<string, { route: Route; item: RecordValue }>();
  occurrences = new Map<string, number>();
  events: string[] = [];
  starts = new EventEmitter();
  clock = 0;
  receipts: string[] = [];
  failed = false;
  unsupported?: "native dialog" | "download" | "popup";
  constructor(
    page: Page,
    origin: string,
    data: Dataset,
    allowed: readonly string[],
  ) {
    this.page = page;
    this.origin = local(origin);
    this.data = data;
    this.allowed = allowed;
  }
  async intercept(route: Route) {
    const request = route.request(),
      url = new URL(request.url());
    if (url.origin === this.origin) {
      if (
        request.isNavigationRequest() &&
        request.method() === "GET" &&
        request.url() === this.origin + this.data.path &&
        request.frame() === this.page.mainFrame()
      ) {
        const body = await fixtureDocument(
          this.origin,
          this.data.path,
          this.allowed,
        );
        await route.fulfill({
          status: 200,
          contentType: "text/html; charset=utf-8",
          body,
          headers: {
            "Content-Security-Policy":
              "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'",
          },
        });
        return;
      }
      const value = url.searchParams.get("q");
      const item = this.data.records.find((i) => i.query === value);
      if (
        request.method() === "GET" &&
        item &&
        url.pathname === this.data.search &&
        url.search === `?q=${encodeURIComponent(item.query)}`
      ) {
        const occurrence = (this.occurrences.get(item.query) ?? 0) + 1;
        this.occurrences.set(item.query, occurrence);
        const id = `${item.query}#${occurrence}`;
        this.pending.set(id, { route, item });
        this.events.push(`start ${id}`);
        this.starts.emit(id);
        return;
      }
      if (
        request.method() === "POST" &&
        request.url() === this.origin + this.data.submit
      ) {
        const record = this.data.records.find(
          (i) => request.postData() === JSON.stringify({ id: i.id }),
        );
        if (record) {
          this.receipts.push(record.id);
          this.events.push("receipt");

          await route.fulfill({ status: 200, json: { id: record.id } });
          return;
        }
      }
    }
    this.failed = true;
    await route.abort("blockedbyclient");
  }
  async open(context: BrowserContext) {
    const page = this.page;
    page.setDefaultTimeout(3000);
    page.on("dialog", (dialog) => {
      this.unsupported ??= "native dialog";
      void dialog.dismiss().catch(() => {
        this.failed = true;
      });
    });
    page.on("download", (download) => {
      this.unsupported ??= "download";
      void download.cancel().catch(() => {
        this.failed = true;
      });
    });
    page.on("popup", (popup) => {
      this.unsupported ??= "popup";
      void popup.close().catch(() => {
        this.failed = true;
      });
    });
    page.on("pageerror", () => {
      this.failed = true;
    });
    await context.route("**/*", (route) =>
      this.intercept(route).catch(async () => {
        this.failed = true;
        await route.abort();
      }),
    );
    await page.clock.install({ time: new Date("2025-01-01T00:00:00Z") });
    await page.clock.pauseAt(new Date("2025-01-01T00:00:01Z"));
    await page.goto(this.origin + this.data.path, {
      waitUntil: "domcontentloaded",
    });
    await page.locator('html[data-ready="1"]').waitFor({ state: "attached" });
    return this.frame(null);
  }
  async frame(action: Action | null): Promise<Frame> {
    const state = await snapshot(
      this.page,
      [...this.pending.keys()],
      this.clock,
      this.data.sink,
    );
    if (this.unsupported) throw Error(`Unsupported ${this.unsupported}`);
    if (
      this.failed ||
      (state.selection && state.selection.status !== 200) ||
      state.selection?.id !== this.receipts.at(-1) ||
      state.count !== this.receipts.length
    )
      throw Error("Fixture contract violation");
    if (state.selection && this.events.some((e) => e === "receipt"))
      this.events = this.events.map((e) =>
        e === "receipt"
          ? `submit ${state.selection?.id} HTTP ${state.selection?.status}`
          : e,
      );
    return { state, events: this.events.splice(0), action };
  }
  async step(a: Action) {
    const page = this.page;
    if (a.kind === "release") {
      const p = this.pending.get(a.id);
      if (!p) throw Error("Uncaused response");
      this.pending.delete(a.id);
      this.events.push(`deliver ${a.id}`);
      await p.route.fulfill({
        status: 200,
        json: [p.item],
        headers: { "x-bm-event": a.id },
      });
      await page.waitForFunction(
        (id) => document.documentElement.dataset.processed === id,
        a.id,
        { polling: "raf" },
      );
      this.events.push(`commit ${a.id}`);
    } else if (a.kind === "tick") {
      await page.clock.runFor(a.ms);
      this.clock += a.ms;
    } else {
      const before = this.receipts.length;
      const expectsSubmission =
        a.kind === "key" &&
        a.key === "Enter" &&
        (await page.evaluate(() =>
          document.activeElement?.hasAttribute("aria-activedescendant"),
        ));
      if (a.kind === "key") {
        await page.keyboard.press(a.key);
      } else {
        const locator = page.getByRole(a.role, { name: a.name, exact: true });
        if ((await locator.count()) !== 1)
          throw Error("Missing or ambiguous control");
        if (a.kind === "fill") {
          const expected = (this.occurrences.get(a.value) ?? 0) + 1;
          const signal = AbortSignal.timeout(3000);
          await Promise.all([
            once(this.starts, `${a.value}#${expected}`, { signal }),
            locator.fill(a.value),
          ]);
        } else await locator[a.kind]();
      }
      if (expectsSubmission || (a.kind === "click" && a.role === "option")) {
        await page.waitForFunction(
          (n) => Number(document.documentElement.dataset.submitted ?? 0) > n,
          before,
          { polling: "raf" },
        );
      }
    }
    return this.frame(a);
  }
}
export async function play(
  browser: Browser,
  origin: string,
  data: Dataset,
  allowed: readonly string[],
  steps: Action[],
  signal?: AbortSignal,
): Promise<Trace> {
  signal?.throwIfAborted();
  const context = await browser.newContext(contextOptions);
  let closing: Promise<void> | undefined;
  const stop = () => {
    closing ??= context.close();
  };
  signal?.addEventListener("abort", stop, { once: true });
  try {
    signal?.throwIfAborted();
    const session = new Session(await context.newPage(), origin, data, allowed);
    const frames = [await session.open(context)];
    for (const a of steps) {
      signal?.throwIfAborted();
      frames.push(await session.step(a));
    }
    return frames;
  } finally {
    signal?.removeEventListener("abort", stop);
    stop();
    await closing;
  }
}
