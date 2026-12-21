// Local-only release rehearsal. No issuer, registry credentials or persistent
// signing key. The verifier's revision and signer pin come from its caller.
import { execFileSync } from "node:child_process";
import {
  createHash,
  createPublicKey,
  generateKeyPairSync,
  sign,
  verify,
} from "node:crypto";
import {
  closeSync,
  constants,
  fstatSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  readSync,
  readdirSync,
  realpathSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { join, resolve } from "node:path";
import { tmpdir } from "node:os";

const maxBytes = 32 * 1024 * 1024;
const sha = (data: Buffer) => createHash("sha256").update(data).digest("hex");
const serialize = (data: unknown) =>
  Buffer.from(`${JSON.stringify(data, null, 2)}\n`);
const sources = {
  "engine.tar": [
    ".node-version",
    "package.json",
    "package-lock.json",
    "tsconfig.json",
    "config.schema.json",
    "apps/cli",
    "fixtures",
    "packages",
    "workers/browser",
    "branchmind",
  ],
  "web.tar": ["apps/web", "scripts/web-assets.ts"],
  "control.tar": ["services/control", "db"],
  "infrastructure.tar": ["infra", ".dockerignore", ".github/workflows"],
};
const locks = [
  ".node-version",
  "package.json",
  "package-lock.json",
  "apps/web/package.json",
  "apps/web/package-lock.json",
  "services/control/go.mod",
  "services/control/go.sum",
  "infra/images/Dockerfile",
  "infra/terraform/production/.terraform.lock.hcl",
  "infra/terraform/staging/.terraform.lock.hcl",
  "infra/terraform/platform-test/.terraform.lock.hcl",
];

function command(
  tool: "git" | "npm" | "go",
  args: string[],
  cwd: string,
  home: string,
) {
  return execFileSync(tool, args, {
    cwd,
    timeout: 15000,
    maxBuffer: maxBytes,
    stdio: ["ignore", "pipe", "pipe"],
    env: {
      PATH: process.env.PATH,
      HOME: home,
      LC_ALL: "C",
      TZ: "UTC",
      GIT_NO_REPLACE_OBJECTS: "1",
      GIT_NO_LAZY_FETCH: "1",
      GIT_TERMINAL_PROMPT: "0",
      GIT_CONFIG_NOSYSTEM: "1",
      GOENV: "off",
      GOWORK: "off",
      GOTOOLCHAIN: "local",
      GOPROXY: "off",
      npm_config_offline: "true",
      npm_config_ignore_scripts: "true",
      npm_config_update_notifier: "false",
      npm_config_audit: "false",
    },
  });
}

type BlobReader = (path: string) => Buffer;
function sbom(name: "engine" | "web", tmp: string, read: BlobReader) {
  const cwd = join(tmp, name);
  mkdirSync(cwd);
  for (const file of ["package.json", "package-lock.json"]) {
    writeFileSync(
      join(cwd, file),
      read(name === "web" ? `apps/web/${file}` : file),
    );
  }
  const bom = JSON.parse(
    command(
      "npm",
      [
        "sbom",
        "--offline",
        "--ignore-scripts",
        "--package-lock-only",
        "--sbom-format=cyclonedx",
      ],
      cwd,
      tmp,
    ).toString(),
  );
  if (
    bom.bomFormat !== "CycloneDX" ||
    !Array.isArray(bom.components) ||
    !bom.components.length
  )
    throw Error("Missing package inventory");
  // These two optional fields are regenerated on every npm invocation.
  delete bom.serialNumber;
  delete bom.metadata.timestamp;
  return serialize(bom);
}

function goInventory(tmp: string, read: BlobReader) {
  writeFileSync(join(tmp, "go.mod"), read("services/control/go.mod"));
  const mod = JSON.parse(
    command("go", ["mod", "edit", "-json"], tmp, tmp).toString(),
  );
  if (mod.Replace?.length || mod.Exclude?.length || !mod.Require?.length)
    throw Error("Unsupported module graph");
  const sums = new Map(
    read("services/control/go.sum")
      .toString()
      .trim()
      .split("\n")
      .map((line) => {
        const [name, version, sum] = line.split(" ");
        return [`${name} ${version}`, sum];
      }),
  );
  const requires = mod.Require.map(
    (r: { Path: string; Version: string; Indirect?: boolean }) => {
      const sum = sums.get(`${r.Path} ${r.Version}`);
      if (!sum?.startsWith("h1:")) throw Error("Missing module checksum");
      return { path: r.Path, version: r.Version, indirect: !!r.Indirect, sum };
    },
  );
  return serialize({ module: mod.Module.Path, go: mod.Go, requires });
}

// Each input comes from a trusted local build record, never from the signed
// statement under verification. Preserve role identity across argument order.
const roles = ["api", "cli", "coordinator", "migrate", "web", "worker"];
function imageSet(items: readonly string[]) {
  const images = new Map<string, { id: string; config: string }>();
  const ids = new Set<string>();
  const configs = new Set<string>();
  for (const item of items) {
    const [, role, id, config] =
      /^([a-z]+)=(sha256:[0-9a-f]{64})@(sha256:[0-9a-f]{64})$/.exec(item) ?? [];
    if (
      !role ||
      !id ||
      !config ||
      !roles.includes(role) ||
      images.has(role) ||
      ids.has(id) ||
      configs.has(config)
    )
      throw Error("Invalid local image set");
    images.set(role, { id, config });
    ids.add(id);
    configs.add(config);
  }
  if (images.size !== roles.length) throw Error("Incomplete local image set");
  return Object.fromEntries(roles.map((role) => [role, images.get(role)]));
}

function derive(revision: string, images?: readonly string[]) {
  const dockerImages = images ? imageSet(images) : undefined;
  if (!/^[0-9a-f]{40}$/.test(revision)) throw Error("Expected a full revision");
  const tmp = mkdtempSync(join(tmpdir(), "bm-provenance-"));
  try {
    const git = (...args: string[]) => command("git", args, process.cwd(), tmp);
    if (git("cat-file", "-t", revision).toString().trim() !== "commit")
      throw Error("Invalid revision");
    const read = (path: string) =>
      git("cat-file", "blob", `${revision}:${path}`);
    if (process.versions.node !== read(".node-version").toString().trim())
      throw Error("Unexpected Node version");
    const inputs: Record<string, string> = Object.fromEntries(
      locks.map((name) => [name, sha(read(name))]),
    );
    const files = new Map<string, Buffer>();
    for (const [name, paths] of Object.entries(sources)) {
      files.set(name, git("archive", "--format=tar", revision, "--", ...paths));
    }
    files.set("engine.cdx.json", sbom("engine", tmp, read));
    files.set("web.cdx.json", sbom("web", tmp, read));
    files.set("control.modules.json", goInventory(tmp, read));
    const statement = {
      version: dockerImages ? 2 : 1,
      mode: "local-rehearsal",
      ...(dockerImages ? { dockerImages } : {}),
      revision,
      inputs,
      digest: "sha256",
      artifacts: Object.fromEntries(
        [...files].map(([name, file]) => [name, sha(file)]),
      ),
    };
    return { files, statement };
  } finally {
    rmSync(tmp, { recursive: true });
  }
}

function checkDirectory(directory: string) {
  if (realpathSync(directory) !== resolve(directory))
    throw Error("Unexpected directory symlink");
}

export function buildRehearsal(
  revision: string,
  directory: string,
  images?: readonly string[],
) {
  const { files, statement } = derive(revision, images);
  const { privateKey, publicKey } = generateKeyPairSync("ed25519");
  const der = publicKey.export({ type: "spki", format: "der" });
  const data = serialize(statement);
  files.set("statement.json", data);
  files.set("signer.der", der);
  files.set("statement.sig", sign(null, data, privateKey));
  checkDirectory(resolve(directory, ".."));
  mkdirSync(directory, { mode: 0o700 });
  for (const [name, bytes] of files)
    writeFileSync(join(directory, name), bytes, { flag: "wx", mode: 0o400 });
  return { signer: sha(der), statement };
}

function bounded(directory: string, name: string, limit: number) {
  const fd = openSync(
    join(directory, name),
    constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK,
  );
  try {
    const stat = fstatSync(fd);
    if (!stat.isFile() || stat.size > limit) throw Error("Invalid artifact");
    // Keep allocation bounded even if a writer grows the file after fstat.
    const bytes = Buffer.alloc(stat.size);
    let offset = 0;
    while (offset < stat.size) {
      const count = readSync(fd, bytes, offset, stat.size - offset, null);
      if (!count) throw Error("Truncated artifact");
      offset += count;
    }
    if (readSync(fd, Buffer.alloc(1), 0, 1, null))
      throw Error("Oversized artifact");
    return bytes;
  } finally {
    closeSync(fd);
  }
}

export function verifyRehearsal(
  revision: string,
  directory: string,
  signer: string,
  images?: readonly string[],
) {
  checkDirectory(directory);
  const der = bounded(directory, "signer.der", 128);
  if (sha(der) !== signer) throw Error("Untrusted signer");
  const key = createPublicKey({ key: der, type: "spki", format: "der" });
  const data = bounded(directory, "statement.json", 16384);
  if (
    key.asymmetricKeyType !== "ed25519" ||
    !verify(null, data, key, bounded(directory, "statement.sig", 64))
  )
    throw Error("Invalid signature");
  if (JSON.parse(data.toString()).revision !== revision)
    throw Error("Wrong revision");
  // Expected names and hashes always come from local code and reviewed Git
  // objects. The signed document never supplies a path or command.
  const { statement, files } = derive(revision, images);
  if (
    !serialize(statement).equals(data) ||
    readdirSync(directory).length !== files.size + 3
  )
    throw Error("Unexpected artifact set");
  for (const [name, expected] of files) {
    if (!expected.equals(bounded(directory, name, expected.length)))
      throw Error("Altered artifact");
  }
  return { signer, statement };
}

if (import.meta.main) {
  const [action, revision, directory, ...args] = process.argv.slice(2);
  try {
    if (!revision || !directory) throw Error();
    const signer = args[0];
    if (action === "build" && !args.length)
      console.log(JSON.stringify(buildRehearsal(revision, directory)));
    else if (action === "verify" && signer && args.length === 1)
      console.log(JSON.stringify(verifyRehearsal(revision, directory, signer)));
    else if (action === "build-images")
      console.log(JSON.stringify(buildRehearsal(revision, directory, args)));
    else if (action === "verify-images" && signer)
      console.log(
        JSON.stringify(
          verifyRehearsal(revision, directory, signer, args.slice(1)),
        ),
      );
    else throw Error();
  } catch {
    process.exitCode = 1;
    console.error(
      "Local provenance check failed. Check the reviewed SHA, signer pin, artifact directory and pinned offline tools.",
    );
  }
}
