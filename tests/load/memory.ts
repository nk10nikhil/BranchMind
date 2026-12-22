import { readdir, readFile } from "node:fs/promises";

type Usage = { rssKiB: number; anonymousKiB: number; children: number[] };

// Only inspect the benchmark process and its descendants. Chromium can
// create children from non-main threads. Exits between reads are normal.
async function processUsage(pid: number): Promise<Usage | undefined> {
  const dir = `/proc/${pid}`;
  try {
    const status = await readFile(`${dir}/status`, "utf8");
    const rss = /^VmRSS:\s+(\d+) kB$/m.exec(status);
    const anon = /^RssAnon:\s+(\d+) kB$/m.exec(status);
    if (!rss || !anon) {
      if (/^State:\s+Z/m.test(status)) return;
      throw Error("Missing Linux process memory counters");
    }
    const tids = await readdir(`${dir}/task`);
    if (tids.length > 1024) throw Error("Thread sampling limit exceeded");
    const children: number[] = [];
    for (const tid of tids) {
      if (!/^\d+$/.test(tid)) throw Error("Unexpected Linux task ID");
      const childList = await readFile(
        `${dir}/task/${tid}/children`,
        "utf8",
      ).catch((e: NodeJS.ErrnoException) => {
        if (e.code === "ENOENT" || e.code === "ESRCH") return "";
        throw e;
      });
      for (const id of childList.trim().split(/\s+/))
        if (id) children.push(Number(id));
    }
    return { rssKiB: Number(rss[1]), anonymousKiB: Number(anon[1]), children };
  } catch (e) {
    if (["ENOENT", "ESRCH"].includes((e as NodeJS.ErrnoException).code ?? ""))
      return;
    throw e;
  }
}

export async function treeMemory(read = processUsage) {
  const seen = new Set([process.pid]);
  let processes = 0,
    exited = 0,
    rssKiB = 0,
    anonymousKiB = 0;
  for (const pid of seen) {
    const usage = await read(pid);
    if (!usage) {
      if (pid === process.pid) throw Error("Cannot sample benchmark process");
      exited++;
      continue;
    }
    processes++;
    rssKiB += usage.rssKiB;
    anonymousKiB += usage.anonymousKiB;
    for (const child of usage.children) {
      if (!Number.isSafeInteger(child) || child <= 0)
        throw Error("Invalid Linux child ID");
      seen.add(child);
      if (seen.size > 512) throw Error("Process sampling limit exceeded");
    }
  }
  return { processes, exited, rssKiB, anonymousKiB };
}
