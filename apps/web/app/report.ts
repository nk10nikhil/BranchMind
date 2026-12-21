import { api, unwrap, type Schema } from "./client";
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
async function downloadReport(report: unknown, id: string) {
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

// Verify the exact response bytes before interpreting JSON or creating a file.
export async function verifiedDownload(
  run: Schema["Run"],
  header: { "X-Organization-ID": string },
) {
  const params = { header, path: { id: run.id } };
  const manifest = unwrap(await api.GET("/v1/runs/{id}/manifest", { params }));
  function mismatch(): never {
    throw Error(
      "Evidence verification failed. Refresh the run before downloading again.",
    );
  }
  if (
    manifest.version !== 1 ||
    manifest.runId !== run.id ||
    manifest.projectId !== run.projectId ||
    manifest.configDigest !== run.configDigest ||
    !run.reportId ||
    manifest.reportId !== run.reportId ||
    manifest.contentType !== "application/json" ||
    manifest.bytes < 1 ||
    manifest.bytes > 2097152
  )
    mismatch();
  const result = await api.GET("/v1/runs/{id}/report", {
    params,
    parseAs: "arrayBuffer",
  });
  const bytes = unwrap(result);
  if (
    bytes.byteLength !== manifest.bytes ||
    result.response.headers.get("content-type")?.split(";")[0] !==
      manifest.contentType
  )
    mismatch();
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
  const encoded = Array.from(digest, (value) =>
    value.toString(16).padStart(2, "0"),
  ).join("");
  if (
    encoded !== manifest.sha256 ||
    !(Date.parse(manifest.expiresAt) > Date.now())
  )
    mismatch();
  await downloadReport(
    JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes)),
    run.reportId,
  );
}
