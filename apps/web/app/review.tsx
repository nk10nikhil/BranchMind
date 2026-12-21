import { useEffect, useState } from "react";
import { api, reason, unwrap, write, type Schema } from "./client";

type ReviewProps = {
  org: Schema["Organization"];
  run: Schema["Run"];
  onReplay?: (findingID: string) => void;
};

type HistoryPage = {
  items: Schema["Decision"][];
  nextBeforeVersion?: number;
};

export function Review({ org, run, onReplay }: ReviewProps) {
  const [finding, setFinding] = useState<Schema["Finding"]>();
  const [history, setHistory] = useState<HistoryPage>();
  const [load, setLoad] = useState(0);
  const [cursor, setCursor] = useState<number>();
  const [busy, setBusy] = useState(true);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const [conflict, setConflict] = useState(false);
  const [note, setNote] = useState("");
  const [resolution, setResolution] = useState<"accepted" | "unresolved">(
    "accepted",
  );
  const [seconds, setSeconds] = useState(86400);
  const editable = ["reviewer", "admin", "owner"].includes(org.role);

  function reload() {
    setCursor(undefined);
    setLoad((n) => n + 1);
  }

  useEffect(() => {
    const current = new AbortController();
    const header = { "X-Organization-ID": org.id };
    const signal = current.signal;
    async function refresh() {
      setBusy(true);
      try {
        const [item] = unwrap(
          await api.GET("/v1/runs/{id}/findings", {
            signal,
            params: { header, path: { id: run.id } },
          }),
        ).items;
        if (signal.aborted) return;
        if (item && (item.projectId !== run.projectId || item.runId !== run.id))
          throw Error("Review source changed. Refresh the comparison.");
        const page = item
          ? unwrap(
              await api.GET("/v1/findings/{id}/decisions", {
                signal,
                params: {
                  header,
                  path: { id: item.id },
                  query: { beforeVersion: cursor },
                },
              }),
            )
          : undefined;
        if (signal.aborted) return;
        if (
          !cursor &&
          item &&
          (page?.items[0]?.version ?? 0) !== item.version
        ) {
          setConflict(true);
          throw Error("A newer review arrived. Reload before saving.");
        }
        setFinding(item);
        setHistory(page);
        setConflict(false);
        setMessage("");
      } catch (e) {
        if (!signal.aborted) setMessage(reason(e));
      } finally {
        if (!signal.aborted) setBusy(false);
      }
    }
    void refresh();
    return () => current.abort(new Error(`Review refresh ${load} superseded`));
  }, [org.id, run.id, run.projectId, cursor, load]);

  useEffect(() => {
    if (finding?.status !== "accepted" || !finding.acceptedUntil) return;
    const timer = window.setTimeout(
      () => {
        setFinding((f) =>
          f?.id === finding.id && f.version === finding.version
            ? { ...f, status: "expired" }
            : f,
        );
      },
      Math.max(0, Date.parse(finding.acceptedUntil) - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [finding]);

  async function submit() {
    if (!finding || busy || saving || conflict || cursor) return;
    setSaving(true);
    setMessage("");
    try {
      const common = { expectedVersion: finding.version, reason: note.trim() };
      const result = await api.POST("/v1/findings/{id}/decisions", {
        params: {
          header: { "X-Organization-ID": org.id, ...write },
          path: { id: finding.id },
        },
        body:
          resolution === "accepted"
            ? { ...common, resolution, acceptForSeconds: seconds }
            : { ...common, resolution },
      });
      if (result.response.status === 409) {
        setConflict(true);
        throw Error(
          "A teammate updated this review. Reload and check their decision before saving yours.",
        );
      }
      if (result.response.status === 400)
        throw Error("Write a single-line reason with 1–500 characters.");
      unwrap(result);
      setNote("");
      setResolution(resolution === "accepted" ? "unresolved" : "accepted");
      setBusy(true);
      reload();
    } catch (e) {
      setMessage(reason(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <section
      className="review"
      aria-label="Finding review"
      aria-busy={busy || saving}
    >
      {message && (
        <p role="alert">
          {message}{" "}
          <button type="button" onClick={reload}>
            Reload review
          </button>
        </p>
      )}
      {busy && <p role="status">Checking review history…</p>}
      {!busy && !finding && !message && (
        <p>
          This report predates saved findings. Run a fresh comparison to review
          it.
        </p>
      )}
      {finding && history && (
        <>
          <div className="top">
            <div>
              <span className="eyebrow">
                Confirmed regression · {finding.confirmations}/3 replays
              </span>
              <h3>
                {finding.actualLabel} submitted instead of{" "}
                {finding.expectedLabel}
              </h3>
            </div>
            <div className="revs">
              <code>Base {finding.expectedId}</code>
              <span>→</span>
              <code>Candidate {finding.actualId}</code>
            </div>
          </div>
          <div className="top review-state">
            <p role="status">
              <strong>
                {finding.status === "accepted"
                  ? "Accepted"
                  : finding.status === "expired"
                    ? "Acceptance expired"
                    : "Unresolved"}
              </strong>
              {finding.status === "accepted" && finding.acceptedUntil && (
                <> until {new Date(finding.acceptedUntil).toLocaleString()}</>
              )}
              {" · "}
              {finding.rule} · Review {finding.version}
            </p>
            <div className="tools">
              {onReplay && run.reportId && (
                <button
                  type="button"
                  disabled={busy || saving}
                  onClick={() => onReplay(finding.id)}
                >
                  Replay finding
                </button>
              )}
              <button type="button" disabled={busy || saving} onClick={reload}>
                Refresh review
              </button>
            </div>
          </div>
          {editable && !cursor && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void submit();
              }}
            >
              <p>
                Decisions apply only to this observation in this run. The
                original verdict stays blocking.
              </p>
              <div className="review-fields">
                <label>
                  Decision
                  <select
                    value={resolution}
                    disabled={saving}
                    onChange={(e) =>
                      setResolution(
                        e.target.value === "accepted"
                          ? "accepted"
                          : "unresolved",
                      )
                    }
                  >
                    <option value="accepted" disabled={!run.reportId}>
                      Accept change
                    </option>
                    <option value="unresolved">Mark unresolved</option>
                  </select>
                </label>
                {resolution === "accepted" && (
                  <label>
                    Accept for
                    <select
                      value={seconds}
                      disabled={saving}
                      onChange={(e) => setSeconds(Number(e.target.value))}
                    >
                      <option value={3600}>1 hour</option>
                      <option value={86400}>1 day</option>
                      <option value={604800}>Until evidence expires</option>
                    </select>
                  </label>
                )}
                <label className="review-reason">
                  Reason
                  <input
                    value={note}
                    placeholder="Use synthetic details only"
                    onChange={(e) => setNote(e.target.value)}
                    maxLength={500}
                    disabled={saving}
                    required
                  />
                </label>
                <button
                  type="submit"
                  className="primary"
                  disabled={
                    busy ||
                    saving ||
                    conflict ||
                    !note.trim() ||
                    (resolution === "accepted" && !run.reportId)
                  }
                >
                  {saving ? "Saving…" : "Save decision"}
                </button>
              </div>
            </form>
          )}
          {!run.reportId && (
            <p>
              Evidence has expired. Start another comparison to accept a change.
            </p>
          )}
          {history.items.length > 0 && (
            <div className="review-history">
              <h4>Review history</h4>
              {history.items.map((entry) => (
                <div className="decision" key={entry.version}>
                  <strong>
                    {entry.actor} · {entry.resolution}
                  </strong>
                  <small>
                    {" "}
                    #{entry.version} ·{" "}
                    {new Date(entry.createdAt).toLocaleString()}
                    {entry.expiresAt && (
                      <>
                        {" "}
                        · Expires {new Date(entry.expiresAt).toLocaleString()}
                      </>
                    )}
                  </small>
                  <p>{entry.reason}</p>
                </div>
              ))}
              <div className="tools">
                {cursor && (
                  <button
                    type="button"
                    onClick={reload}
                    disabled={busy || saving}
                  >
                    Latest decisions
                  </button>
                )}
                {history.nextBeforeVersion && (
                  <button
                    type="button"
                    onClick={() => setCursor(history.nextBeforeVersion)}
                    disabled={busy || saving}
                  >
                    Older decisions
                  </button>
                )}
              </div>
            </div>
          )}
        </>
      )}
    </section>
  );
}
