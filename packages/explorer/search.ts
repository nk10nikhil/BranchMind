import { isDeepStrictEqual } from "node:util";
import { normalizationVersion } from "../contracts/model.ts";
import type { Action, Pair } from "../contracts/model.ts";
import type { Config } from "../config/index.ts";
import { compare, digest } from "../diff/compare.ts";
import { actions } from "./grammar.ts";

export type Execute = (steps: Action[], signal?: AbortSignal) => Promise<Pair>;
type Edge = {
  steps: Action[];
  rank: number;
  tie: string;
  from: number;
  prefix?: string;
};
type Node = {
  from: number;
  action: Action | null;
  key: string;
  difference: boolean;
};
// Synchronous observers receive a view of the growing graph, not a copy.
export type Progress = {
  graph: readonly Readonly<Node>[];
  transitions: number;
  pruned: number;
};
type Options = {
  onProgress?: (progress: Progress) => void;
  prune?: boolean;
  breadthFirst?: boolean;
  grammar?: typeof actions;
  signal?: AbortSignal;
};

function verifyReplay({ base, candidate }: Pair, edge: Edge) {
  const last = edge.steps.at(-1) ?? null;
  for (const trace of [base, candidate]) {
    if (
      trace.length !== edge.steps.length + 1 ||
      !isDeepStrictEqual(trace.at(-1)?.action, last)
    )
      throw Error("Mismatched replay checkpoint");
  }
  // An earlier state or event can drift and then converge again. Match the
  // complete observed prefix before publishing, pruning or comparing the leaf.
  if (
    edge.prefix &&
    digest([base.slice(0, -1), candidate.slice(0, -1)]) !== edge.prefix
  )
    throw Error(
      edge.steps.length === 1
        ? "Contaminated initial state"
        : "Contaminated replay prefix",
    );
}
export async function search(run: Execute, c: Config, options: Options = {}) {
  const started = performance.now(),
    budget = c.budgets;
  const timeout = AbortSignal.timeout(budget.wallSeconds * 800);
  const signal = options.signal
    ? AbortSignal.any([timeout, options.signal])
    : timeout;
  const frontier: Edge[] = [{ steps: [], rank: 0, tie: "", from: -1 }];
  const seen = new Map<string, Map<string, number>>();
  const graph: Node[] = [];
  let transitions = 0,
    pruned = 0,
    untested = 0,
    depthStops = 0,
    bytes = 0;
  let review: Pair | undefined;
  function result(reason: string, found?: Pair) {
    return {
      reason,
      found,
      review,
      graph,
      states: graph.length,
      transitions,
      pruned,
      untested:
        untested +
        frontier.filter((e) => e.steps.at(-1)?.kind === "release").length,
      remaining: frontier.length,
      depthStops,
      searchMs: Math.round(performance.now() - started),
    };
  }
  while (frontier.length) {
    options.signal?.throwIfAborted();
    if (performance.now() - started >= budget.wallSeconds * 800)
      return result("deadline");
    if (graph.length >= budget.states) return result("states");
    frontier.sort(
      (a, b) =>
        b.rank - a.rank ||
        a.steps.length - b.steps.length ||
        a.tie.localeCompare(b.tie),
    );
    const next = frontier[0];
    if (!next) break;
    const { steps, from } = next;
    if (transitions + steps.length > Math.floor(budget.transitions * 0.8))
      return result("transitions");
    frontier.shift();
    transitions += steps.length;
    let pair: Pair;
    try {
      pair = await run(steps, signal);
    } catch (error) {
      options.signal?.throwIfAborted();
      if (timeout.aborted) return result("deadline");
      throw error;
    }
    options.signal?.throwIfAborted();
    if (
      timeout.aborted ||
      performance.now() - started >= budget.wallSeconds * 800
    )
      return result("deadline");
    verifyReplay(pair, next);
    const a = pair.base.at(-1)?.state,
      b = pair.candidate.at(-1)?.state;
    if (!a || !b) throw Error("Missing checkpoint");
    const diff = compare(pair);
    const canonical = JSON.stringify([
      normalizationVersion,
      a,
      b,
      steps.slice(-2),
      steps.findLast((x) => x.kind === "fill" || x.kind === "clear"),
    ]);
    const key = digest(canonical);
    if (options.prune !== false) {
      // Priority order may first reach a state via a long detour. A shorter
      // prefix can still explore new descendants within the depth limit.
      const bucket = seen.get(key) ?? new Map<string, number>();
      const shortest = bucket.get(canonical);
      if (shortest !== undefined && shortest <= steps.length) {
        pruned++;
        options.onProgress?.({ graph, transitions, pruned });
        continue;
      }
      bucket.set(canonical, steps.length);
      seen.set(key, bucket);
    }
    bytes += Buffer.byteLength(canonical);
    if (bytes > budget.evidenceMiB * 524288) return result("evidence");
    const parent =
      graph.push({
        from,
        action: steps.at(-1) ?? null,
        key,
        difference: diff.divergence >= 0,
      }) - 1;
    options.onProgress?.({ graph, transitions, pruned });
    if (diff.signature) return result("difference", pair);
    if (diff.divergence >= 0) review ??= pair;
    const generate = options.grammar ?? actions;
    const left = generate(a, c.inputs, steps),
      right = generate(b, c.inputs, steps);
    const common = new Set(right.map((x) => JSON.stringify(x.action)));
    if (
      left.length !== right.length ||
      left.some((x) => !common.has(JSON.stringify(x.action)))
    )
      review ??= pair;
    if (steps.length >= budget.depth) {
      if (left.length || right.length) depthStops++;
      continue;
    }
    const prefix = digest([pair.base, pair.candidate]);
    let releases = 0;
    for (const { action, weight } of left) {
      if (!common.has(JSON.stringify(action))) continue;
      if (action.kind === "release" && ++releases > budget.schedulesPerPrefix) {
        untested++;
        continue;
      }
      const path = [...steps, action];
      frontier.push({
        steps: path,
        prefix,
        from: parent,
        rank: options.breadthFirst
          ? -path.length
          : weight + (diff.divergence >= 0 ? 40 : 0),
        tie: digest([c.seed, path]),
      });
    }
  }
  return result(depthStops ? "depth" : untested ? "schedules" : "exhausted");
}
