import { mkdir, writeFile } from "node:fs/promises";
import { template } from "../packages/report-ui/render.ts";
import { templateFiles } from "../packages/codegen/index.ts";
await mkdir("apps/web/public", { recursive: true });
await writeFile(
  "apps/web/public/replay.json",
  JSON.stringify({ template: await template(), files: await templateFiles() }),
);
