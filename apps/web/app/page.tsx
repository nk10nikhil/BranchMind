"use client";
import { useCallback, useMemo, useEffect, useRef, useState } from "react";
import {
  api,
  expiredSession,
  reason,
  unwrap,
  write,
  type Schema,
  type User,
} from "./client";
import { HistorySearch, historyFilters } from "./history";
import { Members } from "./members";
import { ProjectEditor } from "./project-editor";
import { Retention } from "./retention";
import { Review } from "./review";
import { verifiedDownload } from "./report";
type Workspace = {
  actor: string;
  org: Schema["Organization"];
  name: string;
  projects: Schema["Project"][];
  revisions: Schema["Revisions"];
};
const people = {
  alice: "Atlas · Owner",
  bob: "Boreal · Owner",
  erin: "Atlas · Engineer",
  vera: "Atlas · Viewer",
  ada: "Atlas · Admin",
  ruth: "Atlas · Reviewer",
};
function param(name: string) {
  return new URL(location.href).searchParams.get(name) ?? "";
}
function update(name: string, value: string) {
  const u = new URL(location.href);
  if (value) u.searchParams.set(name, value);
  else u.searchParams.delete(name);
  history.replaceState(null, "", u);
}
export default function Home() {
  const [workspace, setWorkspace] = useState<Workspace>();
  const [busy, setBusy] = useState(true);
  const [message, setMessage] = useState("");
  const [user, setUser] = useState<User>("alice");
  const [theme, setTheme] = useState("system");
  const open = useCallback(async (user?: User) => {
    setBusy(true);
    setMessage("");
    try {
      if (user)
        unwrap(
          await api.POST("/v1/local/session", {
            params: { header: write },
            body: { user },
          }),
        );
      const me = await api.GET("/v1/me");
      if (!user && me.response.status === 401) return;
      const { name, id: actor } = unwrap(me);
      const org = unwrap(await api.GET("/v1/organizations")).items[0];
      if (!org) throw Error("No organization membership.");
      const projects = unwrap(
        await api.GET("/v1/projects", {
          params: { header: { "X-Organization-ID": org.id } },
        }),
      ).items;
      const revisions = unwrap(await api.GET("/v1/revisions"));
      setWorkspace({ actor, org, name, projects, revisions });
    } catch (e) {
      setMessage(reason(e));
    } finally {
      setBusy(false);
    }
  }, []);
  useEffect(() => {
    void open();
  }, [open]);
  useEffect(() => {
    if (!workspace) return;
    const controller = new AbortController();
    const { signal } = controller;
    function expire() {
      controller.abort();
      history.replaceState(null, "", "/");
      setWorkspace(undefined);
      setMessage("Your session changed. Sign in again to restore access.");
    }
    async function recheck() {
      if (document.hidden || signal.aborted) return;
      try {
        const result = unwrap(await api.GET("/v1/me", { signal }));
        if (signal.aborted) return;
        if (result.id !== workspace?.actor) expire();
        else setMessage("");
      } catch {
        if (!signal.aborted)
          setMessage(
            "Cannot confirm the current session. Check your connection and return to this tab.",
          );
      }
    }
    window.addEventListener(expiredSession, expire, { signal });
    window.addEventListener("focus", recheck, { signal });
    document.addEventListener("visibilitychange", recheck, { signal });
    return () => controller.abort();
  }, [workspace]);
  async function logout() {
    setMessage("");
    try {
      const res = await api.DELETE("/v1/local/session", {
        params: { header: write },
      });
      if (!res.response.ok)
        throw Error("Sign out failed. Retry before leaving.");
      history.replaceState(null, "", "/");
      setWorkspace(undefined);
    } catch (e) {
      setMessage(reason(e));
    }
  }
  return (
    <div className="shell" data-theme={theme}>
      <header>
        <div className="bar">
          <strong className="brand">
            <svg width="29" height="29" viewBox="0 0 32 32" aria-hidden="true">
              <rect width="32" height="32" rx="8" fill="#5941D9" />
              <path
                d="M9 8v16m0-6c0-5 14-1 14-10"
                stroke="white"
                fill="none"
                strokeWidth="2.2"
                strokeLinecap="round"
              />
              <circle cx="23" cy="9" r="3" fill="white" />
              <circle cx="9" cy="8" r="3" fill="white" />
              <circle cx="9" cy="24" r="3" fill="white" />
            </svg>
            BranchMind
          </strong>
          <span className="local">Local sandbox</span>
          <div className="spacer" />
          <select
            aria-label="Theme"
            value={theme}
            onChange={(e) => setTheme(e.target.value)}
          >
            <option value="system">System</option>
            <option value="light">Light</option>
            <option value="dark">Dark</option>
          </select>
          {workspace && (
            <button type="button" onClick={logout}>
              Sign out
            </button>
          )}
        </div>
      </header>
      <main>
        {message && <p role="alert">{message}</p>}
        {busy ? (
          <p role="status">Checking local session…</p>
        ) : workspace ? (
          <Dashboard {...workspace} />
        ) : (
          <form
            className="login"
            onSubmit={(e) => {
              e.preventDefault();
              void open(user);
            }}
          >
            <span className="eyebrow">Synthetic workspace</span>
            <h1>Review a comparison</h1>
            <p>
              Run two local address forms in Chromium. See how a delayed
              response changes the submitted city.
            </p>
            <label>
              Test identity · initial role
              <select
                value={user}
                onChange={(e) => setUser(e.target.value as User)}
              >
                {Object.entries(people).map(([key, label]) => (
                  <option key={key} value={key}>
                    {key} · {label}
                  </option>
                ))}
              </select>
            </label>
            <button className="primary" type="submit">
              Open workspace →
            </button>
            <small>
              No external previews. Data resets when the local database closes.
            </small>
          </form>
        )}
      </main>
    </div>
  );
}
const active = (s: string) =>
  [
    "queued",
    "preparing",
    "exploring",
    "confirming",
    "finalizing",
    "cancel_requested",
  ].includes(s);
