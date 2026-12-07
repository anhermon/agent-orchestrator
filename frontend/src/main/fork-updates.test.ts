// @vitest-environment node
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { forkUpdatesDisabled } from "./fork-updates";

const dirs: string[] = [];
function resources(yml?: string): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "ao-fork-updates-"));
  dirs.push(dir);
  if (yml !== undefined) writeFileSync(path.join(dir, "app-update.yml"), yml);
  return dir;
}

afterEach(() => {
  for (const dir of dirs.splice(0)) rmSync(dir, { recursive: true, force: true });
});

describe("forkUpdatesDisabled", () => {
  it("is true when app-update.yml carries the fork marker", () => {
    expect(forkUpdatesDisabled(resources("provider: github\nowner: o\nrepo: r\nforkUpdatesDisabled: true\n"))).toBe(true);
  });

  it("is false for an upstream-style app-update.yml", () => {
    expect(forkUpdatesDisabled(resources("provider: github\nowner: o\nrepo: r\n"))).toBe(false);
  });

  it("is false when the marker is not true", () => {
    expect(forkUpdatesDisabled(resources("forkUpdatesDisabled: false\n"))).toBe(false);
  });

  it("is false when app-update.yml is missing", () => {
    expect(forkUpdatesDisabled(resources())).toBe(false);
  });
});
