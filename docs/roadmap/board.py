"""Read-only local roadmap. Only structured metadata from task cards is served."""
import json
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parent
ADDRESS = ("127.0.0.1", 8765)


def tasks():
    result = []
    for path in sorted((ROOT / "tasks").glob("TT-[0-9][0-9][0-9].md")):
        if path.is_symlink():
            continue
        header = path.read_text(encoding="utf-8").split("##", 1)[0]
        fields = dict(re.findall(r"^([^:\n]+): (.+)$", header, re.M))
        result.append({
            "id": path.stem,
            "title": header.splitlines()[0].removeprefix(f"# {path.stem} — "),
            "stage": fields["Этап"],
            "status": fields["Статус"],
            "owner": fields["Исполнитель"],
            "deps": sorted(set(re.findall(r"TT-\d{3}", fields["Зависимости"]))),
        })
    return result


class Board(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.headers.get("Host") not in {"localhost:8765", "127.0.0.1:8765"}:
            return self.send_error(403)
        try:
            if self.path == "/":
                body = (ROOT / "board.html").read_bytes()
                kind = "text/html"
            elif self.path == "/tasks.json":
                body = json.dumps(tasks(), ensure_ascii=False).encode()
                kind = "application/json"
            else:
                return self.send_error(404)
        except (OSError, KeyError, ValueError, IndexError):
            return self.send_error(503)
        self.send_response(200)
        self.send_header("Content-Type", kind + "; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    with ThreadingHTTPServer(ADDRESS, Board) as server:
        print("http://127.0.0.1:8765", flush=True)
        server.serve_forever()
