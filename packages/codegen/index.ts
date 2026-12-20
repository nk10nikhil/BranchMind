import { mkdir, readFile, realpath, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import type { Action } from "../contracts/model.ts";
import { manifestSchema } from "./manifest.ts";

const runtime = [
  "fixtures/combobox/server.ts",
  "packages/contracts/model.ts",
  "packages/codegen/manifest.ts",
  "packages/scheduler-browser/session.ts",
  "packages/snapshot/read.ts",
  ".node-version",
];
const source = (file: string) =>
  readFile(new URL(`../../${file}`, import.meta.url), "utf8");
const json = (value: unknown) => `${JSON.stringify(value, null, 2)}\n`;

type Dependency = {
  version: string;
  integrity: string;
  dev?: boolean;
  resolved: string;
  dependencies?: Record<string, string>;
  optionalDependencies?: Record<string, string>;
};

// Copy only the closed set of frozen dependencies required by the test.
async function dependencyFiles() {
  const locked: Record<string, Dependency> = JSON.parse(
    await source("package-lock.json"),
  ).packages;
  const packages: Record<string, Dependency> = {};
  function include(name: string) {
    const key = `node_modules/${name}`;
    const pkg = locked[key];
    if (
      !pkg?.integrity ||
      !pkg.resolved.startsWith("https://registry.npmjs.org/")
    )
      throw Error("Missing pinned export dependency");
    if (!packages[key]) {
      delete pkg.dev;
      packages[key] = pkg;
      for (const dep of Object.keys({
        ...pkg.dependencies,
        ...pkg.optionalDependencies,
      }))
        include(dep);
    }
    return pkg.version;
  }
  const dependencies = Object.fromEntries(
    ["@playwright/test", "@types/node", "playwright", "typescript", "zod"].map(
      (name) => [name, include(name)],
    ),
  );
  const project = {
    name: "branchmind-reproduction",
    version: "1.0.0",
    dependencies,
  };
  return {
    "package.json": json({
      ...project,
      private: true,
      type: "module",
      scripts: {
        test: "playwright test regression.spec.ts --workers=1 --retries=0",
      },
    }),
    "package-lock.json": json({
      name: project.name,
      version: project.version,
      lockfileVersion: 3,
      requires: true,
      packages: { "": project, ...packages },
    }),
  };
}

export async function bundleFiles(
  steps: Action[],
  expectedId: string,
  seed: number,
): Promise<Record<string, string>> {
  const manifest = manifestSchema.safeParse({
    version: 1,
    steps,
    expectedId,
    seed,
  });
  if (!manifest.success) throw Error("Invalid synthetic reproduction");
  return { ...(await templateFiles()), "manifest.json": json(manifest.data) };
}
export async function templateFiles() {
  const files: Record<string, string> = {
    ...(await dependencyFiles()),
    "tsconfig.json": json({
      compilerOptions: JSON.parse(await source("tsconfig.json"))
        .compilerOptions,
      include: ["**/*.ts"],
    }),
    "regression.spec.ts": await source(
      "packages/codegen/regression.spec.template",
    ),
    "README.md": await source("packages/codegen/README.template"),
  };
  for (const path of runtime) files[path] = await source(path);
  return files;
}

export async function exportBundle(
  dir: string,
  steps: Action[],
  expectedId: string,
  seed: number,
) {
  const destination = resolve(dir);
  const parent = dirname(destination);
  if ((await realpath(parent)) !== parent)
    throw Error("Choose an export parent without symlinks");
  const files = await bundleFiles(steps, expectedId, seed);
  await mkdir(destination, { mode: 0o700 });
  for (const [name, content] of Object.entries(files)) {
    const file = join(destination, name);
    await mkdir(dirname(file), { recursive: true, mode: 0o700 });
    await writeFile(file, content, { flag: "wx", mode: 0o600 });
  }
}
