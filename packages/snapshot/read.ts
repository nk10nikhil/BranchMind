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
      // This semantic subset is for the pinned fixtures. Refuse an incomplete
      // projection instead of silently dropping unsupported interaction surfaces.
      if (document.querySelector("iframe,frame"))
        throw Error("Unsupported frame");
      if (document.querySelector("canvas")) throw Error("Unsupported canvas");
      if (document.querySelector('input[type="file"]'))
        throw Error("Unsupported file upload");
      const excluded = (e: Element) =>
        e.matches('input[type="password"],input[type="hidden"]') ||
        !!e.closest('[inert],[aria-hidden="true" i]');
      const visible = (e: Element): boolean => {
        if (excluded(e)) return false;
        // Native options in a collapsed select have no layout boxes.
        if (e instanceof HTMLOptionElement) {
          const select = e.closest("select");
          return !!select && !e.hidden && visible(select);
        }
        return (
          e.getClientRects().length > 0 &&
          getComputedStyle(e).visibility === "visible"
        );
      };
      const text = (e: Element) => {
        // Never fall back to editable contents or a control's current value.
        if (e.matches("input,textarea,select,[contenteditable]") || excluded(e))
          return "";
        const skip =
          'input,textarea,select,[contenteditable],[aria-hidden="true" i],script,style';
        if (!e.querySelector(skip)) return e.textContent ?? "";
        let label = "";
        const walker = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
        while (walker.nextNode()) {
          const node = walker.currentNode;
          if (!node.parentElement?.closest(skip))
            label += node.textContent ?? "";
        }
        return label;
      };
      const name = (e: Element) => {
        const ids =
          e.getAttribute("aria-labelledby")?.trim().split(/\s+/) ?? [];
        const references = ids
          .map((id) => document.getElementById(id))
          .map((el) => (el ? text(el) : ""))
          .join(" ")
          .trim();
        const labels =
          e instanceof HTMLInputElement ||
          e instanceof HTMLSelectElement ||
          e instanceof HTMLTextAreaElement ||
          e instanceof HTMLButtonElement
            ? Array.from(e.labels ?? [], text)
                .join(" ")
                .trim()
            : "";
        const value = (
          references ||
          e.getAttribute("aria-label")?.trim() ||
          labels ||
          text(e)
        )
          .trim()
          .replace(/\s+/g, " ");
        if (value.length > 120) throw Error("Unsupported control name length");
        return value;
      };
      const role = (e: Element) => {
        const explicit = e.getAttribute("role");
        if (explicit) return explicit;
        if (e instanceof HTMLSelectElement)
          return e.multiple || e.size > 1 ? "listbox" : "combobox";
        if (e instanceof HTMLTextAreaElement) return "textbox";
        if (e instanceof HTMLInputElement) {
          if (e.type === "checkbox" || e.type === "radio") return e.type;
          if (["button", "submit", "reset"].includes(e.type)) return "button";
          if (e.type === "number") return "spinbutton";
          if (e.type === "range") return "slider";
          if (e.type === "search") return "searchbox";
          return "textbox";
        }
        return e.localName;
      };
      const elements = Array.from(
        document.querySelectorAll(
          "button,input,textarea,select,option,[role],dialog",
        ),
      ).filter(visible);
      if (elements.length > 100) throw Error("Unsupported control limit");
      const controls = elements.map((e) => ({
        name: name(e),
        role: role(e),
        expanded: e.getAttribute("aria-expanded"),
        selected:
          e instanceof HTMLOptionElement
            ? String(e.selected)
            : e.getAttribute("aria-selected"),
        checked:
          e instanceof HTMLInputElement &&
          (e.type === "checkbox" || e.type === "radio")
            ? e.indeterminate && e.type === "checkbox"
              ? "mixed"
              : String(e.checked)
            : e.getAttribute("aria-checked"),
        disabled:
          e.matches(":disabled") || !!e.closest('[aria-disabled="true" i]'),
        valid: !e.matches(":invalid"),
        entity: e.getAttribute("data-entity"),
      }));
      const focused = document.activeElement;
      const active =
        focused && focused !== document.body && visible(focused)
          ? focused
          : null;
      const descendant = document.getElementById(
        active?.getAttribute("aria-activedescendant") ?? "",
      );
      const outputs = Array.from(document.querySelectorAll("output")).filter(
        (o) => o.dataset.sink === sink,
      );
      const output = outputs[0];
      if (!output || outputs.length !== 1)
        throw Error("Missing or ambiguous observable sink");
      return {
        route: location.pathname,
        active: active ? name(active) : null,
        descendant: descendant && visible(descendant) ? name(descendant) : null,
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
