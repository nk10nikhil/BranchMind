import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { z } from "zod";
import { api, reason, unwrap, type Schema } from "./client";
import "./progress.css";

type Progress = Schema["RunProgress"];
type Nodes = NonNullable<Progress["snapshot"]>["nodes"];

const count = z.int().nonnegative();
const progress = z.object({
  status: z.enum([
    "queued",
    "preparing",
    "exploring",
    "confirming",
    "finalizing",
    "completed",
    "cancel_requested",
    "cancelled",
    "timed_out",
    "failed",
    "superseded",
  ]),
  elapsedMs: count,
  remainingMs: count,
  activeWorkers: count,
  attempt: count,
  snapshot: z
    .object({
      transitions: count,
      pruned: count,
      nodes: z
        .array(
          z.object({
            from: z.int().min(-1),
            action: z.enum([
              "start",
              "fill",
              "focus",
              "clear",
              "click",
              "key",
              "release",
              "tick",
            ]),
            difference: z.boolean(),
          }),
        )
        .max(250)
        .refine((nodes) =>
          nodes.every(({ from, action }, id) =>
            id === 0
              ? from === -1 && action === "start"
              : from >= 0 && from < id && action !== "start",
          ),
        ),
    })
    .optional(),
});

// Assign one column per leaf and center ancestors over their children.
// Parent indices always precede children in the append-only snapshot.
function layout(nodes: Nodes) {
  const points = nodes.map((node, id) => ({
    ...node,
    id,
    x: 0,
    y: 0,
    children: [] as number[],
  }));
  for (const point of points) points[point.from]?.children.push(point.id);
  let columns = 0;
  let height = 0;
  function place(id: number, y: number): number {
    const point = points[id];
    if (!point) throw Error("Unknown state");
    point.y = y;
    height = Math.max(height, y + 26);
    const children = point.children.map((child) => place(child, y + 58));
    point.x = children.length
      ? (Math.min(...children) + Math.max(...children)) / 2
      : 26 + columns++ * 52;
    return point.x;
  }
  place(0, 26);
  return { points, height, width: columns * 52 };
}

