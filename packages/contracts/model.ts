export const normalizationVersion = 2;
export type RecordValue = { query: string; id: string; label: string };
export type Dataset = {
  path: string;
  search: string;
  submit: string;
  sink: string;
  records: RecordValue[];
};
export type Target = {
  role: "combobox" | "textbox" | "button" | "option";
  name: string;
};
export type Action =
  | ({ kind: "fill"; value: string } & Target)
  | ({ kind: "focus" | "click" | "clear" } & Target)
  | {
      kind: "key";
      key:
        | "Tab"
        | "Shift+Tab"
        | "Enter"
        | "Space"
        | "ArrowDown"
        | "ArrowUp"
        | "Escape";
    }
  | { kind: "release"; id: string }
  | { kind: "tick"; ms: number };
export type Control = {
  role: string;
  name: string;
  expanded: string | null;
  selected: string | null;
  checked: string | null;
  disabled: boolean;
  valid: boolean;
  entity: string | null;
};
export type State = {
  route: string;
  active: string | null;
  descendant: string | null;
  controls: Control[];
  pending: string[];
  clock: number;
  selection: { id: string; label: string; status: number } | null;
  count: number;
};
export type Frame = { action: Action | null; state: State; events: string[] };
export type Trace = Frame[];
export type Pair = { base: Trace; candidate: Trace };
