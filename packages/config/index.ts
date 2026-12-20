import { readFile, stat } from "node:fs/promises";
import { z } from "zod";
import { local } from "../scheduler-browser/session.ts";
const slug = z.string().regex(/^[a-zA-Z0-9_-]{1,64}$/);
const bounded = (max: number) => z.int().min(1).max(max);
const origin = z
  .string()
  .max(40)
  .regex(/^http:\/\/127\.0\.0\.1:[1-9]\d{0,4}$/);
export const schema = z.strictObject({
  version: z.literal(1),
  mode: z.literal("local"),
  project: slug,
  base: origin,
  candidate: origin,
  startPath: z.literal("/address"),
  dataset: z.literal("address-v1"),
  seed: z.int().min(0).max(2147483647),
  browser: z.literal("chromium"),
  allowedPaths: z.tuple([
    z.literal("/address"),
    z.literal("/api/search"),
    z.literal("/api/selection"),
  ]),
  inputs: z.tuple([
    z.strictObject({
      role: z.literal("combobox"),
      name: z.literal("City"),
      values: z
        .array(z.enum(["de", "del"]))
        .min(1)
        .max(2),
    }),
  ]),
  timing: z.strictObject({
    profile: z.literal("paired-response-order"),
    fixtureSet: z.literal("address-v1"),
  }),
  budgets: z.strictObject({
    depth: bounded(8),
    states: bounded(250),
    transitions: bounded(1500),
    schedulesPerPrefix: bounded(4),
    wallSeconds: bounded(600),
    evidenceMiB: bounded(100),
  }),
  confirmation: z.strictObject({ attempts: z.literal(3) }),
  rules: z.tuple([
    z.strictObject({
      id: slug,
      kind: z.literal("selectedEntityMatchesBaseline"),
      sink: z.literal("city-selection"),
    }),
  ]),
  privacy: z.strictObject({
    screenshots: z.literal(false),
    rawBodies: z.literal(false),
  }),
});
export type Config = z.infer<typeof schema>;
export function parseConfig(value: unknown) {
  const c = schema.parse(value);
  if (
    local(c.base) === local(c.candidate) ||
    new Set(c.inputs[0].values).size !== c.inputs[0].values.length
  )
    throw Error("Non-distinct origins or values");
  return c;
}
export async function config(path: string) {
  const info = await stat(path);
  if (!info.isFile() || info.size > 16384)
    throw Error("Expected a JSON file under 16 KiB");
  return parseConfig(JSON.parse(await readFile(path, "utf8")));
}
export const defaults = parseConfig({
  version: 1,
  mode: "local",
  project: "address-demo",
  base: "http://127.0.0.1:4173",
  candidate: "http://127.0.0.1:4174",
  startPath: "/address",
  dataset: "address-v1",
  seed: 42,
  browser: "chromium",
  allowedPaths: ["/address", "/api/search", "/api/selection"],
  inputs: [{ role: "combobox", name: "City", values: ["de", "del"] }],
  timing: { profile: "paired-response-order", fixtureSet: "address-v1" },
  budgets: {
    depth: 8,
    states: 250,
    transitions: 1500,
    schedulesPerPrefix: 4,
    wallSeconds: 600,
    evidenceMiB: 100,
  },
  confirmation: { attempts: 3 },
  rules: [
    {
      id: "selected-city",
      kind: "selectedEntityMatchesBaseline",
      sink: "city-selection",
    },
  ],
  privacy: { screenshots: false, rawBodies: false },
});
export const configSchema = z.toJSONSchema(schema);