function Timeline({
  id,
  status,
  header,
}: {
  id: string;
  status: Schema["Run"]["status"];
  header: { "X-Organization-ID": string };
}) {
  const [events, setEvents] = useState<Schema["Event"][]>();
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const log = unwrap(
          await api.GET("/v1/runs/{id}/events", {
            signal,
            params: { path: { id }, header },
          }),
        );
        if (signal.aborted) return;
        if (typeof log === "string") throw Error("Expected JSON events");
        // Events may have advanced since the last active summary was read.
        if (log.items.at(-1)?.status === status) setEvents(log.items);
        else if (!active(status)) throw Error("The timeline is incomplete.");
      } catch (e) {
        if (!signal.aborted) setError(reason(e));
      }
    }
    void load();
    return () => controller.abort(new Error(`Timeline ${revision} superseded`));
  }, [header, id, status, revision]);
  if (error)
    return (
      <p role="alert">
        {error}{" "}
        <button
          type="button"
          onClick={() => {
            setError("");
            setRevision((n) => n + 1);
          }}
        >
          Retry timeline
        </button>
      </p>
    );
  if (!events)
    return (
      <p role="status" className="timeline-pending">
        Updating timeline…
      </p>
    );
  return (
    <ol>
      {events.map((e) => (
        <li key={e.seq}>{e.status}</li>
      ))}
    </ol>
  );
}
function Dashboard({
  actor,
  name,
  org,
  projects: initial,
  revisions,
}: Workspace) {
  const [projects, setProjects] = useState(initial);
  const [project, setProject] = useState(
    () => initial.find((p) => p.id === param("project")) ?? initial[0],
  );
  const [runs, setRuns] = useState<Schema["Run"][]>([]);
  const [usage, setUsage] = useState<Schema["Usage"]>();
  const [audit, setAudit] = useState<Schema["AuditEvent"][]>();
  const [current, setCurrent] = useState<Schema["Run"]>();
  const [selected, setSelected] = useState(param("run"));
  const evidence = org.role !== "viewer";
  const [filters, setFilters] = useState(() =>
    historyFilters(new URL(location.href).searchParams, evidence),
  );
  const searching = Object.values(filters).some(Boolean);
  const [cursor, setCursor] = useState("");
  const [next, setNext] = useState("");
  const [pending, setPending] = useState(true);
  const [error, setError] = useState("");
  const [posting, setPosting] = useState(false);
  const [revision, setRevision] = useState(0);
  const [modal, setModal] = useState<
    | "edit"
    | "members"
    | "project"
    | "run"
    | "commands"
    | "cancel"
    | "retry"
    | "replay"
  >();
  const box = useRef<HTMLDialogElement>(null);
  const key = useRef("");
  const replayID = useRef("");
  function linked(findingID?: string) {
    replayID.current = findingID ?? "";
    key.current = crypto.randomUUID();
    setModal(findingID ? "replay" : "retry");
  }
  const canManage = org.role === "owner" || org.role === "admin";
  const canRun = canManage || org.role === "engineer";
  const header = useMemo(() => ({ "X-Organization-ID": org.id }), [org.id]);
  const refresh = () => setRevision((n) => n + 1);
  function pick(id: string) {
    if (id && project) update("project", project.id);
    if (selected === id) {
      refresh();
      return;
    }
    setSelected(id);
    update("run", id);
    setCurrent(undefined);
  }
  function choose(p: Schema["Project"]) {
    setProject(p);
    update("project", p.id);
    pick("");
    setCursor("");
    setRuns([]);
    setPending(true);
  }
  useEffect(() => {
    if (modal) box.current?.showModal();
    else box.current?.close();
  }, [modal]);
  useEffect(() => {
    function shortcut(e: KeyboardEvent) {
      if (
        (e.metaKey || e.ctrlKey) &&
        e.key.toLowerCase() === "k" &&
        !box.current?.open
      ) {
        e.preventDefault();
        setModal("commands");
      }
    }
    document.addEventListener("keydown", shortcut);
    return () => document.removeEventListener("keydown", shortcut);
  }, []);
  useEffect(() => {
    if (!project) return;
    const id = project.id;
    const refreshController = new AbortController();
    let done = false,
      timer: number | undefined;
    async function reload() {
      try {
        const [page, ledger] = await Promise.all([
          api.GET("/v1/projects/{id}/runs", {
            signal: refreshController.signal,
            params: {
              header,
              path: { id },
              query: { ...filters, limit: 15, cursor: cursor || undefined },
            },
          }),
          api.GET("/v1/organizations/{id}/usage", {
            signal: refreshController.signal,
            params: { header, path: { id: org.id } },
          }),
        ]);
        const { items, nextCursor } = unwrap(page);
        const consumption = unwrap(ledger);
        if (done) return;
        setRuns(items);
        setNext(nextCursor ?? "");
        setUsage(consumption);
        let run = items.find((r) => r.id === selected);
        if (selected) {
          const requested = param("project");
          if (
            (requested && requested !== id) ||
            !/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/.test(selected)
          )
            throw Error("This run is unavailable in this project.");
          // Shared links can outlive the first page of a project's history.
          run ??= unwrap(
            await api.GET("/v1/runs/{id}", {
              signal: refreshController.signal,
              params: { path: { id: selected }, header },
            }),
          );
          if (done) return;
          if (run.id !== selected || run.projectId !== id)
            throw Error("This run is unavailable in this project.");
        }
        setCurrent(run);
        setError("");
        if ((run && active(run.status)) || items.some((r) => active(r.status)))
          timer = window.setTimeout(reload, 1250);
      } catch (e) {
        if (!done) {
          setCurrent(undefined);
          setError(reason(e));
        }
      } finally {
        if (!done) setPending(false);
      }
    }
    void reload();
    return () => {
      done = true;
      refreshController.abort(new Error(`Refresh ${revision} superseded`));
      clearTimeout(timer);
    };
  }, [project, selected, cursor, revision, org.id, header, filters]);
  async function perform(fn: () => Promise<void>) {
    if (posting) return;
    setPosting(true);
    setError("");
    try {
      await fn();
      setModal(undefined);
    } catch (e) {
      setError(reason(e));
    } finally {
      setPosting(false);
    }
  }
  async function submit(data: FormData) {
    if (modal === "project") {
      const p = unwrap(
        await api.POST("/v1/projects", {
          params: { header: { ...header, ...write } },
          body: {
            name: String(data.get("name")),
            slug: String(data.get("slug")),
          },
        }),
      );
      setProjects([...projects, p]);
      choose(p);
    } else if (modal === "run" && project) {
      const receipt = unwrap(
        await api.POST("/v1/projects/{id}/runs", {
          params: {
            header: { ...header, ...write, "Idempotency-Key": key.current },
            path: { id: project.id },
          },
          body: {
            ...revisions,
            seed: Number(data.get("seed")),
            budget: Number(data.get("budget")),
          },
        }),
      );
      setCursor("");
      pick(receipt.id);
      refresh();
    } else if (modal === "retry" || modal === "replay") {
      const params = {
        header: { ...header, ...write, "Idempotency-Key": key.current },
        path: { id: modal === "retry" ? selected : replayID.current },
      };
      const receipt = unwrap(
        modal === "retry"
          ? await api.POST("/v1/runs/{id}/retry", { params })
          : await api.POST("/v1/findings/{id}/replay", { params }),
      );
      setCursor("");
      pick(receipt.id);
      refresh();
    } else if (modal === "cancel") {
      unwrap(
        await api.POST("/v1/runs/{id}/cancel", {
          params: { header: { ...header, ...write }, path: { id: selected } },
        }),
      );
      refresh();
    }
  }
  function newRun() {
    key.current = crypto.randomUUID();
    setModal("run");
  }
  const controls = (
    <>
      {canRun && project && (
        <button type="button" className="primary" onClick={newRun}>
          + New comparison
        </button>
      )}
      {canManage && (
        <button
          type="button"
          onClick={() => {
            setError("");
            setModal("members");
          }}
        >
          Team access
        </button>
      )}
      {canManage && (
        <button type="button" onClick={() => setModal("project")}>
          Add project
        </button>
      )}
    </>
  );
  return (
    <>
      <div className="top">
        <div>
          <span className="eyebrow">
            {org.name} / {name} · {org.role}
          </span>
          <h1>Comparisons</h1>
        </div>
        <div className="tools">
          {controls}
          <button type="button" onClick={() => setModal("commands")}>
            Commands
          </button>
        </div>
      </div>
      <div className="intro">
        <div>
          <h2>{project?.name ?? "Create a project"}</h2>
          <p>Chromium · Paired response order · Synthetic data</p>
        </div>
        <div className="revs">
          {canManage && project && (
            <button
              type="button"
              onClick={() => {
                setError("");
                setModal("edit");
              }}
            >
              Edit project
            </button>
          )}
          <code>Base {revisions.baseSha.slice(0, 8)}</code>
          <span>→</span>
          <code>Candidate {revisions.headSha.slice(0, 8)}</code>
        </div>
      </div>
      {error && !modal && (
        <p role="alert">
          {error}{" "}
          <button type="button" onClick={refresh}>
            Retry
          </button>
          {selected && !current && (
            <button type="button" onClick={() => pick("")}>
              Clear selection
            </button>
          )}
        </p>
      )}
      <div className="tools filters">
        <select
          aria-label="Project"
          value={project?.id ?? ""}
          onChange={(e) => {
            const p = projects.find((x) => x.id === e.target.value);
            if (p) choose(p);
          }}
        >
          {projects.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
        <HistorySearch
          filters={filters}
          evidence={evidence}
          apply={(value) => {
            setPending(true);
            setCursor("");
            setNext("");
            setFilters(value);
            pick("");
          }}
        />
        <button type="button" onClick={refresh}>
          Refresh
        </button>
      </div>
      {usage && (
        <p className="usage">
          Organization budget · {usage.used.toLocaleString()}s used ·{" "}
          {usage.reserved}s reserved · {usage.maxUnits.toLocaleString()}s total
        </p>
      )}
      <section className="history" aria-label="Run history">
        {pending ? (
          <p role="status">Loading comparisons…</p>
        ) : !runs.length ? (
          <div className="empty">
            <h2>
              {searching ? "No matching comparisons" : "No comparisons yet"}
            </h2>
            <p>
              {searching
                ? "Clear filters or change your search."
                : canRun
                  ? "Start a comparison to explore response timing."
                  : "An engineer can start the first comparison."}
            </p>
          </div>
        ) : (
          <table>
            <thead>
              <tr>
                <th>Run</th>
                <th>Status</th>
                <th>Verdict</th>
                <th>Seed</th>
                <th>Created</th>
              </tr>
            </thead>
            <tbody>
              {runs.map((r) => (
                <tr key={r.id} className={r.id === selected ? "chosen" : ""}>
                  <td>
                    <button type="button" onClick={() => pick(r.id)}>
                      {r.id.slice(0, 8)}
                    </button>
                  </td>
                  <td>{r.status}</td>
                  <td className={r.verdict}>
                    {r.verdict === "blocking" ? "◆ Regression" : r.verdict}
                  </td>
                  <td>{r.seed}</td>
                  <td>{new Date(r.createdAt).toLocaleString()}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      {(next || cursor) && (
        <div className="tools">
          <button
            type="button"
            disabled={!cursor}
            onClick={() => {
              setCursor("");
              pick("");
            }}
          >
            Newest
          </button>
          <button
            type="button"
            disabled={!next}
            onClick={() => {
              setCursor(next);
              pick("");
            }}
          >
            Older
          </button>
        </div>
      )}
      {current && (
        <section className="details">
          <div className="top">
            <div>
              <h2>Run {current.id.slice(0, 8)}</h2>
              {current.parentRunId && (
                <p>
                  {current.operation === "retry" ? "Retry" : "Replay"} of{" "}
                  {current.parentRunId.slice(0, 8)}
                </p>
              )}
              <p role="status">
                {current.status} · {current.verdict} · {current.budget}s limit
              </p>
            </div>
            <div className="tools">
              {canRun &&
                ["completed", "cancelled", "timed_out", "failed"].includes(
                  current.status,
                ) && (
                  <button
                    type="button"
                    disabled={posting}
                    onClick={() => linked()}
                  >
                    Retry run
                  </button>
                )}
              {canRun && active(current.status) && (
                <button type="button" onClick={() => setModal("cancel")}>
                  Cancel run
                </button>
              )}
              {current.reportId && org.role !== "viewer" && (
                <button
                  className="primary"
                  type="button"
                  disabled={posting}
                  onClick={() =>
                    perform(() => verifiedDownload(current, header))
                  }
                >
                  Download replay
                </button>
              )}
              <button type="button" onClick={() => pick("")}>
                Close
              </button>
            </div>
          </div>
          <Timeline
            key={`${current.id}:${current.status}`}
            id={current.id}
            status={current.status}
            header={header}
          />
          {current.status === "completed" &&
            current.verdict === "blocking" &&
            org.role !== "viewer" && (
              <Review
                key={current.id}
                org={org}
                run={current}
                onReplay={canRun && !posting ? linked : undefined}
              />
            )}
        </section>
      )}
      {canManage && (
        <section className="audit">
          <button
            type="button"
            onClick={() =>
              perform(async () =>
                setAudit(
                  audit
                    ? undefined
                    : unwrap(
                        await api.GET("/v1/organizations/{id}/audit", {
                          params: { header, path: { id: org.id } },
                        }),
                      ).items,
                ),
              )
            }
          >
            {audit ? "Hide audit log" : "View audit log"}
          </button>
          {audit?.map((e) => (
            <p key={e.id}>
              <code>{e.action}</code> · {e.target.slice(0, 8)} ·{" "}
              {new Date(e.createdAt).toLocaleString()}
            </p>
          ))}
        </section>
      )}
      {canManage && <Retention id={org.id} />}
      <dialog
        ref={box}
        aria-labelledby="dialog-title"
        onCancel={() => setModal(undefined)}
      >
        <button
          className="close"
          type="button"
          onClick={() => setModal(undefined)}
        >
          Close
        </button>
        <h2 id="dialog-title">
          {modal === "edit"
            ? "Edit project"
            : modal === "members"
              ? "Team access"
              : modal === "project"
                ? "Add project"
                : modal === "run"
                  ? "New comparison"
                  : modal === "cancel"
                    ? "Cancel this run?"
                    : modal === "retry"
                      ? "Retry this run?"
                      : modal === "replay"
                        ? "Replay this finding?"
                        : "Commands"}
        </h2>
        {modal && error && <p role="alert">{error}</p>}
        {modal === "edit" && project ? (
          <ProjectEditor
            initial={project}
            org={org.id}
            onSave={(edited) => {
              setProjects((all) =>
                all.map((p) => (p.id === edited.id ? edited : p)),
              );
              setProject((p) => (p?.id === edited.id ? edited : p));
              setModal(undefined);
            }}
          />
        ) : modal === "members" ? (
          <Members actor={actor} org={org} />
        ) : modal === "commands" ? (
          <div className="tools">
            {controls}
            <button
              type="button"
              onClick={() => {
                refresh();
                setModal(undefined);
              }}
            >
              Refresh runs
            </button>
          </div>
        ) : (
          <form
            key={modal}
            onSubmit={(e) => {
              e.preventDefault();
              const data = new FormData(e.currentTarget);
              void perform(() => submit(data));
            }}
          >
            {modal === "project" && (
              <>
                <label>
                  Project name
                  <input name="name" required maxLength={80} />
                </label>
                <label>
                  Slug
                  <input name="slug" pattern="[a-z][a-z0-9\-]{0,47}" required />
                </label>
              </>
            )}
            {modal === "run" && (
              <>
                <p>
                  Compare the bundled base and broken address fixtures on
                  separate loopback ports. Only synthetic inputs are submitted.
                  Screenshots and raw body capture are off.
                </p>
                <label>
                  Seed
                  <input
                    type="number"
                    name="seed"
                    defaultValue={42}
                    min={0}
                    max={2147483647}
                    required
                  />
                </label>
                <label>
                  Maximum seconds, including queue time
                  <input
                    type="number"
                    name="budget"
                    defaultValue={90}
                    min={1}
                    max={600}
                    required
                  />
                </label>
              </>
            )}
            {(modal === "retry" || modal === "replay") && current && (
              <p>
                {modal === "retry"
                  ? "Explore the same builds again with the original policy and seed."
                  : "Run the saved steps in a fresh browser and recheck the original finding."}{" "}
                This creates a new run with a {current.budget}s limit. The
                source evidence and decisions stay unchanged.
              </p>
            )}
            {modal === "cancel" && (
              <p>
                This stops the selected comparison and fences any late results.
              </p>
            )}
            <button type="submit" className="primary" disabled={posting}>
              {posting
                ? "Saving…"
                : modal === "run"
                  ? "Start comparison"
                  : modal === "cancel"
                    ? "Confirm cancellation"
                    : modal === "retry"
                      ? "Start retry"
                      : modal === "replay"
                        ? "Start replay"
                        : "Save project"}
            </button>
          </form>
        )}
      </dialog>
    </>
  );
}
