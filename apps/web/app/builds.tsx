import { useState } from "react";
import type { Schema } from "./client";

type Builds = Schema["Environments"];
type Candidate = "headSha" | "fixedSha";

const finiteCoverage =
  "Distinct queries only. Submit after all responses settle, by click or keyboard.";
const generalCoverage =
  "Explore edits, clearing and navigation. The state limit can leave a clean build inconclusive.";

// Only advertised worker builds are admissible. Never forward form values
// or extra fields from the environment response as run configuration.
export function selectedBuilds(
  data: FormData,
  builds: Builds,
): Pick<Schema["RunInput"], "baseSha" | "headSha" | "scope"> {
  const candidate = data.get("environment");
  const scope = data.get("scope");
  if (candidate !== "headSha" && candidate !== "fixedSha")
    throw Error("Select the available fixture builds before starting.");
  if (scope !== "general" && scope !== "selection-v1")
    throw Error("Select an exploration scope before starting.");
  const pair = { baseSha: builds.baseSha, headSha: builds[candidate] };
  return scope === "selection-v1" ? { ...pair, scope } : pair;
}

function BuildIds({ pair }: { pair: Schema["Revisions"] }) {
  return (
    <>
      <dt>Base</dt>
      <dd>
        <code>{pair.baseSha}</code>
      </dd>
      <dt>Candidate</dt>
      <dd>
        <code>{pair.headSha}</code>
      </dd>
    </>
  );
}

export function Environment({ builds }: { builds: Builds }) {
  const [candidate, setCandidate] = useState<Candidate>();
  const [finite, setFinite] = useState(false);
  return (
    <>
      <fieldset className="environment">
        <legend>Local environment</legend>
        {(["headSha", "fixedSha"] as const).map((key) => (
          <label key={key}>
            <input
              type="radio"
              name="environment"
              value={key}
              checked={candidate === key}
              onChange={() => setCandidate(key)}
              required
            />
            Address search · base vs. {key === "headSha" ? "broken" : "fixed"}
          </label>
        ))}
        {candidate && (
          <dl className="builds" aria-live="polite">
            <BuildIds
              pair={{ baseSha: builds.baseSha, headSha: builds[candidate] }}
            />
          </dl>
        )}
      </fieldset>
      <label className="scope">
        Exploration scope
        <select
          name="scope"
          aria-describedby="coverage"
          onChange={(e) => setFinite(e.target.value === "selection-v1")}
        >
          <option value="general">General editing</option>
          <option value="selection-v1">Finite selection</option>
        </select>
      </label>
      <p className="coverage" id="coverage">
        {finite ? finiteCoverage : generalCoverage}
      </p>
      <p className="coverage">
        Chromium · Paired responses · address-v1 · Separate 127.0.0.1 ports · No
        screenshots or raw bodies
      </p>
    </>
  );
}

export function RunReceipt({ run }: { run: Schema["Run"] }) {
  return (
    <details className="receipt">
      <summary>Builds and run receipt</summary>
      <dl className="builds">
        <BuildIds pair={run} />
        <dt>Configuration · SHA-256</dt>
        <dd>
          <code>{run.configDigest}</code>
        </dd>
        <dt>Run ID</dt>
        <dd>
          <code>{run.id}</code>
        </dd>
        <dt>Settings</dt>
        <dd>
          Seed {run.seed} · Policy v{run.policyVersion} · {run.budget}s limit
        </dd>
        <dt>Exploration scope</dt>
        <dd>
          {run.operation === "replay"
            ? "Saved steps only"
            : run.scope === "selection-v1"
              ? `Finite selection · ${finiteCoverage}`
              : `General editing · ${generalCoverage}`}
        </dd>
      </dl>
    </details>
  );
}
