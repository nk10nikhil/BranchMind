import { strToU8, zipSync } from "fflate";
import { z } from "zod";
const finding = z.object({
  diff: z.object({ expected: z.object({ id: z.string() }) }),
  minimal: z.object({
    base: z
      .array(z.object({ action: z.unknown() }))
      .min(1)
      .max(9),
  }),
});
const schema = z.object({
  version: z.literal(1),
  engine: z.literal("0.1.0"),
  dataset: z.literal("address-v1"),
  seed: z.int(),
  classification: z.string(),
  finding: finding.nullable(),
});
function base64(bytes: Uint8Array) {
  let binary = "";
  for (let i = 0; i < bytes.length; i += 4096)
    binary += String.fromCharCode(...bytes.subarray(i, i + 4096));
  return btoa(binary);
}
export async function downloadReport(report: unknown, id: string) {
  const summary = schema.parse(report);
  const assets = await fetch("/replay.json", { cache: "no-store" });
  if (!assets.ok)
    throw Error("Rebuild the web app to restore report templates.");
  const {
    template,
    files,
  }: { template: string; files: Record<string, string> } = await assets.json();
  let archive = "";
  if (summary.classification === "confirmed" && summary.finding) {
    const manifest = {
      version: 1,
      steps: summary.finding.minimal.base.slice(1).map((f) => f.action),
      expectedId: summary.finding.diff.expected.id,
      seed: summary.seed,
    };
    files["manifest.json"] = JSON.stringify(manifest, null, 2) + "\n";
    archive = base64(
      zipSync(
        Object.fromEntries(
          Object.entries(files).map(([name, body]) => [name, strToU8(body)]),
        ),
      ),
    );
  }
  const encoded = base64(strToU8(JSON.stringify({ report, id, archive })));
  const file = new Blob([template.replace("DATA_TOKEN", encoded)], {
    type: "text/html",
  });
  const link = document.createElement("a");
  link.href = URL.createObjectURL(file);
  link.download = "branchmind-report.html";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 30000);
}
