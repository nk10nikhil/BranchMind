import { createHash } from "node:crypto";
import type { Pair } from "../contracts/model.ts";
export function digest(value: unknown) {
  return createHash("sha256").update(JSON.stringify(value)).digest("hex");
}
export function compare(pair: Pair) {
  const { base, candidate } = pair;
  const divergence = base.findIndex(
    (f, i) => JSON.stringify(f.state) !== JSON.stringify(candidate[i]?.state),
  );
  const expected = base.at(-1)?.state.selection;
  const actual = candidate.at(-1)?.state.selection;
  return {
    divergence,
    expected,
    actual,
    signature:
      expected && actual && expected.id !== actual.id
        ? digest(["selection-v1", expected.id, actual.id])
        : null,
  };
}
