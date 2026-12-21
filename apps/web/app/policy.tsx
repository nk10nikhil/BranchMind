"use client";
import { useCallback, useEffect, useState } from "react";
import { api, reason, unwrap, type Schema } from "./client";

type Policy = Schema["Policy"];

export function usePolicy(org: string, id?: string) {
  const [result, setResult] = useState<{
    org: string;
    id: string;
    policy?: Policy;
    error?: string;
  }>();
  const [revision, setRevision] = useState(0);
  const load = useCallback(
    async (signal?: AbortSignal) => {
      if (!id) return;
      const policy = unwrap(
        await api.GET("/v1/projects/{id}/policy", {
          signal,
          params: { path: { id }, header: { "X-Organization-ID": org } },
        }),
      );
      if (!signal?.aborted) setResult({ org, id, policy });
      return policy;
    },
    [org, id],
  );
  useEffect(() => {
    if (!id) return;
    const controller = new AbortController();
    void load(controller.signal).catch((e) => {
      if (!controller.signal.aborted) setResult({ org, id, error: reason(e) });
    });
    return () => controller.abort(new Error(`Policy ${revision} superseded`));
  }, [org, id, load, revision]);
  const current = result?.id === id && result?.org === org ? result : undefined;
  return {
    value: current?.policy,
    error: current?.error,
    load,
    refresh() {
      setResult(undefined);
      setRevision((n) => n + 1);
    },
    update(policy: Policy) {
      if (id) setResult({ org, id, policy });
    },
  };
}

export function PolicyFields({ policy }: { policy: Policy }) {
  return (
    <>
      <p>
        Policy v{policy.version} allows up to {policy.budgetCap}s per
        comparison. A new limit applies to future runs. Earlier runs keep their
        evidence, but retry and replay require the current policy.
      </p>
      <label>
        Project limit in seconds
        <input
          type="number"
          name="budgetCap"
          required
          defaultValue={policy.budgetCap}
          min={1}
          max={600}
          aria-describedby="policy-range"
        />
      </label>
      <p id="policy-range">Choose 1 to 600 seconds, including queue time.</p>
    </>
  );
}
