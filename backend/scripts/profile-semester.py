#!/usr/bin/env python3
"""Measure the exact-week scheduler on Linux with synthetic fixtures only."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

BACKEND = Path(__file__).resolve().parents[1]


def trial(command, out, env):
    """Wait for one Linux child with its own peak RSS and CPU usage."""
    start = time.monotonic()
    with out.open("w", encoding="utf-8") as log:
        proc = subprocess.Popen(command, cwd=BACKEND, stdout=log,
                                stderr=subprocess.STDOUT, env=env)
        _, status, usage = os.wait4(proc.pid, 0)
        proc.returncode = os.waitstatus_to_exitcode(status)
    result = {
        "exit_code": proc.returncode,
        "wall_s": round(time.monotonic() - start, 3),
        "user_cpu_s": round(usage.ru_utime, 3),
        "system_cpu_s": round(usage.ru_stime, 3),
        "peak_rss_kib": usage.ru_maxrss,
        "log": out.name,
    }
    print(json.dumps(result), flush=True)
    return result


def quota():
    # Report what the process can read. A missing file is not 'unlimited'.
    cgroup = Path("/proc/self/cgroup").read_text().splitlines()
    mount = Path("/sys/fs/cgroup")
    roots = [mount]
    for line in cgroup:
        if line.startswith("0::"):
            group = mount / line.split(":", 2)[2].strip("/")
            roots.extend(path for path in (group, *group.parents)
                         if path.is_relative_to(mount))
    readings = {}
    for root in dict.fromkeys(roots):
        for name in ("cpu.max", "cpuset.cpus.effective", "memory.max"):
            path = root / name
            try:
                readings[str(path)] = path.read_text().strip()
            except OSError:
                continue
    return {"affinity_cpus": len(os.sched_getaffinity(0)), "cgroup": cgroup,
            "readable_cgroup_limits": readings}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, help="new directory for local reports")
    parser.add_argument("--groups", type=int, choices=[12, 96], default=12)
    parser.add_argument("--budget", default="1s", help="equal search budget per job")
    parser.add_argument("--procs", type=int, default=min(8, len(os.sched_getaffinity(0))))
    parser.add_argument("--jobs", type=int, choices=[1, 2], nargs="+", default=[1, 2])
    parser.add_argument("--widths", type=int, choices=[1, 2, 4, 8, 16], nargs="+",
                        default=[1, 2, 4, 8, 16])
    parser.add_argument("--profiles", action="store_true", help="also save CPU and allocation profiles")
    parser.add_argument("--allow-wide", action="store_true",
                        help="require actual worker widths, including test-only width 16 on a 16+ CPU host")
    parser.add_argument("--persisted", action="store_true",
                        help="also measure commit and readback on an isolated TEST_DATABASE_URL server")
    args = parser.parse_args()
    if args.procs < 1:
        parser.error("--procs must be positive")
    host = quota()
    if args.allow_wide:
        width = max(args.widths)
        if args.procs < width or host["affinity_cpus"] < width:
            parser.error("--allow-wide requires GOMAXPROCS and CPU affinity >= the requested width")
        for path, value in host["readable_cgroup_limits"].items():
            if path.endswith("/cpu.max"):
                reserved, period = value.split()
                if reserved != "max" and int(reserved) < width * int(period):
                    parser.error(f"--allow-wide requires CPU quota >= the requested width ({path}={value})")
    if args.persisted and not os.getenv("TEST_DATABASE_URL"):
        parser.error("--persisted requires TEST_DATABASE_URL for a disposable database on an isolated test server")
    out = args.out.resolve() if args.out else Path(tempfile.mkdtemp(prefix="tt-semester-perf-"))
    if args.out:
        out.mkdir(parents=True, exist_ok=False)
    print(f"Reports: {out}", flush=True)

    binary = out / "generation.test"
    env = dict(os.environ, GOMAXPROCS=str(args.procs), TIMETABLE_PERF_WIDE="1" if args.allow_wide else "0")
    subprocess.run(["go", "test", "-c", "-o", str(binary), "./internal/generation"],
                   cwd=BACKEND, env=env, check=True)
    configure = {"tests": [], "go": subprocess.check_output(["go", "version"], text=True).strip(),
                 "host": host, "groups": args.groups, "search_budget": args.budget,
                 "gomaxprocs": args.procs, "allow_wide": args.allow_wide}
    for jobs in dict.fromkeys(args.jobs):
        for workers in dict.fromkeys(args.widths):
            run_env = dict(env, TIMETABLE_PERF_WORKERS=str(workers),
                           TIMETABLE_PERF_BUDGET=args.budget,
                           TIMETABLE_PERF_GROUPS=str(args.groups), TIMETABLE_PERF_JOBS=str(jobs))
            cmd = [binary, "-test.v", "-test.timeout=3m", "-test.run=^TestSyntheticSemesterScaling$"]
            configure["tests"].append(trial(cmd, out / f"scale-j{jobs}-w{workers}.log", run_env))
    # A separate trial measures stop latency, not RSS/CPU of the scale matrix.
    run_env = dict(env, TIMETABLE_PERF_WORKERS=str(max(args.widths)))
    configure["tests"].append(trial([binary, "-test.v", "-test.timeout=30s",
                                     "-test.run=^TestSyntheticSemesterStop$"], out / "stop.log", run_env))
    if args.persisted:
        run_env = dict(env, TIMETABLE_PERF_PERSIST="1")
        cmd = [binary, "-test.v", "-test.timeout=5m", "-test.run=^TestSyntheticSemesterPersistedPhases$"]
        configure["tests"].append(trial(cmd, out / "persisted-phases.log", run_env))
    if args.profiles:
        cmd = [binary, "-test.run=^$", "-test.bench=^BenchmarkSyntheticSemesterPhases$",
               "-test.benchtime=3x", "-test.count=3", "-test.timeout=5m",
               f"-test.cpuprofile={out / 'cpu.pprof'}", f"-test.memprofile={out / 'heap.pprof'}"]
        configure["tests"].append(trial(cmd, out / "phases.log", env))
    (out / "summary.json").write_text(json.dumps(configure, indent=2) + "\n", encoding="utf-8")
    return int(any(row["exit_code"] for row in configure["tests"]))


if __name__ == "__main__":
    if not sys.platform.startswith("linux"):
        sys.exit("This runner uses Linux wait4 RSS accounting; run the Go tests directly on other platforms.")
    sys.exit(main())
