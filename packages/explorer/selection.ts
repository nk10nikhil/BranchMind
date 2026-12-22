import { actions } from "./grammar.ts";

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
