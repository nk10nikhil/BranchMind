import type { Schema } from "./client";

type Builds = Schema["Revisions"];

function pairId(pair: Builds) {
  return `${pair.baseSha}:${pair.headSha}`;
}

// Only the worker's advertised pair is admissible. Never forward form values
// or extra fields from the revision response as run configuration.
export function selectedBuilds(data: FormData, pair: Builds): Builds {
  if (data.get("environment") !== pairId(pair))
    throw Error("Select the available fixture builds before starting.");
  return { baseSha: pair.baseSha, headSha: pair.headSha };
}

function BuildIds({ pair }: { pair: Builds }) {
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

export function Environment({ pair }: { pair: Builds }) {
  return (
    <>
      <fieldset className="environment">
        <legend>Local environment</legend>
        <label>
          <input
            type="radio"
            name="environment"
            value={pairId(pair)}
            required
          />
          Address search · base vs. broken
        </label>
        <dl className="builds">
          <BuildIds pair={pair} />
        </dl>
      </fieldset>
      <p>
        Chromium tests both response orders on separate 127.0.0.1 ports with
        synthetic address-v1 data. Screenshots and raw body capture are off.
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
      </dl>
    </details>
  );
}
