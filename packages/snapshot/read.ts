import type { Page } from "playwright";
import type { State } from "../contracts/model.ts";

export async function snapshot(
  page: Page,
  pending: string[],
  clock: number,
  sink: string,
): Promise<State> {
  return page.evaluate(
    ({ pending, clock, sink }) => {
      const visible = (e: Element) =>
        e.getClientRects().length > 0 &&
        getComputedStyle(e).visibility === "visible";
      const name = (e: Element) =>
        (e.getAttribute("aria-label") ?? e.textContent ?? "")
          .trim()
          .slice(0, 120);
      const controls = Array.from(
        document.querySelectorAll(
          "button,input:not([type=password]),[role],dialog",
        ),
      )
        .filter((e) => !e.matches("input[type=password]") && visible(e))
        .slice(0, 100)
        .map((e) => ({
          name: name(e),
          role:
            e.getAttribute("role") ??
            (e.localName === "input" ? "textbox" : e.localName),
          expanded: e.getAttribute("aria-expanded"),
          selected: e.getAttribute("aria-selected"),
          checked: e.getAttribute("aria-checked"),
          disabled: e.matches(":disabled,[aria-disabled=true]"),
          valid: !e.matches(":invalid"),
          entity: e.getAttribute("data-entity"),
        }));
      const active = document.activeElement;
      const descendant = document.getElementById(
        active?.getAttribute("aria-activedescendant") ?? "",
      );
      const output = Array.from(document.querySelectorAll("output")).find(
        (o) => o.dataset.sink === sink,
      );
      if (!output) throw Error("Missing observable sink");
      return {
        route: location.pathname,
        active: active && active !== document.body ? name(active) : null,
        descendant: descendant ? name(descendant) : null,
        controls,
        pending,
        clock,
        selection: output.dataset.id
          ? {
              id: output.dataset.id,
              label: (output.textContent ?? "").slice(0, 120),
              status: Number(output.dataset.status),
            }
          : null,
        count: Number(document.documentElement.dataset.submitted ?? 0),
      };
    },
    { pending, clock, sink },
  );
}
