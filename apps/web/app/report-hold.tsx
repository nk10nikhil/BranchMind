"use client";

import { useState } from "react";
import { api, reason, unwrap, write, type Schema } from "./client";

export function ReportHold({
  org,
  id,
  invalidate,
}: {
  org: string;
  id: string;
  invalidate: () => void;
}) {
  const [snapshot, setSnapshot] = useState<Schema["ReportHold"]>();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  const [confirm, setConfirm] = useState(false);
  const header = { "X-Organization-ID": org };
  async function request(change?: Schema["ReportHold"]) {
    setPending(true);
    setMessage("");
    setConfirm(false);
    try {
      const result = change
        ? await api.POST("/v1/runs/{id}/retention-hold", {
            params: { path: { id }, header: { ...header, ...write } },
            body: {
              confirmRunId: id,
              action: change.held ? "release" : "hold",
              version: change.version,
            },
          })
        : await api.GET("/v1/runs/{id}/retention-hold", {
            params: { path: { id }, header },
          });
      if (result.error?.code === "recent_login_required")
        throw Error("Sign out and back in before changing a report hold.");
      if (result.response.status === 409)
        throw Error(
          "The hold changed or cleanup is due. Check the current status before retrying.",
        );
      if (result.response.status === 404)
        throw Error("No managed report is eligible for a hold on this run.");
      const next = unwrap(result);
      if (next.runId !== id)
        throw Error("Report identity changed. Reload the run.");
      setSnapshot(next);
    } catch (error) {
      setSnapshot(undefined);
      setMessage(reason(error));
    } finally {
      // A lost POST response can still represent a committed change.
      if (change) invalidate();
      setPending(false);
    }
  }
  return (
    <section
      className="offboarding"
      aria-label="Report hold"
      aria-busy={pending}
    >
      <button
        type="button"
        aria-expanded={!!snapshot}
        disabled={pending}
        onClick={() => {
          if (snapshot) {
            setSnapshot(undefined);
            setConfirm(false);
          } else void request();
        }}
      >
        {snapshot
          ? "Hide report hold"
          : pending
            ? "Checking hold…"
            : "Check report hold"}
      </button>
      {message && <p role="alert">{message}</p>}
      {snapshot && (
        <div className="impact">
          <div role="status">
            <h3>
              {snapshot.held ? "Report on hold" : "Standard report retention"}
            </h3>
          </div>
          <p>
            A hold pauses automatic removal of this run’s JSON file. Download
            access still expires after seven days. Exported copies are outside
            this policy.
          </p>
          {confirm && (
            <p role="alert">
              {snapshot.held
                ? "Releasing this hold allows cleanup to remove an expired file immediately."
                : "This file will remain on disk until an owner releases the hold."}
            </p>
          )}
          <div className="tools">
            {confirm ? (
              <>
                <button type="button" onClick={() => setConfirm(false)}>
                  Keep current policy
                </button>
                <button type="button" onClick={() => void request(snapshot)}>
                  {snapshot.held ? "Confirm release" : "Confirm hold"}
                </button>
              </>
            ) : (
              <>
                <button
                  type="button"
                  disabled={pending}
                  onClick={() => setConfirm(true)}
                >
                  {snapshot.held ? "Release hold" : "Place hold"}
                </button>
                <button
                  type="button"
                  disabled={pending}
                  onClick={() => void request()}
                >
                  Refresh hold
                </button>
              </>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
