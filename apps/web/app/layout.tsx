import "./workspace.css";
import { connection } from "next/server";
import type { ReactNode } from "react";
export const metadata = {
  title: "BranchMind · Comparisons",
  description: "Inspect behavioral regressions across synthetic builds.",
};
export default async function Root({ children }: { children: ReactNode }) {
  await connection();
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
