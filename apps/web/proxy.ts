import { type NextRequest, NextResponse } from "next/server";
export function proxy(request: NextRequest) {
  if (request.headers.get("host") !== "127.0.0.1:3000")
    return new NextResponse(null, { status: 403 });
  const nonce = Buffer.from(crypto.randomUUID()).toString("base64");
  const policy = `default-src 'self'; script-src 'nonce-${nonce}' 'strict-dynamic'; style-src 'self' 'nonce-${nonce}'; connect-src 'self' http://127.0.0.1:8080; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'`;
  const h = new Headers(request.headers);
  h.set("Content-Security-Policy", policy);
  const res = NextResponse.next({ request: { headers: h } });
  res.headers.set("Content-Security-Policy", policy);
  return res;
}
export const config = { matcher: ["/"] };
