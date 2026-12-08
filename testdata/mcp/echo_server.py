#!/usr/bin/env python3
"""A minimal MCP server over stdio (newline-delimited JSON-RPC) for tests.

Offers two tools, echo and shout. It never reads or writes anything else, and
logs nothing to stdout except protocol messages.
"""
import json
import sys

TOOLS = [
    {"name": "echo", "description": "Echo the text back.",
     "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}},
    {"name": "shout", "description": "Echo the text back in capitals.",
     "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}},
]


def reply(msg_id, result):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": msg_id, "result": result}) + "\n")
    sys.stdout.flush()


def error(msg_id, code, message):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": msg_id, "error": {"code": code, "message": message}}) + "\n")
    sys.stdout.flush()


for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    try:
        req = json.loads(line)
    except ValueError:
        continue
    method, msg_id = req.get("method"), req.get("id")
    if method == "initialize":
        reply(msg_id, {"protocolVersion": req.get("params", {}).get("protocolVersion", "2025-03-26"),
                       "capabilities": {"tools": {"listChanged": False}},
                       "serverInfo": {"name": "echo-test", "version": "1.0.0"}})
    elif method == "tools/list":
        reply(msg_id, {"tools": TOOLS})
    elif method == "tools/call":
        p = req.get("params", {})
        text = p.get("arguments", {}).get("text", "")
        out = text.upper() if p.get("name") == "shout" else text
        reply(msg_id, {"content": [{"type": "text", "text": out}], "isError": False})
    elif method == "ping":
        reply(msg_id, {})
    elif msg_id is not None:
        error(msg_id, -32601, f"method not found: {method}")
