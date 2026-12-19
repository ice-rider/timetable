#!/usr/bin/env python3
"""Verify the local MCP handshake and tool catalogue without changing data."""

import argparse
import ipaddress
import json
import os
import stat
from urllib.parse import urlparse
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener
from urllib.error import HTTPError, URLError


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="http://127.0.0.1:8081/mcp")
    parser.add_argument("--token-file", required=True)
    args = parser.parse_args()
    url = urlparse(args.url)
    try:
        local = ipaddress.ip_address(url.hostname or "").is_loopback
    except ValueError:
        local = False
    if not local or url.scheme != "http" or url.path != "/mcp" or url.query or url.fragment or url.username or url.password:
        raise SystemExit("Use a numeric loopback URL, e.g. http://127.0.0.1:8081/mcp")
    try:
        fd = os.open(args.token_file, os.O_RDONLY | os.O_NOFOLLOW)
        with os.fdopen(fd, encoding="utf-8") as file:
            mode = os.fstat(file.fileno()).st_mode
            if not stat.S_ISREG(mode) or stat.S_IMODE(mode) & 0o077:
                raise SystemExit("Token file must be a private regular file (0600).")
            token = file.read(257).strip()
            if not token or len(token) > 256 or any(char.isspace() for char in token):
                raise SystemExit("Invalid token file content.")
    except OSError:
        raise SystemExit("Cannot read the private token file.") from None

    opener = build_opener(ProxyHandler({}), NoRedirect())

    def rpc(method, params=None, rpc_id=None, auth=True):
        message = {"jsonrpc": "2.0", "method": method}
        if rpc_id is not None:
            message["id"] = rpc_id
        if params is not None:
            message["params"] = params
        headers = {
            "Content-Type": "application/json",
            "Accept": "application/json, text/event-stream",
            "MCP-Protocol-Version": "2025-11-25",
        }
        if auth:
            headers["Authorization"] = "Bearer " + token
        req = Request(args.url, json.dumps(message).encode(), headers, method="POST")
        try:
            with opener.open(req, timeout=15) as response:
                body = response.read(1 << 20 | 1)
                if len(body) > 1 << 20:
                    raise SystemExit("Unexpected MCP response size.")
                payload = json.loads(body) if body else {}
                if payload.get("error"):
                    raise SystemExit(f"MCP {method}: returned JSON-RPC error")
                return response.status, payload.get("result")
        except HTTPError as error:
            return error.code, None
        except (URLError, ValueError):
            raise SystemExit(f"MCP {method}: cannot read a local JSON response") from None

    status, _ = rpc("tools/list", {}, 1, auth=False)
    if status != 401:
        raise SystemExit(f"Unauthorized discovery must return 401, got {status}")
    status, initialized = rpc("initialize", {
        "protocolVersion": "2025-11-25",
        "capabilities": {},
        "clientInfo": {"name": "timetable-local-smoke", "version": "0.2"},
    }, 2)
    if status != 200 or not initialized or "tools" not in initialized.get("capabilities", {}):
        raise SystemExit(f"MCP initialization failed, HTTP {status}")
    status, _ = rpc("notifications/initialized")
    if status != 202:
        raise SystemExit(f"Initialization notification failed, HTTP {status}")
    status, catalogue = rpc("tools/list", {}, 3)
    names = {tool["name"] for tool in (catalogue or {}).get("tools", [])}
    if status != 200 or not {"list_runs", "evaluate_moves", "commit_draft", "restore_version"} <= names:
        raise SystemExit(f"MCP catalogue missing expected tools, HTTP {status}")
    print(f"MCP {initialized['protocolVersion']}: credentials checked, {len(names)} tools, no writes")


if __name__ == "__main__":
    main()
