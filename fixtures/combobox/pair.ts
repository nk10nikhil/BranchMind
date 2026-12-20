import {
  serve,
  dataset,
  documentFor,
  variants,
  type Variant,
} from "./server.ts";
import type { Targets } from "../../packages/replay/pair.ts";
export const approved = variants.map(documentFor);
export async function fixturePair<T>(
  candidate: Variant,
  run: (targets: Targets) => Promise<T>,
) {
  const a = await serve("base");
  try {
    const b = await serve(candidate);
    try {
      return await run({
        base: a.origin,
        candidate: b.origin,
        data: dataset,
        documents: [documentFor("base"), documentFor(candidate)],
      });
    } finally {
      await b.close();
    }
  } finally {
    await a.close();
  }
}
