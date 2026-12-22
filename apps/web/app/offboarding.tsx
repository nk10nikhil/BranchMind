"use client";
import { useState } from "react";
import { api, reason, unwrap, type Schema } from "./client";

export function Offboarding({
  org,
  project,
}: {
  org: string;
  project: Schema["Project"];
}) {
  const [impact, setImpact] = useState<Schema["OffboardingImpact"]>();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  async function preview() {
    setPending(true);
    setMessage("");
    try {
      const result = await api.GET("/v1/projects/{id}/offboarding-preview", {
        params: {
          header: { "X-Organization-ID": org },
          path: { id: project.id },
        },
      });
      if (result.error?.code === "recent_login_required")
        throw Error(
          "Sign out and sign back in to preview this project within five minutes of login.",
        );
      const view = unwrap(result);
      if (
        view.projectId !== project.id ||
        view.projectVersion !== project.version
      )
        throw Error(
          "Project details changed. Reload the project before checking again.",
        );
      setImpact(view);
    } catch (error) {
      setImpact(undefined);
      setMessage(reason(error));
    } finally {
      setPending(false);
    }
  }
  const counts = impact?.reports;
  return (
    <section
      className="offboarding"
      aria-label="Project offboarding"
      aria-busy={pending}
    >
      <button
        type="button"
        aria-expanded={!!impact}
        disabled={pending}
        onClick={() => (impact ? setImpact(undefined) : void preview())}
      >
        {impact
          ? "Hide offboarding preview"
          : pending
            ? "Checking project…"
            : "Preview project offboarding"}
      </button>
      {message && <p role="alert">{message}</p>}
      {impact && counts && (
        <div className="impact">
          <div className="tools">
            <h2>{project.name}</h2>
            <span className="eyebrow">
              Read only · v{impact.projectVersion}
            </span>
            <span className="spacer" />
            <button
              type="button"
              disabled={pending}
              onClick={() => void preview()}
            >
              Refresh preview
            </button>
          </div>
          <p role="status">
            This snapshot covers one project. No work will be cancelled or
            deleted.
          </p>
          <dl>
            <div>
              <dt>Runs</dt>
              <dd>{impact.runCount}</dd>
            </div>
            <div>
              <dt>Unfinished jobs</dt>
              <dd>{impact.unfinishedJobs}</dd>
            </div>
            <div>
              <dt>Reserved units</dt>
              <dd>{impact.reservedUnits}</dd>
            </div>
            <div>
              <dt>Policy versions</dt>
              <dd>{impact.policyVersions}</dd>
            </div>
          </dl>
          <h3>Report files</h3>
          <dl>
            <div>
              <dt>Active</dt>
              <dd>{counts.active}</dd>
            </div>
            <div>
              <dt>Expired, pending removal</dt>
              <dd>{counts.expired}</dd>
            </div>
            <div>
              <dt>Removed</dt>
              <dd>{counts.deleted}</dd>
            </div>
            <div>
              <dt>Quarantined</dt>
              <dd>{counts.quarantined}</dd>
            </div>
            <div>
              <dt>Unmanaged</dt>
              <dd>{counts.unmanaged}</dd>
            </div>
          </dl>
          {impact.unfinishedJobs > 0 && (
            <p>
              Jobs are still open. Refresh after they finish to check the final
              totals.
            </p>
          )}
          {(counts.quarantined > 0 || counts.unmanaged > 0) && (
            <p role="alert">
              Quarantined and unmanaged reports require manual review.
            </p>
          )}
          <p>
            Backups, downloaded copies and files without a report record are
            excluded.
          </p>
        </div>
      )}
    </section>
  );
}
