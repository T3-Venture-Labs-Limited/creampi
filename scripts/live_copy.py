#!/usr/bin/env python3
"""Build the LIVE_COPY profile under ROOT from the real agent folder.

Copied: settings.json minus secret-looking keys, the user's skills folder, the shape of mcp.json
(names, transport, enabled, exposure, description only; every server points at nothing).
Fixture: one local package (two extensions, two skills), a memory folder.
Never copied: auth.json, models.json, sessions, real memory, mcp-auth.json, npm packages.
"""
import json, os, re, shutil, sys
from typing import Any

real, root, here, port = sys.argv[1:5]
agent = os.path.join(root, "agent")
SECRET = re.compile(r"token|key|secret|password|auth|credential|deviceid", re.I)


def scrub(v: Any) -> Any:
    if isinstance(v, dict):
        return {k: scrub(x) for k, x in v.items() if not SECRET.search(k)}
    if isinstance(v, list):
        return [scrub(x) for x in v]
    return v


settings: dict[str, Any] = {}
p = os.path.join(real, "settings.json")
if os.path.exists(p):
    loaded = scrub(json.load(open(p)))
    if isinstance(loaded, dict):
        settings = loaded
settings["defaultProvider"], settings["defaultModel"] = "fake", "fake-1"
settings.pop("enabledModels", None)  # the copy only has the fake model
settings.pop("extensions", None)  # loose extension files are not copied

# a local fixture package so the Packages tab has something installed to filter
pkg = os.path.join(root, "fixture-pkg")
os.makedirs(os.path.join(pkg, "extensions"), exist_ok=True)
json.dump({"name": "fixture-pkg", "version": "0.1.0", "pi": {"extensions": ["./extensions"], "skills": ["./skills"]}},
          open(os.path.join(pkg, "package.json"), "w"))
for n in ("alpha", "beta"):
    open(os.path.join(pkg, "extensions", n + ".ts"), "w").write(
        'export default function (pi: any) { pi.registerCommand("fx-%s", { description: "fixture %s", handler: async () => {} }); }\n' % (n, n))
    d = os.path.join(pkg, "skills", "fx-" + n)
    os.makedirs(d, exist_ok=True)
    open(os.path.join(d, "SKILL.md"), "w").write("---\nname: fx-%s\ndescription: fixture skill %s\n---\nbody\n" % (n, n))
# the real package entries are kept as they are (shown as "not installed": nothing is downloaded)
settings["packages"] = [pkg] + [x for x in settings.get("packages", []) if not (isinstance(x, str) and x.startswith("/"))]
json.dump(settings, open(os.path.join(agent, "settings.json"), "w"), indent=2)

# skills: the user's own folder
src = os.path.join(real, "skills")
if os.path.isdir(src):
    shutil.copytree(src, os.path.join(agent, "skills"), dirs_exist_ok=True, symlinks=False)

# mcp.json: names and flags only
servers: dict[str, Any] = {}
try:
    real_mcp: dict[str, Any] = json.load(open(os.path.join(real, "mcp.json"))).get("mcpServers", {})
except Exception:
    real_mcp = {}
for name, v in real_mcp.items():
    e = {k: v[k] for k in ("enabled", "exposure", "description") if k in v}
    if "url" in v:
        e["url"] = "http://127.0.0.1:1/mcp"
    else:
        e["command"] = "/nonexistent/" + name
    servers[name] = e
echo = os.path.join(here, "testdata", "mcp", "echo_server.py")
servers["fixture-echo"] = {"command": "python3", "args": [echo], "description": "fixture server with two tools"}
json.dump({"mcpServers": servers}, open(os.path.join(agent, "mcp.json"), "w"), indent=2)

# fixture memory
mem = os.path.join(root, "memory")
os.makedirs(os.path.join(mem, "daily"), exist_ok=True)
open(os.path.join(mem, "MEMORY.md"), "w").write("# Memory\n\nFixture fact: the user likes lemon tea.\nFixture fact two.\n")
open(os.path.join(mem, "SCRATCHPAD.md"), "w").write("- [ ] fixture todo\n")
open(os.path.join(mem, "daily", "2026-10-17.md"), "w").write("fixture daily log, lemon tea again\n")
print("copy ready:", sorted(settings.keys()))
