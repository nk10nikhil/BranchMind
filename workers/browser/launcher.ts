import { randomUUID } from "node:crypto";
import { z } from "zod";
import type { LocalBroker } from "./broker.ts";
import { previewPolicy } from "./egress.ts";

const allocation = z.strictObject({
  version: z.literal(1),
  id: z.uuid(),
  org: z.uuid(),
  job: z.uuid(),
  attempt: z.uuid(),
  fence: z.int().positive(),
  deadline: z.int().positive(),
});
const pair = allocation.omit({ id: true }).extend({
  maxBytes: z
    .int()
    .min(2)
    .max(100 * 1024 * 1024),
  base: previewPolicy,
  candidate: previewPolicy,
});
const resourceID = z.string().regex(/^[a-zA-Z0-9_-]{1,128}$/);
const guest = z.strictObject({
  ticket: z.uuid(),
  side: z.enum(["base", "candidate"]),
  vm: resourceID,
  volume: resourceID,
});
export type Pair = z.infer<typeof pair>;
export type Ticket = Readonly<z.infer<typeof allocation>>;
export type Guest = Readonly<z.infer<typeof guest>>;

// Admission policy is trusted configuration, never part of the job input.
const isolation = {
  metadata: false,
  instanceRole: false,
  inbound: false,
  network: "isolated",
  encryptedBootstrap: true,
  deleteOnTermination: true,
  chromiumSandbox: true,
  privileged: false,
  readOnlyRoot: true,
  cpu: 2,
  memoryMiB: 4096,
  tmpMiB: 512,
  pids: 512,
} as const;
type Policy = Readonly<typeof isolation & { image: string }>;

// Contract only. No cloud provider is enabled. The adapter must atomically
// reserve both sides under a shared ceiling and reject duplicate attempts.
// dispose must fence even an ambiguous create, delete both guests and volumes,
// and release the reservation only after confirming deletion.
export interface Fleet {
  reserve(
    ticket: Ticket,
    maxPairs: number,
    signal: AbortSignal,
  ): Promise<boolean>;
  prepare(
    ticket: Ticket,
    side: Guest["side"],
    policy: Policy,
    signal: AbortSignal,
  ): Promise<Guest>;
  provision(
    ticket: Ticket,
    guest: Guest,
    bootstrap: string,
    signal: AbortSignal,
  ): Promise<void>;
  wait(ticket: Ticket, signal: AbortSignal): Promise<void>;
  dispose(ticket: Ticket, signal: AbortSignal): Promise<void>;
  list(signal: AbortSignal): Promise<readonly Ticket[]>;
}

async function bounded<T>(
  ms: number,
  action: (signal: AbortSignal) => Promise<T>,
  cancel?: AbortSignal,
) {
  const timer = new AbortController();
  const signal = cancel
    ? AbortSignal.any([cancel, timer.signal])
    : timer.signal;
  const alarm = setTimeout(() => timer.abort(), ms);
  const stop = Promise.withResolvers<never>();
  const abort = () => stop.reject(Error("Stopped"));
  try {
    signal.throwIfAborted();
    signal.addEventListener("abort", abort, { once: true });
    return await Promise.race([stop.promise, action(signal)]);
  } finally {
    clearTimeout(alarm);
    signal.removeEventListener("abort", abort);
  }
}

async function dispose(fleet: Fleet, ticket: Ticket) {
  try {
    await bounded(2000, (signal) => fleet.dispose(ticket, signal));
  } catch {
    throw Error("Cleanup incomplete");
  }
}

type Config = {
  fleet: Fleet;
  broker: LocalBroker;
  active: (ticket: Ticket) => boolean;
  maxPairs: number;
  image: string;
};

