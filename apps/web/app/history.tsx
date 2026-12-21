"use client";
import type { Schema } from "./client";

type Filters = {
  filter?: string;
  author?: string;
  date?: string;
  verdict?: Schema["Run"]["verdict"];
  rule?: "selected-city";
};
const verdicts: Schema["Run"]["verdict"][] = [
  "blocking",
  "review",
  "incomplete",
  "pass",
];
const keys = ["filter", "author", "date", "verdict", "rule"] as const;

export function historyFilters(
  source: URLSearchParams | FormData,
  evidence: boolean,
): Filters {
  const get = (key: string) =>
    String(source.get(key) ?? "").trim() || undefined;
  return {
    filter: get("filter"),
    author: get("author"),
    date: get("date"),
    verdict: verdicts.find((v) => v === get("verdict")),
    rule:
      evidence && get("rule") === "selected-city" ? "selected-city" : undefined,
  };
}

export function HistorySearch({
  filters,
  apply,
  evidence,
}: {
  filters: Filters;
  apply: (filters: Filters) => void;
  evidence: boolean;
}) {
  const advanced = !!(
    filters.author ||
    filters.date ||
    filters.rule ||
    filters.verdict
  );
  function submit(data: FormData) {
    const next = historyFilters(data, evidence);
    const url = new URL(location.href);
    for (const key of keys) {
      const value = next[key];
      if (value) url.searchParams.set(key, value);
      else url.searchParams.delete(key);
    }
    history.replaceState(null, "", url);
    apply(next);
  }
  return (
    <search className="history-search" aria-label="Project history">
      <form
        key={JSON.stringify(filters)}
        onSubmit={(e) => {
          e.preventDefault();
          submit(new FormData(e.currentTarget));
        }}
      >
        <div className="tools">
          <input
            type="search"
            name="filter"
            aria-label="Search project history"
            maxLength={80}
            placeholder="Run, revision, verdict or seed"
            defaultValue={filters.filter}
          />
          <button type="submit">Search history</button>
          {Object.values(filters).some(Boolean) && (
            <button type="button" onClick={() => submit(new FormData())}>
              Clear filters
            </button>
          )}
        </div>
        <details open={advanced}>
          <summary>More filters</summary>
          <div className="tools">
            <label>
              Verdict
              <select name="verdict" defaultValue={filters.verdict ?? ""}>
                <option value="">Any verdict</option>
                {verdicts.map((v) => (
                  <option key={v} value={v}>
                    {v === "blocking" ? "Regression" : v}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Author
              <input
                name="author"
                maxLength={80}
                placeholder="Exact account name"
                defaultValue={filters.author}
              />
            </label>
            <label>
              Created on (UTC)
              <input
                type="date"
                name="date"
                min="0001-01-01"
                max="9999-12-31"
                defaultValue={filters.date}
              />
            </label>
            {evidence && (
              <label>
                Rule
                <select name="rule" defaultValue={filters.rule ?? ""}>
                  <option value="">Any rule</option>
                  <option value="selected-city">Selected city</option>
                </select>
              </label>
            )}
          </div>
        </details>
      </form>
    </search>
  );
}
