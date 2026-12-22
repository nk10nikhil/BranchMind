"use client";
import { useState } from "react";
import { api, unwrap, reason, type Schema } from "./client";

export function Retention({ id }: { id: string }) {
  const [counts, setCounts] = useState<Schema["Retention"]>();
  const [message, setMessage] = useState("");
  const [pending, setPending] = useState(false);
  async function read() {
    setPending(true);
    setMessage("");
    try {
      setCounts(
        unwrap(
          await api.GET("/v1/organizations/{id}/retention", {
            params: { header: { "X-Organization-ID": id }, path: { id } },
          }),
        ),
      );
    } catch (e) {
      setCounts(undefined);
      setMessage(reason(e));
    } finally {
      setPending(false);
    }
  }
  return (
    <section aria-label="Report retention" className="audit">
      <button
        type="button"
        disabled={pending}
        aria-expanded={!!counts}
        onClick={() => (counts ? setCounts(undefined) : void read())}
      >
        {counts
          ? "Hide retention"
          : pending
            ? "Checking retention…"
            : "Report retention"}
      </button>
      {message && <p role="alert">{message} Try checking retention again.</p>}
      {counts && (
        <>
          <h2>Local report files</h2>
          <p>
            Access expires after seven days. File removal requires the local
            cleanup process. Downloaded copies remain with their recipients.
          </p>
          <p role="status">
            Active {counts.active} · Expired and pending {counts.expired} ·
            Removed {counts.deleted} · Quarantined {counts.quarantined} ·
            Unmanaged {counts.unmanaged}
          </p>
          {counts.held && (
            <p role="status">
              On hold {counts.held} · Included in active and expired totals.
              Cleanup skips these files until an owner releases them.
            </p>
          )}
          {counts.quarantined > 0 && (
            <p role="alert">
              Some files require manual integrity review. Check the coordinator
              logs before retrying.
            </p>
          )}
          <button type="button" disabled={pending} onClick={() => void read()}>
            Refresh retention
          </button>
        </>
      )}
    </section>
  );
}
