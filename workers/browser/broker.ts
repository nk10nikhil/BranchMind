import { createHash, randomBytes } from "node:crypto";
import { z } from "zod";
import { previewPolicy } from "./egress.ts";

const scopeSchema = z.strictObject({
  version: z.literal(1),
  org: z.uuid(),
  job: z.uuid(),
  attempt: z.uuid(),
  fence: z.int().positive(),
  side: z.enum(["base", "candidate"]),
});
const manifestSchema = scopeSchema.extend({
  deadline: z.int().positive(),
  maxBytes: z
    .int()
    .positive()
    .max(100 * 1024 * 1024),
  preview: previewPolicy,
});
type Scope = z.infer<typeof scopeSchema>;
export type Manifest = z.infer<typeof manifestSchema>;
type Operation = "bootstrap" | "put-evidence";
type Grant = { manifest: Manifest; operation: Operation; expires: number };

const digest = (data: string | Uint8Array) =>
  createHash("sha256").update(data).digest("hex");

// Local protocol oracle only. No hosted endpoint, durable authority or browser
// launcher. The trusted coordinator revalidates the live lease on every use.
export class LocalBroker {
  #grants = new Map<string, Grant>();
  #issued = new Map<string, number>();
  #now: () => number;
  #active: (scope: Readonly<Scope>) => boolean;
  constructor(active: (scope: Readonly<Scope>) => boolean, now = Date.now) {
    this.#active = active;
    this.#now = now;
  }
  #mint(manifest: Manifest, operation: Operation) {
    const token = randomBytes(32).toString("base64url");
    const expires = Math.min(manifest.deadline, this.#now() + 30_000);
    this.#grants.set(digest(token), { manifest, operation, expires });
    return token;
  }
  // Only the trusted launcher calls issue. It writes the returned opaque
  // value to a single-use provisioning channel, never to user data or logs.
  issue(input: Manifest) {
    const parsed = manifestSchema.safeParse(input);
    this.sweep();
    if (!parsed.success || this.#issued.size >= 256)
      throw Error("Attempt denied");
    const manifest = parsed.data;
    const lifetime = manifest.deadline - this.#now();
    if (lifetime <= 0 || lifetime > 600_000 || !this.#active(manifest))
      throw Error("Attempt denied");
    // Retain consumed and revoked attempt IDs until the hard deadline.
    const key = `${manifest.attempt}/${manifest.side}`;
    if (this.#issued.has(key)) throw Error("Attempt already issued");
    this.#issued.set(key, manifest.deadline);
    return this.#mint(manifest, "bootstrap");
  }
  #consume(token: string, input: Scope, operation: Operation) {
    if (typeof token !== "string" || token.length !== 43)
      throw Error("Capability denied");
    const key = digest(token),
      grant = this.#grants.get(key);
    if (!grant) throw Error("Capability denied");
    // Synchronous deletion before checking scope or returning data ensures
    // duplicate exchanges cannot race. Failed use burns the token.
    this.#grants.delete(key);
    const scope = scopeSchema.safeParse(input);
    if (
      !scope.success ||
      grant.operation !== operation ||
      this.#now() >= grant.expires ||
      !Object.entries(scope.data).every(
        ([key, value]) => grant.manifest[key as keyof Scope] === value,
      ) ||
      !this.#active(scope.data)
    )
      throw Error("Capability denied");
    return grant.manifest;
  }
  exchange(bootstrap: string, scope: Scope) {
    const manifest = this.#consume(bootstrap, scope, "bootstrap");
    return {
      manifest: structuredClone(manifest),
      upload: this.#mint(manifest, "put-evidence"),
    };
  }
  // Record an integrity receipt only. No customer bytes are persisted.
  acknowledge(upload: string, scope: Scope, bytes: Uint8Array) {
    const manifest = this.#consume(upload, scope, "put-evidence");
    if (
      !(bytes instanceof Uint8Array) ||
      bytes.byteLength === 0 ||
      bytes.byteLength > manifest.maxBytes
    )
      throw Error("Evidence rejected");
    return {
      attempt: manifest.attempt,
      side: manifest.side,
      fence: manifest.fence,
      size: bytes.byteLength,
      sha256: digest(bytes),
    };
  }
  revoke(attempt: string) {
    for (const [key, grant] of this.#grants)
      if (grant.manifest.attempt === attempt) this.#grants.delete(key);
  }
  sweep() {
    for (const [key, deadline] of this.#issued)
      if (deadline <= this.#now()) this.#issued.delete(key);
    const before = this.#grants.size;
    for (const [key, grant] of this.#grants)
      if (grant.expires <= this.#now() || !this.#active(grant.manifest))
        this.#grants.delete(key);
    return before - this.#grants.size;
  }
}
