"use client";
import { useLayoutEffect, useEffect, useRef, useState } from "react";
import { api, reason, unwrap, write, type Schema } from "./client";
import "./members.css";

type Member = Schema["Member"];
type Directory = { items: Member[]; nextCursor?: string };
type Props = { org: Schema["Organization"]; actor: string };
const teamRoles: Member["role"][] = ["viewer", "reviewer", "engineer"];
const allRoles: Member["role"][] = [...teamRoles, "admin", "owner"];

export function Members({ org, actor }: Props) {
  if (org.role !== "owner" && org.role !== "admin")
    return <p role="alert">Only owners and admins can manage team access.</p>;
  return (
    <DirectoryPage
      key={`${org.id}:${actor}:${org.role}`}
      org={org}
      actor={actor}
    />
  );
}

function DirectoryPage({ org, actor }: Props) {
  const roles = org.role === "owner" ? allRoles : teamRoles;
  const [cursors, setCursors] = useState<string[]>([]);
  const [page, setPage] = useState<Directory>();
  const [draft, setDraft] = useState<Schema["RoleChange"]>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const pending = useRef<AbortController | null>(null);
  const editor = useRef<HTMLSelectElement | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    async function load() {
      try {
        const list = unwrap(
          await api.GET("/v1/organizations/{id}/members", {
            signal,
            params: {
              header: { "X-Organization-ID": org.id },
              path: { id: org.id },
              query: { limit: 10, cursor: cursors.at(-1) },
            },
          }),
        );
        if (!signal.aborted) setPage(list);
      } catch (e) {
        if (!signal.aborted) setError(reason(e));
      }
    }
    void load();
    return () => {
      controller.abort();
      pending.current?.abort();
    };
  }, [org.id, cursors]);

  function navigate(path: string[]) {
    setPage(undefined);
    setError("");
    setNotice("");
    setDraft(undefined);
    setCursors(path);
  }

  useLayoutEffect(() => {
    // Restore focus only after React has re-enabled the select.
    if (!saving && !draft && editor.current) {
      editor.current.focus();
      editor.current = null;
    }
  }, [draft, saving]);

  function finish() {
    setDraft(undefined);
  }

  async function confirm() {
    if (!draft || !page || pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setSaving(true);
    try {
      const result = await api.POST("/v1/organizations/{id}/members/role", {
        signal: controller.signal,
        params: {
          header: { "X-Organization-ID": org.id, ...write },
          path: { id: org.id },
        },
        body: draft,
      });
      if (controller.signal.aborted) return;
      if (result.response.status === 409)
        throw Error(
          "The role changed or is being updated. Reload the team before choosing a new role.",
        );
      if (result.error?.code === "recent_login_required")
        throw Error(
          "Sign out and sign in again. Role changes require a login within the last five minutes.",
        );
      const member = unwrap(result);
      if (
        member.userId !== draft.userId ||
        member.role !== draft.role ||
        member.version !== draft.version + 1
      )
        throw Error(
          "The change could not be verified. Reload the team to check the current role.",
        );
      setPage({
        ...page,
        items: page.items.map((m) => (m.userId === member.userId ? member : m)),
      });
      const article = ["engineer", "admin", "owner"].includes(member.role)
        ? "an"
        : "a";
      setNotice(`${member.name} is now ${article} ${member.role}.`);
      finish();
    } catch (e) {
      if (!controller.signal.aborted) {
        // A failed response can follow a committed write. Require a fresh version.
        setPage(undefined);
        setDraft(undefined);
        setError(reason(e));
      }
    } finally {
      pending.current = null;
      if (!controller.signal.aborted) setSaving(false);
    }
  }

  if (error)
    return (
      <div className="members">
        <p role="alert">{error}</p>
        <button type="button" onClick={() => navigate([...cursors])}>
          Reload team
        </button>
      </div>
    );
  if (!page) return <p role="status">Loading team…</p>;
  const next = page.nextCursor;
  return (
    <section className="members" aria-label={`${org.name} members`}>
      <p>
        {org.name} ·{" "}
        {org.role === "owner"
          ? "You can change other members’ roles."
          : "Only owners can manage owner and admin roles."}
      </p>
      <p role="status">{saving ? "Saving role…" : notice}</p>
      {!page.items.length && <p>No members on this page.</p>}
      <ul>
        {page.items.map((m) => {
          const self = m.userId === actor;
          const change = draft?.userId === m.userId ? draft : undefined;
          return (
            <li key={m.userId}>
              <div className="top">
                <strong>
                  {m.name}
                  {self && " (you)"}
                </strong>
                {self || !roles.includes(m.role) ? (
                  <span>{m.role}</span>
                ) : (
                  <select
                    aria-label={`Role for ${m.name}`}
                    aria-describedby={change ? "change-summary" : undefined}
                    value={change?.role ?? m.role}
                    disabled={saving || (!!draft && !change)}
                    onChange={(event) => {
                      const role = roles.find(
                        (role) => role === event.target.value,
                      );
                      if (!role) return;
                      editor.current = event.currentTarget;
                      setNotice("");
                      setDraft(
                        role === m.role
                          ? undefined
                          : { userId: m.userId, role, version: m.version },
                      );
                    }}
                  >
                    {roles.map((role) => (
                      <option key={role} value={role}>
                        {role}
                      </option>
                    ))}
                  </select>
                )}
              </div>
              {change && (
                <div className="member-change">
                  <p id="change-summary" role="status">
                    Change {m.name} from {m.role} to {change.role}? This signs
                    them out of all sessions.
                  </p>
                  <div className="tools">
                    <button type="button" disabled={saving} onClick={finish}>
                      Cancel change
                    </button>
                    <button
                      type="button"
                      className="primary"
                      disabled={saving}
                      onClick={() => void confirm()}
                    >
                      Confirm role change
                    </button>
                  </div>
                </div>
              )}
            </li>
          );
        })}
      </ul>
      {(cursors.length > 0 || next) && (
        <nav className="tools" aria-label="Team pages">
          {cursors.length > 0 && (
            <button
              type="button"
              disabled={!!draft}
              onClick={() => navigate(cursors.slice(0, -1))}
            >
              Previous
            </button>
          )}
          <span>Page {cursors.length + 1}</span>
          {next && (
            <button
              type="button"
              disabled={!!draft}
              onClick={() => navigate([...cursors, next])}
            >
              Next
            </button>
          )}
        </nav>
      )}
    </section>
  );
}
