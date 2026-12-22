// Stock pi-subagents integration: public required-child-extensions API plus
// read-only Pi session identity. No package patch, tool override or prompt edit.
import { closeSync, openSync, readSync, readFileSync, mkdirSync, writeFileSync, renameSync } from 'node:fs';
import { dirname, join, basename } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { contextRegistry, type ParentEnvelope } from './telemetry.ts';

export async function requireTracingForChildren(agentDir: string, sessionId: string) {
  // Read the package's declared public export (also works in Pi's standalone
  // Bun executable, whose createRequire.resolve differs from Node's).
  // under creampi the companion extension registers this file and the others creampi gives subagents: a session takes one list
  if ((globalThis as any)[Symbol.for('creampi.bridge')]) return undefined;
  let api: string | undefined;
  // creampi installs pi-subagents beside this folder; plain Pi has it in the profile.
  const beside = join(dirname(fileURLToPath(import.meta.url)), '../../node_modules/pi-subagents');
  for (const root of [beside, join(agentDir, 'npm/node_modules/pi-subagents')]) {
    try {
      const manifest = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));
      const target = manifest.exports?.['./required-child-extensions']?.default;
      if (manifest.name !== 'pi-subagents' || typeof target !== 'string' || !target.startsWith('./') || target.includes('..')) continue;
      api = join(root, target);
      break;
    } catch { /* not there: look in the next place */ }
  }
  if (!api) return undefined; // no subagents: don't install it.
  const { registerRequiredChildExtensions } = await import(pathToFileURL(api).href);
  if (process.env.PI_LANGFUSE_DEBUG === 'true') console.error('[pi-langfuse] required child registration', sessionId, api);
  return registerRequiredChildExtensions({ sessionId, extensions: [
    { id: 'pi-langfuse', path: fileURLToPath(new URL('./index.ts', import.meta.url)) },
  ] });
}
const UUID = '[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}';
function headerId(file: string): string | undefined {
  let fd: number | undefined;
  try {
    fd = openSync(file, 'r'); const bytes = Buffer.alloc(8192);
    const n = readSync(fd, bytes, 0, bytes.length, 0);
    const header = JSON.parse(bytes.subarray(0, n).toString().split('\n')[0]!);
    return header.type === 'session' && typeof header.id === 'string' ? header.id : undefined;
  } catch { return undefined; } finally { if (fd !== undefined) closeSync(fd); }
}
export function stockChildIdentity(sessionFile: string | undefined, sessionName: string | undefined, role: string | undefined, agentDir?: string): ParentEnvelope | undefined {
  if (!sessionFile || !role) return undefined;
  // Only an actual child system-prompt marker enables this path. The name is
  // Pi's persisted runtime label, not arbitrary text from the delegated task.
  const label = new RegExp(`^subagent-${role.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}-(${UUID})-(\\d+)$`).exec(sessionName ?? '');
  let dir = dirname(sessionFile);
  let sourceRunId: string | undefined;
  let childIndex: number | undefined;
  for (let i = 0; i < 8 && dirname(dir) !== dir; i++, dir = dirname(dir)) {
    const name = basename(dir);
    if (/^run-\d+$/.test(name)) childIndex ??= Number(name.slice(4));
    if (new RegExp(`^(?:async-)?(${UUID})$`).test(name)) sourceRunId = name.replace(/^async-/, '');
    const parentSessionId = headerId(dir + '.jsonl');
    if (!parentSessionId) continue;
    const runId = label?.[1] ?? sourceRunId;
    const dispatch = agentDir && runId ? readDispatchContext(agentDir, runId, parentSessionId) : undefined;
    const parent = dispatch ?? contextRegistry().get(parentSessionId);
    return { agent: role, parentSessionId, sourceRunId,
      runId,
      childIndex: label ? Number(label[2]) - 1 : childIndex,
      ...(parent ? { traceId: parent.traceId, spanId: parent.spanId,
        rootSessionId: parent.rootSessionId ?? parentSessionId, depth: (parent.depth ?? 0) + 1,
        parentToolCallId: parent.parentToolCallId } : {}),
    };
  }
  return label ? { agent: role, runId: label[1], childIndex: Number(label[2]) - 1 } : undefined;
}

// Cross-process carrier keyed by the stock launch run ID, not mutable global
// environment. IDs only (no task/content/credentials). Missing/expired evidence
// never grants a child permission to attach to a different session.
export function writeDispatchContext(agentDir: string, runId: unknown, parent: ParentEnvelope): void {
  if (typeof runId !== 'string' || !new RegExp(`^${UUID}$`).test(runId)) return;
  const dir = join(agentDir, 'langfuse-dispatch');
  mkdirSync(dir, { recursive: true, mode: 0o700 });
  const target = join(dir, runId + '.json');
  const tmp = target + '.' + process.pid + '.tmp';
  writeFileSync(tmp, JSON.stringify({ version: 1, writtenAt: Date.now(), ...parent }), { mode: 0o600 });
  renameSync(tmp, target);
}
export function readDispatchContext(agentDir: string, runId: string, parentSessionId: string): ParentEnvelope | undefined {
  if (!new RegExp(`^${UUID}$`).test(runId)) return undefined;
  try {
    const raw = readFileSync(join(agentDir, 'langfuse-dispatch', runId + '.json'), 'utf8');
    if (raw.length > 4096) return undefined;
    const p = JSON.parse(raw);
    if (p.version !== 1 || p.parentSessionId !== parentSessionId || Date.now() - p.writtenAt > 7 * 86400000
        || !/^(?!0+$)[a-f0-9]{32}$/.test(p.traceId) || !/^(?!0+$)[a-f0-9]{16}$/.test(p.spanId)) return undefined;
    return p;
  } catch { return undefined; }
}
