import { z } from "zod";
import { dataset, inputLabel } from "../../fixtures/combobox/server.ts";

const field = { role: z.literal("combobox"), name: z.literal(inputLabel) };
const query = z.enum(dataset.records.map((item) => item.query));
const pendingId = z
  .string()
  .max(64)
  .refine((id) => {
    const [value, occurrence, extra] = id.split("#");
    return (
      extra === undefined &&
      query.safeParse(value).success &&
      /^[1-9]\d?$/.test(occurrence ?? "")
    );
  });

// Only allow synthetic fixture values. Page contents never become source code.
export const actionSchema = z.union([
  z.strictObject({ kind: z.literal("fill"), ...field, value: query }),
  z.strictObject({ kind: z.enum(["focus", "clear", "click"]), ...field }),
  z.strictObject({
    kind: z.enum(["focus", "click"]),
    role: z.literal("option"),
    name: z.enum(dataset.records.map((item) => item.label)),
  }),
  z.strictObject({ kind: z.literal("release"), id: pendingId }),
  z.strictObject({ kind: z.literal("tick"), ms: z.int().min(1).max(60000) }),
  z.strictObject({
    kind: z.literal("key"),
    key: z.enum([
      "Tab",
      "Shift+Tab",
      "Enter",
      "Space",
      "ArrowDown",
      "ArrowUp",
      "Escape",
    ]),
  }),
]);

export const manifestSchema = z.strictObject({
  version: z.literal(1),
  seed: z.int().min(0).max(0xffffffff),
  expectedId: z.enum(dataset.records.map((item) => item.id)),
  steps: z.array(actionSchema).min(1).max(64),
});
