"use client";
import { useEffect, useRef, useState } from "react";
import { api, reason, unwrap, write, type Schema } from "./client";

type Invitation = Schema["Invitation"];
type Role = Invitation["role"];

function Expiry({ invite }: { invite: Invitation }) {
  return (
    <small>
      Expires{" "}
      <time dateTime={invite.expiresAt}>
        {new Date(invite.expiresAt).toLocaleString()}
      </time>
    </small>
  );
}

export function accessResult(result: {
  response: Response;
  error?: { code: string };
}) {
  if (result.error?.code === "recent_login_required")
    throw Error(
      "Sign in again. Managing team access requires a login within the last five minutes.",
    );
  if (result.response.status === 409)
    throw Error(
      "Team access has changed. Check the current members and pending invitations.",
    );
  if (result.response.status === 404 || result.response.status === 410)
    throw Error(
      "This account or invitation is unavailable. Check the name and refresh the list.",
    );
  if (!result.response.ok)
    throw Error(
      "Access could not be updated. Check the connection and refresh before trying again.",
    );
}

function useInvitations(org?: string) {
  const [items, setItems] = useState<Invitation[]>();
  const [revision, setRevision] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    const signal = controller.signal;
    async function load() {
      const list = org
        ? unwrap(
            await api.GET("/v1/organizations/{id}/invitations", {
              signal,
              params: {
                path: { id: org },
                header: { "X-Organization-ID": org },
              },
            }),
          )
        : unwrap(await api.GET("/v1/invitations", { signal }));
      if (!signal.aborted) setItems(list.items);
    }
    void load().catch((e) => {
      if (!signal.aborted) setError(reason(e));
    });
    return () => {
      controller.abort(new Error(`Invitation load ${revision} superseded`));
      active.current?.abort();
    };
  }, [org, revision]);
  function refresh() {
    setItems(undefined);
    setError("");
    setRevision((n) => n + 1);
  }
  async function save(task: (signal: AbortSignal) => Promise<void>) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setError("");
    try {
      await task(controller.signal);
    } catch (e) {
      if (!controller.signal.aborted) setError(reason(e));
    } finally {
      active.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  return { items, refresh, error, busy, save };
}

export function Inbox({
  name,
  hasWorkspace,
}: {
  name: string;
  hasWorkspace: boolean;
}) {
  const { items, refresh, error, busy, save } = useInvitations();
  if (hasWorkspace && !error && !items?.length) return null;
  return (
    <section className="invite-inbox" aria-label="Invitations">
      {hasWorkspace ? <h2>Pending invitations</h2> : <h1>Welcome, {name}</h1>}
      {error ? (
        <p role="alert">{error}</p>
      ) : !items ? (
        <p role="status">Loading invitations…</p>
      ) : !items.length ? (
        <p>
          No invitations yet. Ask a team admin to invite your local account,{" "}
          {name}.
        </p>
      ) : (
        <>
          <p>Joining a team signs you out of your other sessions.</p>
          {items.map((invite) => (
            <div className="top invite-item" key={invite.id}>
              <div>
                <strong>
                  {invite.organization} · {invite.role}
                </strong>
                <br />
                <Expiry invite={invite} />
              </div>
              <button
                type="button"
                className="primary"
                disabled={busy}
                onClick={() =>
                  void save(async (signal) => {
                    const res = await api.POST("/v1/invitations/{id}/accept", {
                      signal,
                      params: { path: { id: invite.id }, header: write },
                    });
                    if (signal.aborted) return;
                    accessResult(res);
                    location.assign(
                      `/?org=${encodeURIComponent(invite.orgId)}`,
                    );
                  })
                }
              >
                Join {invite.organization}
              </button>
            </div>
          ))}
        </>
      )}
      <button type="button" disabled={busy} onClick={refresh}>
        Refresh invitations
      </button>
    </section>
  );
}

export function Invitations({ org }: { org: string }) {
  const { items, refresh, error, busy, save } = useInvitations(org);
  const [name, setName] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const [notice, setNotice] = useState("");
  const [revoking, setRevoking] = useState<string>();
  const header = { ...write, "X-Organization-ID": org };
  async function create(signal: AbortSignal) {
    const result = await api.POST("/v1/organizations/{id}/invitations", {
      signal,
      params: { header, path: { id: org } },
      body: { name: name.trim(), role },
    });
    if (signal.aborted) return;
    accessResult(result);
    setNotice(`Invitation created for ${unwrap(result).name}.`);
    setName("");
    setRole("viewer");
    refresh();
  }
  async function revoke(invite: Invitation, signal: AbortSignal) {
    const result = await api.POST("/v1/invitations/{id}/revoke", {
      signal,
      params: { header, path: { id: invite.id } },
    });
    if (signal.aborted) return;
    accessResult(result);
    setNotice(`Revoked the invitation for ${invite.name}.`);
    setRevoking(undefined);
    refresh();
  }
  return (
    <details className="invite-admin">
      <summary>
        Invite a member{items?.length ? ` · ${items.length} pending` : ""}
      </summary>
      <p>
        Use a local test identity such as sam. Invitations expire in 24 hours.
        No email is sent.
      </p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          setNotice("");
          void save(create);
        }}
      >
        <label>
          Account name
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            autoComplete="off"
            maxLength={80}
            required
            disabled={busy}
          />
        </label>
        <label>
          Invitation role
          <select
            value={role}
            disabled={busy}
            onChange={(e) => setRole(e.target.value as Role)}
          >
            <option value="viewer">Viewer</option>
            <option value="reviewer">Reviewer</option>
            <option value="engineer">Engineer</option>
          </select>
        </label>
        <button
          type="submit"
          className="primary"
          disabled={!items || busy || !!revoking || !name.trim()}
        >
          Create invitation
        </button>
      </form>
      {error ? (
        <p role="alert">{error}</p>
      ) : (
        <p role="status">{busy ? "Updating invitations…" : notice}</p>
      )}
      {items ? (
        items.length ? (
          <ul aria-label="Pending invitations">
            {items.map((i) => (
              <li key={i.id}>
                <div className="top">
                  <div>
                    <strong>
                      {i.name} · {i.role}
                    </strong>
                    <br />
                    <Expiry invite={i} />
                  </div>
                  {revoking !== i.id && (
                    <button
                      type="button"
                      disabled={busy || !!revoking}
                      onClick={() => {
                        setRevoking(i.id);
                        setNotice("");
                      }}
                    >
                      Revoke invitation for {i.name}
                    </button>
                  )}
                </div>
                {revoking === i.id && (
                  <div className="member-change">
                    <p role="status">Revoke this invitation for {i.name}?</p>
                    <div className="tools">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => setRevoking(undefined)}
                      >
                        Keep invitation
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void save((signal) => revoke(i, signal))}
                      >
                        Confirm revocation
                      </button>
                    </div>
                  </div>
                )}
              </li>
            ))}
          </ul>
        ) : (
          <p>No pending invitations.</p>
        )
      ) : (
        !error && <p>Loading invitations…</p>
      )}
      <button
        type="button"
        disabled={busy}
        onClick={() => {
          setNotice("");
          setRevoking(undefined);
          refresh();
        }}
      >
        Refresh invitations
      </button>
    </details>
  );
}
