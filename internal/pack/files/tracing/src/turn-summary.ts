// What a turn did, summarised on its root observation so a trace can be read without opening every child:
// tool counts and errors, skills read, files changed, verification commands, and end-of-turn tags.
import { existsSync } from "node:fs";
import { basename, dirname, isAbsolute, resolve } from "node:path";

export interface TurnSummary {
  toolCounts: Record<string, number>;
  toolErrors: Record<string, number>;
  skillsRead: string[];
  filesChanged: string[];
  verificationCmds: string[];
  costTotal: number;
  lastError?: string;
  failedBeforeRequest?: boolean;
}

export function newTurnSummary(): TurnSummary {
  return { toolCounts: {}, toolErrors: {}, skillsRead: [], filesChanged: [], verificationCmds: [], costTotal: 0 };
}

const MAX_LIST = 50;
const VERIFY = /(^|[\s;&|(])(?:(?:go|cargo|npm|pnpm|yarn|bun|deno|mise exec --|uv run|poetry run)\s+)?(?:test|vet|check|lint|typecheck|build|pytest|tsc|make\s+(?:check|test|vet|lint|build)|ruff|mypy|eslint|golangci-lint|node\s+--test)\b/;

function push(list: string[], value: string) {
  if (value && !list.includes(value) && list.length < MAX_LIST) list.push(value);
}

function argPath(args: unknown): string | undefined {
  if (!args || typeof args !== "object") return undefined;
  const a = args as Record<string, unknown>;
  const p = a.path ?? a.file_path ?? a.filePath ?? a.file;
  return typeof p === "string" ? p : undefined;
}

/** Record a tool call when it starts: what it reads or changes. */
export function noteToolStart(s: TurnSummary, name: string, args: unknown, cwd: string) {
  s.toolCounts[name] = (s.toolCounts[name] ?? 0) + 1;
  const p = argPath(args);
  const abs = p ? (isAbsolute(p) ? p : resolve(cwd, p)) : undefined;
  if (abs && /^read$/i.test(name) && basename(abs) === "SKILL.md") push(s.skillsRead, basename(dirname(abs)));
  if (abs && /^(edit|write|multi_?edit|apply_patch)$/i.test(name)) push(s.filesChanged, abs);
  if (/^bash$/i.test(name) && args && typeof (args as any).command === "string") {
    const cmd = String((args as any).command).trim();
    if (VERIFY.test(cmd)) push(s.verificationCmds, cmd.length > 200 ? cmd.slice(0, 200) + "…" : cmd);
  }
}

export function noteToolEnd(s: TurnSummary, name: string, isError: boolean) {
  if (isError) s.toolErrors[name] = (s.toolErrors[name] ?? 0) + 1;
}

/** The project a turn ran in: the folder name of the nearest git root above cwd, else cwd's own name. */
export function projectName(cwd: string): string {
  let dir = resolve(cwd);
  for (let i = 0; i < 40; i++) {
    if (existsSync(resolve(dir, ".git"))) return basename(dir);
    const up = dirname(dir);
    if (up === dir) break;
    dir = up;
  }
  return basename(resolve(cwd));
}

export const HIGH_COST_USD = 10;
export const HIGH_CONTEXT_PERCENT = 70;

/** Tags known when the turn ends. */
export function endTags(s: TurnSummary, contextPercent: number | undefined): string[] {
  const tags: string[] = [];
  if (s.costTotal > HIGH_COST_USD) tags.push("cost:high");
  if (typeof contextPercent === "number" && contextPercent >= HIGH_CONTEXT_PERCENT) tags.push("ctx:high");
  if (s.lastError) tags.push("error:model");
  return tags;
}

/** The root's metadata from the summary; empty lists and maps are left out. */
export function summaryMetadata(s: TurnSummary, sessionName: string | undefined): Record<string, unknown> {
  const out: Record<string, unknown> = { nested_tool_counts: s.toolCounts };
  if (Object.keys(s.toolErrors).length) out.nested_errors = s.toolErrors;
  if (s.skillsRead.length) out.skills_read = s.skillsRead;
  if (s.filesChanged.length) out.files_changed = s.filesChanged;
  if (s.verificationCmds.length) out.verification_cmds = s.verificationCmds;
  if (sessionName) out.session_name = sessionName;
  if (s.costTotal > 0) out.turn_cost_usd = Math.round(s.costTotal * 10000) / 10000;
  if (s.lastError) out.error = s.lastError;
  if (s.failedBeforeRequest) out.failed_before_request = true;
  return out;
}
