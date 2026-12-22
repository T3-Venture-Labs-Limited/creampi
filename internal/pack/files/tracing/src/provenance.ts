import { createHash } from 'node:crypto';
import { lstatSync, readFileSync } from 'node:fs';
import { isAbsolute, join, resolve } from 'node:path';

const MAX_SOURCE_BYTES = 1024 * 1024;
const MAX_SOURCES = 256;

export const sha256 = (value: string | Buffer): string =>
  createHash('sha256').update(value).digest('hex');

/** A bounded disk snapshot is NOT proof that Pi loaded a file at this instant. */
export function diskFingerprint(path: string): { sha256?: string; status: string } {
  try {
    const stat = lstatSync(path);
    if (stat.isSymbolicLink()) return { status: 'symlink_not_followed' };
    if (!stat.isFile()) return { status: 'not_regular_file' };
    if (stat.size > MAX_SOURCE_BYTES) return { status: 'too_large' };
    return { status: 'ok', sha256: sha256(readFileSync(path)) };
  } catch (error) {
    return { status: (error as NodeJS.ErrnoException).code === 'ENOENT' ? 'missing' : 'unreadable' };
  }
}

export interface PromptSources {
  cwd: string;
  contextFiles?: Array<{ path: string; content: string }>;
  skills?: Array<{ name: string; filePath: string; baseDir: string }>;
  selectedTools?: string[];
}

/** Inputs come from Pi's actual prompt-building event, not a filesystem crawl. */
export function buildProvenance(options: PromptSources | undefined, systemPrompt: string | undefined, agentDir: string) {
  if (!options) return { schema: 1, status: 'unavailable', effective_prompt_sha256: systemPrompt ? sha256(systemPrompt) : null };
  const context = (options.contextFiles ?? []).slice(0, MAX_SOURCES).map(({ path, content }) => {
    const loadedSha = sha256(content);
    const disk = diskFingerprint(path);
    return { path, loaded_sha256: loadedSha, disk_sha256: disk.sha256 ?? null,
      disk_status: disk.status, disk_matches_loaded: disk.sha256 === loadedSha };
  });
  const skills = (options.skills ?? []).slice(0, MAX_SOURCES).map(({ name, filePath, baseDir }) => ({
    name, path: filePath, base_dir: baseDir,
    ...diskFingerprint(filePath),
    evidence: 'advertised_disk_snapshot_not_skill_read',
  }));
  // These files can change mid-session. Hashes here identify on-disk candidates;
  // they must not be presented as Pi's effective merged settings or loaded prompt.
  const candidates = [
    join(agentDir, 'settings.json'), join(agentDir, 'models.json'),
    join(agentDir, 'SYSTEM.md'), join(agentDir, 'APPEND_SYSTEM.md'),
    join(options.cwd, '.pi/settings.json'), join(options.cwd, '.pi/SYSTEM.md'),
    join(options.cwd, '.pi/APPEND_SYSTEM.md'),
  ].map((path) => ({ path, ...diskFingerprint(path) }));
  return {
    schema: 1,
    status: (options.contextFiles?.length ?? 0) > MAX_SOURCES ||
      (options.skills?.length ?? 0) > MAX_SOURCES ? 'truncated' : 'snapshot',
    capture_source: 'before_agent_start_systemPromptOptions',
    effective_prompt_sha256: systemPrompt ? sha256(systemPrompt) : null,
    context_files_loaded: context,
    skills_advertised: skills,
    selected_tools_at_prompt_build: [...new Set(options.selectedTools ?? [])].sort(),
    disk_config_candidates_not_verified_loaded: candidates,
    not_captured: ['effective_merged_settings', 'Pi_runtime_version', 'skill_body_loaded', 'plan_acceptance'],
  };
}

/** Captures one observed read, not an assertion that the model followed it. */
export function documentReadPath(tool: string, args: unknown, cwd: string): string | undefined {
  if (tool !== 'read' || !args || typeof args !== 'object') return undefined;
  const value = (args as { path?: unknown }).path;
  if (typeof value !== 'string' || !value || value.length > 4096 || value.includes('\0')) return undefined;
  const path = isAbsolute(value) ? resolve(value) : resolve(cwd, value);
  return /\.(?:md|mdx)$/i.test(path) ? path : undefined;
}
