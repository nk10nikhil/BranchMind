import { BlockList, isIP } from "node:net";
import { z } from "zod";

function canonicalOrigin(value: string) {
  if (!/^https:\/\/[a-z0-9.-]+$/.test(value)) return false;
  const host = value.slice(8);
  const labels = host.split(".");
  return (
    labels.length >= 2 &&
    labels.every((label) =>
      /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label),
    ) &&
    /^[a-z]{2,63}$/.test(labels.at(-1) ?? "") &&
    !/(?:^|\.)(?:local|localhost|internal|home|arpa|onion)$/.test(host)
  );
}

// Supplied by a trusted coordinator after checking project ownership and
// deployment provenance. The browser cannot choose this policy.
export const previewPolicy = z.strictObject({
  origin: z.string().max(261).refine(canonicalOrigin),
  revision: z.string().regex(/^[a-f0-9]{40}$/),
  paths: z
    .array(
      z
        .string()
        .max(256)
        .regex(/^\/(?:[A-Za-z0-9_-]+\/)*[A-Za-z0-9_-]*$/),
    )
    .min(1)
    .max(32),
});

type Preview = z.infer<typeof previewPolicy>;
type ResolveAll = (
  hostname: string,
  signal: AbortSignal,
) => Promise<readonly string[]>;

// Conservatively exclude special-purpose space, including documentation,
// NAT64 and IPv4-mapped literals. Use the IANA registries when updating.
const reserved = new BlockList();
for (const [network, prefix] of [
  ["0.0.0.0", 8],
  ["10.0.0.0", 8],
  ["100.64.0.0", 10],
  ["127.0.0.0", 8],
  ["169.254.0.0", 16],
  ["172.16.0.0", 12],
  ["192.0.0.0", 24],
  ["192.0.2.0", 24],
  ["192.31.196.0", 24],
  ["192.52.193.0", 24],
  ["192.88.99.0", 24],
  ["192.168.0.0", 16],
  ["192.175.48.0", 24],
  ["198.18.0.0", 15],
  ["198.51.100.0", 24],
  ["203.0.113.0", 24],
  ["224.0.0.0", 3],
] as const)
  reserved.addSubnet(network, prefix, "ipv4");
const globalV6 = new BlockList();
globalV6.addSubnet("2000::", 3, "ipv6");
for (const [network, prefix] of [
  ["2001::", 23],
  ["2001:db8::", 32],
  ["2002::", 16],
  ["2620:4f:8000::", 48],
  ["3fff::", 20],
] as const)
  reserved.addSubnet(network, prefix, "ipv6");

function routable(address: string) {
  if (address.includes("%")) return false;
  if (isIP(address) === 4) return !reserved.check(address, "ipv4");
  return (
    isIP(address) === 6 &&
    globalV6.check(address, "ipv6") &&
    !reserved.check(address, "ipv6")
  );
}

// One decision per connection, including each redirect. An eventual gateway
// must dial this literal IP once and verify TLS against servername, never
// resolve the name again. This function does not open a socket.
export async function authorizeConnection(
  policy: Preview,
  target: string,
  resolveAll: ResolveAll,
  signal: AbortSignal,
) {
  signal.throwIfAborted();
  const approved = previewPolicy.safeParse(policy);
  if (
    !approved.success ||
    !approved.data.paths.some((path) => target === approved.data.origin + path)
  )
    throw Error("Destination denied");
  const servername = new URL(target).hostname;
  const answers = await resolveAll(servername, signal);
  signal.throwIfAborted();
  const address = answers[0];
  if (!address || answers.length > 32 || !answers.every(routable))
    throw Error("Destination denied");
  return { address, port: 443, servername, rejectUnauthorized: true } as const;
}
