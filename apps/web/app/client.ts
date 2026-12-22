import createClient from "openapi-fetch";
import type { paths, components } from "./generated";
export type Schema = components["schemas"];
export type User = "alice" | "bob" | "vera" | "erin" | "ruth" | "ada" | "sam";
export const expiredSession = "branchmind-session-expired";
export const api = createClient<paths>({
  baseUrl: "http://127.0.0.1:8080",
  credentials: "include",
  cache: "no-store",
  fetch: async (request) => {
    const response = await fetch(request, {
      signal: AbortSignal.any([request.signal, AbortSignal.timeout(7500)]),
    });
    if (response.status === 401 && !request.signal.aborted)
      window.dispatchEvent(new Event(expiredSession));
    if (response.status === 429) {
      const delay = response.headers.get("Retry-After");
      const wait =
        delay && /^[1-9]\d{0,4}$/.test(delay) ? `in ${delay} seconds` : "later";
      throw Error(
        `Request limit reached. Retry ${wait} or reduce the comparison budget.`,
      );
    }
    return response;
  },
});
export const write = { "X-BranchMind": "1" } as const;
export function unwrap<T>(result: {
  data?: T;
  error?: unknown;
  response: Response;
}): T {
  if (result.response.status === 401)
    throw Error("Sign in again to restore access.");
  if (result.response.status === 403)
    throw Error("This role cannot perform that action.");
  if (result.response.status === 410 || result.response.status === 404)
    throw Error("This resource is unavailable or has expired.");
  if (result.error || !result.data)
    throw Error("Request failed. Check the project, budget and connection.");
  return result.data;
}
export function reason(e: unknown) {
  return e instanceof Error && e.name === "Error"
    ? e.message
    : "Connection interrupted. Start the local API and retry.";
}
