import { readFileSync } from "node:fs";
import path from "node:path";

// Fork build: the upstream feed (Untrivial-ai/agent-orchestrator releases) ships a
// build without Bitbucket support, so a fork build that updated itself would
// silently lose it. forge.config.ts bakes this marker into the bundled
// app-update.yml (set AO_FORK_ENABLE_UPDATES=1 at build time to omit it). A
// missing file or marker means updates stay enabled, so upstream-style builds
// and the unit tests are unaffected.
const MARKER = /^forkUpdatesDisabled:\s*true\s*$/m;

/** True when the bundled app-update.yml carries the fork's no-update marker. */
export function forkUpdatesDisabled(resourcesPath: string = process.resourcesPath): boolean {
  try {
    return MARKER.test(readFileSync(path.join(resourcesPath, "app-update.yml"), "utf8"));
  } catch {
    return false;
  }
}
