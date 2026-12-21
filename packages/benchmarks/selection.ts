import { actions } from "../explorer/grammar.ts";
import type { Action, Pair } from "../contracts/model.ts";

// A finite transaction, independent of the fixture names or expected result.
// The two input values may each be used once. Every pending response remains
// eligible, including between edits. Select only after the network drains.
export const selectionActions: typeof actions = (state, inputs, history) =>
  actions(state, inputs, history).filter(({ action }) => {
    if (action.kind === "release") return true;
    if (state.descendant)
      return action.kind === "key" && action.key === "Enter";
    if (action.kind === "fill")
      return !history.some(
        (step) =>
          step.kind === "fill" &&
          step.name === action.name &&
          step.role === action.role &&
          step.value === action.value,
      );
    return (
      state.pending.length === 0 &&
      ((action.kind === "key" && action.key === "ArrowDown") ||
        (action.kind === "click" && action.role === "option"))
    );
  });

// Independent benchmark oracle for address-v1, never consulted by search.
// For each first query there are four causal schedules. Each must terminate
// by both keyboard and pointer, even if the paired DOMs look identical.
const ids = new Map([
  ["de", "city-101"],
  ["del", "city-202"],
]);
export class SelectionCoverage {
  private readonly remaining = new Set<string>();
  baselineFailure = false;
  constructor() {
    for (const first of ids.keys()) {
      for (const second of ids.keys()) {
        if (first === second) continue;
        for (const schedule of [
          `${first} ${first}#1`,
          `${first} ${first}#1 ${second} ${second}#1`,
          `${first} ${second} ${first}#1 ${second}#1`,
          `${first} ${second} ${second}#1 ${first}#1`,
        ])
          for (const method of ["click", "ArrowDown Enter"])
            this.remaining.add(`${schedule} ${method}`);
      }
    }
  }

  observe(steps: Action[], pair: Pair) {
    const last = steps.at(-1);
    if (
      last?.kind !== "click" &&
      !(last?.kind === "key" && last.key === "Enter")
    )
      return;
    const query = steps.findLast((a) => a.kind === "fill")?.value;
    const state = pair.base.at(-1)?.state;
    const receipt = state?.selection;
    if (
      !query ||
      !receipt ||
      state?.count !== 1 ||
      receipt.id !== ids.get(query) ||
      receipt.status !== 200
    ) {
      this.baselineFailure = true;
      return;
    }
    const schedule = steps
      .map((a) => {
        switch (a.kind) {
          case "release":
            return a.id;
          case "fill":
            return a.value;
          case "key":
            return a.key;
          default:
            return a.kind;
        }
      })
      .join(" ");
    const peer = pair.candidate.at(-1)?.state;
    if (
      !state.pending.length &&
      peer?.count === 1 &&
      peer.pending.length === 0 &&
      peer.selection?.status === 200
    )
      this.remaining.delete(schedule);
  }

  get missing() {
    return this.remaining.size;
  }
}
