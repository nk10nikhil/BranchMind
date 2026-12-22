"use client";

import { useCallback, useEffect, useId, useRef, useState } from "react";
import { api, reason, unwrap, write, type Schema } from "./client";

const endpoint = "/v1/projects/{id}/removal";

const statusText: Record<Schema["ProjectRemoval"]["state"], string> = {
  pending: "Removal pending.",
  removed: "Project removed.",
  cancelled: "Removal cancelled.",
  blocked: "Removal blocked. Refresh the preview to check for changes.",
};

export function reloadWorkspace() {
  const url = new URL(location.href);
  url.searchParams.delete("project");
  url.searchParams.delete("run");
  location.replace(url);
}

export function ProjectRemoval({
  org,
  project,
  onTracking,
  onChange,
}: {
  onTracking: (tracking: boolean) => void;
  onChange: () => void;
  org: string;
  project: Schema["Project"];
}) {
  const warning = useId();
  const status = useRef<HTMLParagraphElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const [receipt, setReceipt] = useState<Schema["ProjectRemoval"]>();
  const [busy, setBusy] = useState(true);
  const [message, setMessage] = useState("");
  const [confirmation, setConfirmation] = useState<string>();

  const request = useCallback(
    async (change?: Schema["ProjectRemovalChange"], signal?: AbortSignal) => {
      setBusy(true);
      setConfirmation(undefined);
      setMessage("");
      const header = { "X-Organization-ID": org };
      const path = { id: project.id };
      try {
        const result = change
          ? await api.POST(endpoint, {
              params: { path, header: { ...header, ...write } },
              body: change,
            })
          : await api.GET(endpoint, { params: { path, header }, signal });
        if (signal?.aborted) return;
        if (!change && result.response.status === 404) {
          setReceipt(undefined);
          onTracking(false);
          return;
        }
        if (result.error?.code === "recent_login_required")
          throw Error("Sign out and back in to manage project removal.");
        if (result.response.status === 409)
          throw Error(
            "The project or request changed. Refresh the removal status and review the project before retrying.",
          );
        const next = unwrap(result);
        if (
          next.projectId !== project.id ||
          (change && next.requestId !== change.requestId)
        )
          throw Error("Removal details changed. Reload the workspace.");
        setReceipt(next);
        onTracking(next.state === "pending" || next.state === "removed");
        if (change || next.state === "removed") onChange();
      } catch (error) {
        if (signal?.aborted) return;
        // Never replay a destructive write after a lost response.
        if (change) onTracking(true);
        setReceipt(undefined);
        setMessage(reason(error));
      } finally {
        if (!signal?.aborted) setBusy(false);
      }
    },
    [org, project.id, onTracking, onChange],
  );

  useEffect(() => {
    const controller = new AbortController();
    void request(undefined, controller.signal);
    return () => controller.abort();
  }, [request]);

  const confirming = confirmation !== undefined;
  const wasConfirming = useRef(false);
  useEffect(() => {
    if (confirming) input.current?.focus();
    else if (wasConfirming.current && !busy) trigger.current?.focus();
    wasConfirming.current = confirming;
  }, [confirming, busy]);

  function submit(action: "request" | "cancel") {
    if (busy || message) return;
    if (action === "request" && confirmation !== project.slug) return;
    if (action === "cancel" && receipt?.state !== "pending") return;
    onTracking(true);
    status.current?.focus();
    void request({
      action,
      requestId:
        action === "cancel" && receipt
          ? receipt.requestId
          : crypto.randomUUID(),
      confirmProjectId: project.id,
      confirmSlug: project.slug,
      expectedVersion: project.version,
    });
  }

  const state = receipt?.state;
  return (
    <section
      className="impact"
      aria-label="Empty project removal"
      aria-busy={busy}
    >
      <h3>Empty project removal</h3>
      {message && <p role="alert">{message}</p>}
      <p role="status" ref={status} tabIndex={-1}>
        {busy
          ? "Checking removal status…"
          : message
            ? "Removal status unknown. Check again before taking action."
            : state
              ? statusText[state]
              : "Only unused projects without repository bindings can be removed."}
      </p>
      {!busy && (state === "pending" || message) && (
        <div className="tools">
          {state === "pending" && (
            <button type="button" onClick={() => submit("cancel")}>
              Cancel removal
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              status.current?.focus();
              void request();
            }}
          >
            Refresh removal status
          </button>
        </div>
      )}
      {!busy && state === "removed" && (
        <div className="tools">
          <button type="button" onClick={reloadWorkspace}>
            Reload workspace
          </button>
        </div>
      )}
      {!busy &&
        !message &&
        state !== "pending" &&
        state !== "removed" &&
        (confirmation === undefined ? (
          <div className="tools">
            <button
              type="button"
              ref={trigger}
              onClick={() => setConfirmation("")}
            >
              Remove empty project
            </button>
          </div>
        ) : (
          <>
            <p role="alert" id={warning}>
              Type <code>{project.slug}</code> exactly to remove this project
              and its initial policy. You have 30 seconds to cancel after
              confirmation. Removal cannot be undone.
            </p>
            <div className="review-fields">
              <label>
                Confirm project slug
                <input
                  ref={input}
                  aria-describedby={warning}
                  autoComplete="off"
                  spellCheck={false}
                  value={confirmation}
                  onChange={(event) => setConfirmation(event.target.value)}
                  maxLength={48}
                />
              </label>
              <button type="button" onClick={() => setConfirmation(undefined)}>
                Keep project
              </button>
              <button
                type="button"
                disabled={confirmation !== project.slug}
                onClick={() => submit("request")}
              >
                Confirm removal
              </button>
            </div>
          </>
        ))}
    </section>
  );
}