function StateGraph({ nodes }: { nodes: Nodes }) {
  const [id, setId] = useState(0);
  const [table, setTable] = useState(false);
  const [query, setQuery] = useState("");
  const [offset, setOffset] = useState(0);
  const viewport = useRef<HTMLDivElement>(null);
  const { points, width, height } = layout(nodes);
  const selected = points[id] ?? points[0];
  const filtered = points.filter((point) =>
    `${point.id} ${point.action} ${point.difference ? "difference" : "matched"}`.includes(
      query.trim().toLowerCase(),
    ),
  );
  const limit = 10;
  const first = offset < filtered.length ? offset : 0;
  function focus(next: number) {
    if (!points[next]) return;
    setId(next);
    viewport.current
      ?.querySelector<HTMLButtonElement>(`[data-node="${next}"]`)
      ?.focus();
  }
  function move(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const node = points[index];
    if (!node) return;
    const next: Record<string, number> = {
      ArrowLeft: index - 1,
      ArrowRight: index + 1,
      ArrowUp: node.from,
      ArrowDown: node.children[0] ?? index,
      Home: 0,
      End: points.length - 1,
    };
    if (!Object.hasOwn(next, event.key)) return;
    event.preventDefault();
    focus(next[event.key] ?? index);
  }
  const focusX = selected?.x,
    focusY = selected?.y;
  useEffect(() => {
    const box = viewport.current;
    if (!box || focusX === undefined || focusY === undefined) return;
    const center = () => {
      box.scrollLeft = focusX - box.clientWidth / 2;
      box.scrollTop = focusY - box.clientHeight / 2;
    };
    const observer = new ResizeObserver(center);
    observer.observe(box);
    center();
    return () => observer.disconnect();
  }, [focusX, focusY]);
  if (!selected) return null;
  return (
    <>
      <div className="graph-viewport" ref={viewport}>
        <svg width={width} height={height} role="none">
          {points.map(({ x, y, from, id }) => {
            const parent = points[from];
            if (!parent) return null;
            const mid = (parent.y + y) / 2;
            return (
              <path
                key={id}
                d={`M${parent.x} ${parent.y} C${parent.x} ${mid},${x} ${mid},${x} ${y}`}
                fill="none"
              />
            );
          })}
          {points.map((node) => (
            <foreignObject
              key={node.id}
              width="48"
              height="48"
              x={node.x - 24}
              y={node.y - 24}
            >
              <button
                type="button"
                data-node={node.id}
                aria-describedby="graph-controls"
                className={node.difference ? "diff" : ""}
                tabIndex={selected.id === node.id ? 0 : -1}
                aria-label={`State ${node.id}, ${node.action}, ${node.difference ? "difference" : "matched"}`}
                aria-pressed={selected.id === node.id}
                onClick={() => focus(node.id)}
                onKeyDown={(event) => move(event, node.id)}
              >
                {node.id}
              </button>
            </foreignObject>
          ))}
        </svg>
      </div>
      <p role="status" className="node-description">
        {selected.from < 0 ? "Start" : `State ${selected.from}`} → State{" "}
        {selected.id} · {selected.action} ·{" "}
        {selected.difference ? "Difference" : "Matched"}
      </p>
      <p id="graph-controls">
        Left and right move through states. Up selects the parent. Down selects
        the first child. Squares mark differences.
      </p>
      <button
        type="button"
        aria-expanded={table}
        onClick={() => setTable(!table)}
      >
        {table ? "Hide state table" : "Search states"}
      </button>
      {table && (
        <div className="state-table">
          <label>
            Filter states
            <input
              type="search"
              placeholder="State, action or result"
              value={query}
              maxLength={64}
              onChange={(e) => {
                setQuery(e.target.value);
                setOffset(0);
              }}
            />
          </label>
          {!filtered.length ? (
            <p role="status">No matching states.</p>
          ) : (
            <>
              <table aria-label="Explored states">
                <thead>
                  <tr>
                    <th>State</th>
                    <th>From</th>
                    <th>Action</th>
                    <th>Result</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.slice(first, first + limit).map((node) => (
                    <tr key={node.id} aria-current={node.id === selected.id}>
                      <td>
                        <button
                          type="button"
                          onClick={() => focus(node.id)}
                          aria-label={`Inspect state ${node.id}`}
                        >
                          {node.id}
                        </button>
                      </td>
                      <td>{node.from < 0 ? "—" : node.from}</td>
                      <td>{node.action}</td>
                      <td>{node.difference ? "Difference" : "Matched"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div className="tools">
                <button
                  type="button"
                  disabled={!first}
                  onClick={() => setOffset(first - limit)}
                >
                  Previous states
                </button>
                <button
                  type="button"
                  disabled={first + limit >= filtered.length}
                  onClick={() => setOffset(first + limit)}
                >
                  Next states
                </button>
                <span role="status">
                  {first + 1}–{Math.min(first + limit, filtered.length)} of{" "}
                  {filtered.length}
                </span>
              </div>
            </>
          )}
        </div>
      )}
    </>
  );
}

export function Execution({
  id,
  header,
  status,
  active,
}: {
  id: string;
  header: { "X-Organization-ID": string };
  status: Progress["status"];
  active: (s: string) => boolean;
}) {
  const [value, setValue] = useState<Progress>();
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [expanded, setExpanded] = useState(false);
  const running = active(status);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number | undefined;
    async function fetchProgress() {
      try {
        const body = unwrap(
          await api.GET("/v1/runs/{id}/progress", {
            signal,
            params: { header, path: { id } },
          }),
        );
        if (signal.aborted) return;
        const result = progress.safeParse(body);
        if (!result.success || (!running && result.data.status !== status))
          throw Error("Execution data is inconsistent.");
        setValue(result.data);
        setError("");
        if (running && active(result.data.status))
          timer = window.setTimeout(fetchProgress, 1000);
      } catch (e) {
        if (!signal.aborted) {
          setValue(undefined);
          setError(reason(e));
        }
      }
    }
    void fetchProgress();
    return () => {
      controller.abort(new Error(`Progress request ${revision} superseded`));
      clearTimeout(timer);
    };
  }, [id, header, active, running, status, revision]);
  const snapshot = value?.snapshot;
  return (
    <section className="execution" aria-label="Execution progress">
      {error ? (
        <p role="alert">
          {error}{" "}
          <button
            type="button"
            onClick={() => {
              setError("");
              setRevision((n) => n + 1);
            }}
          >
            Retry progress
          </button>
        </p>
      ) : !value ? (
        <p role="status">Loading execution data…</p>
      ) : (
        <>
          <p>
            {value.status} · Attempt {value.attempt} · {value.activeWorkers}{" "}
            active {value.activeWorkers === 1 ? "worker" : "workers"} ·{" "}
            {(value.elapsedMs / 1000).toFixed(1)}s elapsed ·{" "}
            {(value.remainingMs / 1000).toFixed(1)}s remaining
          </p>
          {snapshot && (
            <p>
              {snapshot.nodes.length} states · {snapshot.transitions}{" "}
              transitions · {snapshot.pruned} pruned
            </p>
          )}
          {snapshot?.nodes.length ? (
            <>
              <button
                type="button"
                aria-expanded={expanded}
                onClick={() => setExpanded(!expanded)}
              >
                {expanded ? "Hide execution graph" : "Show execution graph"}
              </button>
              {expanded && (
                <StateGraph key={value.attempt} nodes={snapshot.nodes} />
              )}
            </>
          ) : (
            <p>
              {active(value.status)
                ? "Waiting for explored states…"
                : "No graph recorded for this run."}
            </p>
          )}
        </>
      )}
    </section>
  );
}
