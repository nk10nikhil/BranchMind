import { readFile } from "node:fs/promises";
import { stripTypeScriptTypes } from "node:module";
import { createHash } from "node:crypto";
import { zipSync, strToU8 } from "fflate";
import { bundleFiles } from "../codegen/index.ts";
import { stepsOf } from "../diff/confirm.ts";
import type { Report } from "../replay/analyze.ts";

async function resource(name: string) {
  return readFile(new URL(name, import.meta.url), "utf8");
}
export async function template() {
  const [markup, css, source] = await Promise.all(
    ["./report.html", "./style.css", "./client.ts"].map(resource),
  );
  if (!markup || !css || !source) throw Error("Report resources missing");
  const js = stripTypeScriptTypes(source);
  const hash = (v: string) => createHash("sha256").update(v).digest("base64");
  return markup
    .replace("CSS_HASH", hash(css))
    .replace("JS_HASH", hash(js))
    .replace(/\s*\/\* STYLE_TOKEN \*\/\s*/, () => css)
    .replace(/\s*CODE_TOKEN;?\s*/, () => js);
}
export async function render(report: Report, id: string) {
  let archive = "";
  const f = report.finding;
  if (f?.classification === "confirmed" && f.diff.expected) {
    const files = await bundleFiles(
      stepsOf(f.minimal),
      f.diff.expected.id,
      report.seed,
    );
    archive = Buffer.from(
      zipSync(
        Object.fromEntries(
          Object.entries(files).map(([path, data]) => [path, strToU8(data)]),
        ),
      ),
    ).toString("base64");
  }
  const encoded = Buffer.from(JSON.stringify({ report, id, archive })).toString(
    "base64",
  );
  return (await template()).replace("DATA_TOKEN", encoded);
}
export function junit(report: Report) {
  const verdict = report.classification;
  const outcome =
    verdict === "confirmed"
      ? '<failure message="Submitted entity changed"/>'
      : verdict === "passed"
        ? ""
        : '<error message="Inconclusive comparison"/>';
  return `<testsuite name="BranchMind" tests="1" failures="${Number(verdict === "confirmed")}" errors="${Number(verdict !== "passed" && verdict !== "confirmed")}" time="${report.ms / 1000}"><testcase name="Selection invariant">${outcome}</testcase></testsuite>`;
}
