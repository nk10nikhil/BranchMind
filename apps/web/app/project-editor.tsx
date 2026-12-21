"use client";
import { useState } from "react";
import { api, unwrap, write, reason, type Schema } from "./client";

type Project = Schema["Project"];
export function ProjectEditor({
  initial,
  org,
  onSave,
}: {
  initial: Project;
  org: string;
  onSave: (project: Project) => void;
}) {
  const [base, setBase] = useState(initial);
  const [name, setName] = useState(initial.name);
  const [slug, setSlug] = useState(initial.slug);
  const [newer, setNewer] = useState<Project>();
  const [message, setMessage] = useState("");
  const [saving, setSaving] = useState(false);
  async function save() {
    if (saving || newer) return;
    setSaving(true);
    setMessage("");
    const params = {
      path: { id: base.id },
      header: { "X-Organization-ID": org, ...write },
    };
    try {
      const result = await api.PATCH("/v1/projects/{id}", {
        params,
        body: { name: name.trim(), slug, expectedVersion: base.version },
      });
      if (result.error?.code === "stale_project") {
        const latest = unwrap(
          await api.GET("/v1/projects/{id}", {
            params: { path: params.path, header: { "X-Organization-ID": org } },
          }),
        );
        setNewer(latest);
        return;
      }
      if (result.error?.code === "slug_taken")
        throw Error("This slug is already in use. Choose a different slug.");
      onSave(unwrap(result));
    } catch (e) {
      setMessage(reason(e));
    } finally {
      setSaving(false);
    }
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <p>
        Editing version {base.version}. Existing run links and evidence stay
        with this project.
      </p>
      <label>
        Project name
        <input
          name="name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          maxLength={80}
          required
          disabled={saving}
        />
      </label>
      <label>
        Slug
        <input
          name="slug"
          value={slug}
          onChange={(e) => setSlug(e.target.value)}
          pattern="[a-z][a-z0-9\-]{0,47}"
          maxLength={48}
          required
          disabled={saving}
        />
      </label>
      {message && <p role="alert">{message}</p>}
      {newer ? (
        <div>
          <p role="alert">
            Another edit was saved. Version {newer.version} is {newer.name} (
            {newer.slug}). Your draft has been preserved.
          </p>
          <div className="tools">
            <button
              type="button"
              onClick={() => {
                setBase(newer);
                setName(newer.name);
                setSlug(newer.slug);
                setNewer(undefined);
              }}
            >
              Load saved version
            </button>
            <button
              type="button"
              onClick={() => {
                setBase(newer);
                setNewer(undefined);
              }}
            >
              Keep my draft
            </button>
          </div>
        </div>
      ) : (
        <button
          type="submit"
          className="primary"
          disabled={
            saving ||
            !name.trim() ||
            (base.name === name.trim() && base.slug === slug)
          }
        >
          {saving ? "Saving…" : "Save changes"}
        </button>
      )}
    </form>
  );
}