export class LocalLauncher {
  #config: Readonly<Config>;
  #inFlight = 0;
  constructor(config: Config) {
    if (
      !Number.isInteger(config.maxPairs) ||
      config.maxPairs < 1 ||
      config.maxPairs > 128 ||
      !/^sha256:[0-9a-f]{64}$/.test(config.image)
    )
      throw Error("Launch denied");
    this.#config = Object.freeze({ ...config });
  }
  // Successful return only confirms disposal after trusted coordinator
  // completion. The guest cannot establish the product verdict.
  async run(input: Pair, cancel?: AbortSignal) {
    const parsed = pair.safeParse(input);
    const { fleet, broker, maxPairs, image, active } = this.#config;
    if (!parsed.success || this.#inFlight >= maxPairs)
      throw Error("Launch denied");
    const { base, candidate, maxBytes, ...scope } = parsed.data;
    const ms = scope.deadline - Date.now();
    if (ms <= 0 || ms > 600000) throw Error("Launch denied");
    if (cancel?.aborted) throw Error("Attempt cancelled");
    const ticket = Object.freeze({ ...scope, id: randomUUID() });
    let current: boolean;
    try {
      current = active(ticket);
    } catch {
      throw Error("Launch denied");
    }
    if (current !== true) throw Error("Launch denied");
    const policy = Object.freeze({ ...isolation, image });
    let refused = false,
      issued = false;
    const revoke = () => {
      if (issued) broker.revoke(scope.attempt);
    };
    cancel?.addEventListener("abort", revoke, { once: true });
    this.#inFlight++;
    try {
      await bounded(
        ms,
        async (signal) => {
          const check = () => {
            signal.throwIfAborted();
            if (Date.now() >= scope.deadline) throw Error("Attempt expired");
            if (active(ticket) !== true) throw Error("Lease lost");
          };
          const accepted = await fleet.reserve(ticket, maxPairs, signal);
          check();
          if (accepted === false) {
            refused = true;
            throw Error("Launch denied");
          }
          if (accepted !== true) throw Error("Invalid admission");
          const prepare = async (side: Guest["side"]) => {
            check();
            const result = guest.parse(
              await fleet.prepare(ticket, side, policy, signal),
            );
            check();
            if (result.ticket !== ticket.id || result.side !== side)
              throw Error("Invalid allocation");
            return Object.freeze(result);
          };
          const left = await prepare("base");
          const right = await prepare("candidate");
          if (left.vm === right.vm || left.volume === right.volume)
            throw Error("Shared allocation");
          const half = Math.floor(maxBytes / 2);
          for (const target of [left, right]) {
            check();
            const token = broker.issue({
              ...scope,
              side: target.side,
              maxBytes: target.side === "base" ? half : maxBytes - half,
              preview: target.side === "base" ? base : candidate,
            });
            issued = true;
            check();
            await fleet.provision(ticket, target, token, signal);
          }
          check();
          await fleet.wait(ticket, signal);
          check();
        },
        cancel,
      );
    } catch {
      if (refused) throw Error("Launch denied");
      if (cancel?.aborted) throw Error("Attempt cancelled");
      if (Date.now() >= scope.deadline) throw Error("Attempt expired");
      throw Error("Provisioning failed");
    } finally {
      cancel?.removeEventListener("abort", revoke);
      revoke();
      try {
        if (!refused) await dispose(fleet, ticket);
      } finally {
        this.#inFlight--;
      }
    }
  }
}

// A trusted independent scheduler can run this after a launcher process dies.
// The provider must supply a complete scoped inventory including reservations
// and partial launches. Never take ownership from guest-provided identifiers.
export async function sweepOrphans(
  fleet: Fleet,
  broker: LocalBroker,
  active: (ticket: Ticket) => boolean,
) {
  try {
    const inventory = allocation
      .array()
      .max(128)
      .parse(await bounded(2000, (signal) => fleet.list(signal)));
    for (const key of ["id", "attempt"] as const)
      if (new Set(inventory.map((t) => t[key])).size !== inventory.length)
        throw Error("Ambiguous inventory");
    let failures = 0;
    const stale = inventory.filter((t) => {
      if (t.deadline <= Date.now()) return true;
      try {
        return !active(Object.freeze(t));
      } catch {
        // Preserve unknown allocations for reconciliation and continue killing
        // expired attempts even during an outage of the authority.
        failures++;
        return false;
      }
    });
    for (const t of stale) broker.revoke(t.attempt);
    for (let i = 0; i < stale.length; i += 4) {
      const results = await Promise.allSettled(
        stale.slice(i, i + 4).map((t) => dispose(fleet, t)),
      );
      failures += results.filter((r) => r.status === "rejected").length;
    }
    if (failures) throw Error("Disposal failed");
    return stale.length;
  } catch {
    throw Error("Cleanup incomplete");
  }
}
