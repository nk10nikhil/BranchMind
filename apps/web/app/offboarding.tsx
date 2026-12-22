"use client";
import { useState } from "react";
import { ProjectRemoval, reloadWorkspace } from "./project-removal";
import { api, reason, unwrap, type Schema } from "./client";

export function Offboarding({
  org,
  project,
  onChange,
}: {
  onChange?: () => void;
  org: Schema["Organization"];
  project?: Schema["Project"];
}) {
  const [impact, setImpact] = useState<
    Schema["OffboardingImpact"] | Schema["OrganizationImpact"]
  >();
  const [tracking, setTracking] = useState(false);
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  async function preview() {
    setPending(true);
    setMessage("");
    try {
      const params = {
        header: { "X-Organization-ID": org.id },
        path: { id: project?.id ?? org.id },
      };
      const result = project
        ? await api.GET("/v1/projects/{id}/offboarding-preview", { params })
        : await api.GET("/v1/organizations/{id}/offboarding-preview", {
            params,
          });
      if (result.error?.code === "recent_login_required")
        throw Error(
          "Sign out and back in. Open the preview within five minutes of signing in.",
        );
      const view = unwrap<
        Schema["OffboardingImpact"] | Schema["OrganizationImpact"]
      >(result);
      if (
        "projectId" in view
          ? view.projectId !== project?.id ||
            view.projectVersion !== project.version
          : project || view.organizationId !== org.id
      )
        throw Error(
          "The selected scope changed. Reload the workspace before checking again.",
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
      aria-label={project ? "Project offboarding" : "Organization offboarding"}
      aria-busy={pending}
    >
      <button
        type="button"
        aria-expanded={!!impact}
        disabled={pending}
        onClick={() => (impact ? setImpact(undefined) : void preview())}
      >
        {impact
          ? project
            ? "Hide offboarding preview"
            : "Hide organization preview"
          : pending
            ? "Checking scope…"
            : project
              ? "Preview project offboarding"
              : "Preview organization offboarding"}
      </button>
      {message && <p role="alert">{message}</p>}
      {message && project && !tracking && (
        <button type="button" onClick={reloadWorkspace}>
          Reload workspace
        </button>
      )}
      {impact && counts && (
        <div className="impact">
          <div className="tools">
            <h2>{project?.name ?? org.name}</h2>
            <span className="eyebrow">
              Read only ·{" "}
              {"projectVersion" in impact
                ? `v${impact.projectVersion}`
                : "Organization"}
            </span>
            <span className="spacer" />
            <button
              type="button"
              disabled={pending}
              onClick={() => void preview()}
            >
              {project ? "Refresh preview" : "Refresh organization preview"}
            </button>
          </div>
          <p role="status">
            This snapshot covers{" "}
            {project ? "one project" : "all projects in this organization"}.
            Viewing it makes no changes.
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
            {"policyVersions" in impact ? (
              <div>
                <dt>Policy versions</dt>
                <dd>{impact.policyVersions}</dd>
              </div>
            ) : (
              <div>
                <dt>Projects</dt>
                <dd>{impact.projects}</dd>
              </div>
            )}
          </dl>
          {"members" in impact && (
            <>
              <h3>Team access</h3>
              <dl>
                <div>
                  <dt>Members</dt>
                  <dd>{impact.members}</dd>
                </div>
                <div>
                  <dt>Owners</dt>
                  <dd>{impact.owners}</dd>
                </div>
                <div>
                  <dt>Open invitations</dt>
                  <dd>{impact.invitations}</dd>
                </div>
              </dl>
            </>
          )}
          <h3>Repository bindings</h3>
          {Number.isSafeInteger(impact.enabledBindings) &&
          Number.isSafeInteger(impact.disabledBindings) ? (
            <>
              <dl aria-label="Local repository bindings">
                <div>
                  <dt>Enabled</dt>
                  <dd>{impact.enabledBindings}</dd>
                </div>
                <div>
                  <dt>Disabled</dt>
                  <dd>{impact.disabledBindings}</dd>
                </div>
              </dl>
              <p>
                These counts reflect local settings. Verify installation access
                separately.
              </p>
            </>
          ) : (
            <p role="alert">
              Binding counts are unavailable. Check the API version before using
              this preview.
            </p>
          )}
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
          {counts.held && (
            <p role="status">
              On hold {counts.held} · Included in active and expired totals.
              Cleanup skips these files until an owner releases them.
            </p>
          )}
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
      {onChange &&
        org.role === "owner" &&
        project &&
        project.slug !== "address-demo" &&
        (tracking ||
          (impact &&
            "projectId" in impact &&
            impact.removalEligible === true &&
            impact.runCount === 0 &&
            impact.unfinishedJobs === 0 &&
            impact.reservedUnits === 0 &&
            impact.policyVersions === 1 &&
            impact.enabledBindings === 0 &&
            impact.disabledBindings === 0)) && (
          <ProjectRemoval
            org={org.id}
            project={project}
            onChange={onChange}
            onTracking={setTracking}
          />
        )}
    </section>
  );
}
