#!/usr/bin/env python3
"""Actual HTTP MCP edit regression; use only with a disposable empty local database."""
import argparse
import http.cookiejar
import json
import os
from pathlib import Path
import stat
import time
from urllib.parse import urlparse
from urllib.request import HTTPCookieProcessor, HTTPRedirectHandler, ProxyHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", default="http://127.0.0.1:8080")
    parser.add_argument("--mcp", default="http://127.0.0.1:8081/mcp")
    parser.add_argument("--token-file", required=True)
    parser.add_argument("--admin", default="pilot-admin")
    args = parser.parse_args()
    for value, path in [(args.api, ""), (args.mcp, "/mcp")]:
        url = urlparse(value)
        assert url.scheme == "http" and url.hostname in ("127.0.0.1", "::1") and url.path == path
        assert not (url.username or url.password or url.query or url.fragment)
    assert os.environ.get("TT_ALLOW_EMPTY_PILOT") == "1", "explicitly confirm disposable empty local stand"
    path = Path(args.token_file)
    token_fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(token_fd, encoding="utf-8") as secret:
        mode = os.fstat(secret.fileno()).st_mode
        assert stat.S_ISREG(mode) and not (mode & 0o077)
        token = secret.read(257).strip()
        assert 1 <= len(token) <= 256 and not any(c.isspace() for c in token)
    web = build_opener(ProxyHandler({}), NoRedirect(), HTTPCookieProcessor(http.cookiejar.CookieJar()))
    transport = build_opener(ProxyHandler({}), NoRedirect())

    def request(opener, url, payload=None, headers=None):
        raw = None if payload is None else json.dumps(payload).encode()
        with opener.open(Request(url, raw, {"Content-Type": "application/json", **(headers or {})}), timeout=20) as r:
            data = r.read(2**20 + 1)
            assert len(data) <= 2**20
            return json.loads(data) if data else None

    def api(route, payload=None):
        return request(web, args.api + "/api/" + route, payload)

    i = 0
    def rpc(method, params, notification=False):
        nonlocal i
        i += 1
        message = {"jsonrpc": "2.0", "method": method, "params": params}
        if not notification:
            message["id"] = i
        for _ in range(10):
            response = request(transport, args.mcp, message, {
                "Authorization": "Bearer " + token,
                "MCP-Protocol-Version": "2025-11-25",
                "Accept": "application/json, text/event-stream",
            })
            if response is None or response.get("error", {}).get("message") != "Tool rate limit exceeded":
                break
            time.sleep(.55)  # Explicit pre-dispatch rejection; do not retry ambiguous failures.
        if notification:
            assert response is None
            return None
        assert response["id"] == i and "error" not in response, response
        return response["result"]

    def call(tool, expect_error=False, **kwargs):
        result = rpc("tools/call", {"name": tool, "arguments": kwargs})
        assert bool(result.get("isError")) == expect_error, (tool, result)
        return result if expect_error else result["structuredContent"]

    api("auth/login", {"login": args.admin, "password": os.environ["TT_PILOT_PASSWORD"]})
    assert all(not api(k) for k in ["groups", "teachers", "rooms", "schedules"]), "stand is not empty"
    info = rpc("initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
                  "clientInfo": {"name": "synthetic-mcp-edit-regression", "version": "1"}})
    assert info["protocolVersion"] == "2025-11-25"
    rpc("notifications/initialized", {}, notification=True)
    data = api("dataset", {"confirm_replace": True, "academic_period": "Synthetic MCP pilot", "dataset": {
        "name": "Synthetic MCP edits", "format": "timetable-dataset", "version": 2, "semester_weeks": 2,
        "time_grid": {"days": 5, "periods_per_day": 4},
        "periods": [{"number": n, "start": f"{7+n*2:02}:00", "end": f"{8+n*2:02}:30"} for n in range(1,5)],
        "room_types": [{"code":"lecture", "name":"Lecture"}],
        "buildings": [{"key":"b", "name":"Building"}],
        "rooms": [{"key": f"r{i}", "name": f"Synthetic room {i}", "building":"b",
                   "capacity": 25, "type": "lecture", "source_status": "available", "equipment": ["projector"] if i==1 else []} for i in range(1,4)],
        "groups": [{"key":g, "size": 10, "course": 1, "study_form":"full_time"} for g in ["G1","G2"]],
        "subgroups": [],
        "teachers": [{"key":"T1", "full_name":"Teacher One"}, {"key":"T2", "full_name":"Teacher Two"}],
        "disciplines": [{"key":d, "name":d} for d in ["Mover","Room and group blocker","Teacher blocker"]],
        "curriculum_items": [{"discipline": d, "kind":"lecture", "teacher": t, "room_type":"lecture",
                              "semester_hours":4, "required_equipment":[] if d=="Mover" else ["projector"],"audience":[{"group":g}]}
                             for d,t,g in [("Mover","T1","G1"),("Room and group blocker","T2","G1"),
                                           ("Teacher blocker","T1","G2")]],
    }})
    profile = call("create_weight_profile", name="Synthetic regression", weights={"gaps":1})["id"]
    sc = call("create_scenario", name="Synthetic regression", request_id="one-isolated-synthetic-edit-run",
              dataset_version_id=data["dataset_version_id"], weight_profile_id=profile, seed=17)["id"]
    job = call("start_run", scenario_id=sc, layer="full_time", duration_seconds=2,
               expected_scenario_revision=0, expected_parent_schedule_id=0)["id"]
    deadline = time.monotonic() + 25
    while True:
        state = call("get_scenario", scenario_id=sc)
        if not state["active_run_id"] and state["parent_schedule_id"]:
            break
        assert time.monotonic() < deadline, state
        time.sleep(.3)
    room_ids = {row["name"]: row["id"] for row in api("rooms")}

    def view():
        s = call("get_scenario", scenario_id=sc)
        d = call("get_draft", scenario_id=sc)
        lessons = call("get_schedule", schedule_id=s["parent_schedule_id"])["lessons"]["items"]
        return s, d, {x["discipline"]:x for x in lessons}

    def shape(s, d, rows):
        return (s["revision"], s["current_version_id"], s["parent_schedule_id"], s["versions"]["total"],
                d["revision"], {k:(v["day"],v["period"],v.get("room")) for k,v in rows.items()})

    def proposed(day, period, room):
        s, d, rows = view()
        return dict(scenario_id=sc, schedule_id=s["parent_schedule_id"], layer_revision=s["revision"], revision=d["revision"],
                    changes=[{"lesson_id":rows["Mover"]["id"],"room_id":room_ids[room],
                              "slot":{"day":day,"period":period,"parity":"every"}}])

    s,d,rows = view()
    assert len(rows)==3 and all(x["placed"] for x in rows.values())
    occupied = {(row["day"],row["period"]) for row in rows.values()}
    free = next((day,n) for day in ("MO","TU","WE","TH","FR") for n in range(1,5) if (day,n) not in occupied)
    attempt = proposed(*free, next(iter(room_ids)))
    before = shape(s,d,rows)
    evaluation = call("evaluate_moves", **attempt)
    assert evaluation["valid"] and shape(*view()) == before
    print("PASS free-slot dry-run; no state change", before, evaluation["before"], evaluation["after"], flush=True)
    staged = call("apply_draft_moves", **attempt)
    s,d,_ = view()
    assert d["revision"] > 0 and d["revision"] == staged["draft"]["revision"]
    committed = call("commit_draft", scenario_id=sc, schedule_id=s["parent_schedule_id"], revision=d["revision"], layer_revision=s["revision"])
    s,d,rows = view()
    assert (rows["Mover"]["day"],rows["Mover"]["period"]) == free
    assert s["current_version_id"] == committed["version_id"] and s["parent_schedule_id"] != before[2] and d["revision"] == 0
    run = call("get_run",run_id=job)
    events = run["events"]["items"]
    assert any(x["kind"]=="manual_commit" and x["actor"]["type"]=="agent" for x in events), events
    print("PASS apply/commit; new immutable version and agent in Runs", shape(s,d,rows), flush=True)

    for label, expected in [("Room and group blocker", {"H2","H3"}), ("Teacher blocker", {"H1"})]:
        other = rows[label]
        if label == "Teacher blocker":
            used = {r["room"] for r in rows.values() if (r["day"],r["period"])==(other["day"],other["period"])}
            room = next(n for n in room_ids if n not in used)
        else:
            room = other["room"]
        bad = proposed(other["day"], other["period"], room)
        before_rejection = shape(*view())
        evaluation = call("evaluate_moves", **bad)
        codes = {x["rule"] for x in evaluation["evaluation"]["violations"] if x["strictness"]=="hard"}
        assert not evaluation["valid"] and codes == expected, (label, codes, evaluation)
        rejection = call("apply_draft_moves", expect_error=True, **bad)
        assert shape(*view()) == before_rejection
        rejection_body = rejection["structuredContent"]
        assert rejection_body == json.loads(rejection["content"][0]["text"])
        assert rejection_body["error"] == "draft_conflict", rejection_body
        committed_codes = {v["rule"] for v in rejection_body["evaluation"]["violations"] if v["strictness"] == "hard"}
        assert committed_codes == expected, rejection_body
        print("PASS", label, sorted(codes), "no state change;", before_rejection, "attempt:", bad["changes"], flush=True)
        print("  ", [v["message"] for v in rejection_body["evaluation"]["violations"]], flush=True)


if __name__ == "__main__":
    main()
