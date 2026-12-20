# Timetable — Full Project Knowledge Base

This file is the **single-page learning base** for the project. It summarizes the architecture,
algorithms, module map and cross-module data flows. Every section ends with pointers to the exact
source files where the corresponding logic lives, so you can open those files to read the real code.

Project: **Self-hosted system for automatic generation and editing of university timetables**
(the `timetable_lat` / istu-pro-dev stack).

- Language of design docs: mostly **Russian**, code comments: **English** — both are used in this repo.
- Backend: **Go** (module `github.com/istu-pro-dev/timetable/backend`), tests via the Go test framework + sqlc.
- Frontend: **React 19 + TypeScript + Vite + Tailwind + React Query + react-router + vitest/oxlint/prettier**.
- Storage: **PostgreSQL 17** (pgx, goose migrations, sqlc-generated queries).
- Deployment: **docker compose** (postgres + api + web via Caddy).

---

## 1. TL;DR — what the system does

1. Reference data (buildings, room types, rooms + availability, groups + subgroups, teachers + availability, disciplines, time grid, periods, curriculum items) is stored in PostgreSQL.
2. An admin starts a **generation job** (`POST /api/schedule-jobs`).
3. Backend loads the problem into the in-memory engine (`engine.Problem` / `engine.Schedule`), runs:
   - **Stage A** — build a *feasible* schedule (DSatur graph colouring + repair/backtracking + room assignment);
   - **Stage B** — optimize soft penalties with **Simulated Annealing** over the feasible solution (anytime, checkpointable, resumable).
4. The best schedule is persisted (schedule + assignments + audit + solver checkpoint/state) and exposed via `GET /api/schedules`, progress via `GET /api/schedule-jobs/{id}`.
5. Any edit — human drag&drop, MCP AI-agent tool, or solver move — goes through the **same pipeline**:
   `EvaluateMove` (dry run) → hard check + soft delta → `CommitMove` (persist + audit in one transaction).
6. An AI agent can also **review** an observed timetable (Excel/Tandem/TTX import → hard + soft analysis).

---

## 2. Repository layout (map of the map)

```
/home/gleb/projects/timetable_lat/timetable/
├── backend/                        Go module: github.com/istu-pro-dev/timetable/backend
│   ├── api/                         OpenAPI spec + spec.go, handlers grouped by domain
│   │     (availability, crud, curriculum, dataset, demo, errors, generation, helpers, reference,
│   │      review, router, schedules, timegrid, weight_profile; *_test)
│   ├── cmd/
│   │     ├── server/main.go        HTTP API entrypoint (single binary: API + solver workers)
│   │     ├── seed/main.go          loads demo dataset
│   │     ├── synthetic-dataset/   builds synthetic workload from a source workbook
│   │     └── ttx/main.go            CLI: convert / check / improve ttx files
│   ├── data/istu-synthetic-dataset.json
│   └── internal/
│       ├── api/                    HTTP handlers (see above)
│       ├── auth/                   JWT, refresh sessions, RBAC, rate limit, password, principal, service
│       ├── domain/                 shared value types: time grid, slots, parity, audiences
│       ├── edit/                   EvaluateMove / CommitMove service + JSON slot conversion
│       ├── engine/                  in-memory model: Problem, Schedule, hard checks, soft eval, moves
│       │   ├── hard/               H1–H8 hard constraint checker
│       │   ├── soft/               soft criteria + weighted penalty evaluator
│       │   ├── move/               Move types + Apply/Validate (dry-run semantics)
│       │   ├── enginetest/         engine test helpers
│       │   ├── itc/                ITC-2007 benchmark instances + test harness
│       │   └── (problem.go, schedule.go, doc.go, fixture_test.go)
│       ├── generation/             orchestrates solver run + persists Result
│       ├── httpx/                  httpx: JSON envelope errors, DecodeJSON
│       ├── ingest/                  file → ttx.Batch adapters (ttx, sheet, tandem)
│       ├── mcp/                     MCP server package (currently a doc-only placeholder)
│       ├── review/                  analyze an observed timetable (ttx batch → report)
│       ├── solver/                  conflict graph, DSatur, repair, room assignment, stage A/B
│       │   └── stageb/             stage B optimizer + checkpoint state + move checker
│       ├── snapshot/                .rasp snapshot format design/placeholder
│       ├── store/                   PostgreSQL access: Store, db (sqlc), migrations, queries, audit, loader
│       └── workload/                synthetic workload aggregation from observed timetables
├── frontend/
│   └── src/
│       ├── app/                    entry point, route table, providers, layout and global cascade
│       ├── pages/                  scheduler, timetable, status, legacy review
│       ├── widgets/                dataset editor and its forms
│       ├── features/               weight profile editing and schedule export
│       ├── entities/               datasets, jobs, schedules, sessions, weights, review reports
│       └── shared/                 HTTP client, TTX handoff contract and test setup
├── deploy/                         docker-compose.yml, Caddyfile, .env.example
├── docs/                            design docs (see §11)
├── Makefile, go.work, go.work.sum
├── README.md, CONTRIBUTING.md, LICENSE
└── docs.md                         ← this file
```

---

## 3. Architecture

### 3.1 Layered view

```
┌────────────────────────────────────────────────────────────┐
│ frontend/  React SPA (pages, visualizer, api clients)      │
└───────────────▲───────────────────────────────▲────────────┘
                │  REST + auth cookies / Bearer │  (progress: job status / WS design)
                │  JSON: {"error":{...}}       │
┌───────────────┴───────────────────────────────┴────────────┐
│ backend/cmd/server (single binary: HTTP API + solver workers)│
│                                                             │
│  internal/api        handlers: reference CRUD, time grid,     │
│                      curriculum, weight profiles, dataset,   │
│                      demo, schedules, schedule-jobs, review   │
│  internal/generation orchestrates: LoadProblem → StageA → │
│                      StageB → persist                              │
│  internal/edit       Evaluate/Commit for human/AI/solver      │
│  internal/review     analyze observed timetable              │
│  internal/auth       JWT/sessions/RBAC middleware             │
│                                                             │
│        │  uses  │                                        │
│        ▼        ▼                                        │
│  internal/engine ──► internal/domain                      │
│      (Problem, Schedule, hard, soft, move)                 │
│  internal/solver ──► internal/engine, internal/domain     │
│      (graph, DSatur, repair, rooms, stageA, stageB)       │
│                                                             │
│  internal/store ──► internal/store/db (sqlc), migrations   │
└───────────────────────────────▲────────────────────────────┘
                                │  PostgreSQL
```

### 3.2 Dependency direction (enforced by design, see `backend/docs/architecture/code-layout.md`)

```
api ─┼─► engine ──► domain
     ┼─► solver ─┘
     ┼─► snapshot ──► domain
     ┼─► store  ──► domain
     ┼─► auth   ──► domain
mcp ─┘
generation ─► solver/stageb, engine, store
edit      ─► engine (move/hard/soft), store, domain
review    ─► engine, ingest, domain, soft
ingest    ─► engine (via ttx), ...
workload  ─► ingest, seed, store
```

**Key architectural rule:** `engine` must not depend on `store`. The store loads data and *builds* an
in-memory `engine.Problem`; all constraint logic stays pure and unit-testable.

### 3.3 Runtime composition (`backend/cmd/server/main.go`)

- Reads env: `DATABASE_URL` (optional — without DB, data endpoints answer 503), `HTTP_ADDR` (default `:8080`), `SOLVER_PARALLELISM` (multistart width per job; default `max(1, GOMAXPROCS-1)`),
  auth config (`APP_ENV`, `JWT_SECRET`, `COOKIE_SECURE`, `TRUST_PROXY`, `ADMIN_LOGIN`, `ADMIN_PASSWORD`).
- `store.Open` + `store.Migrate` (goose) if DB is set.
- `auth.NewService(...).Bootstrap(...)` creates the first admin from env credentials.
- Builds `api.NewRouter(api.Deps{Store, Auth, Logger, AllowDemoSeed})`.
- Graceful shutdown via `signal.NotifyContext(SIGINT/SIGTERM)` + `http.Server.Shutdown` (15s timeout).

### 3.4 In-process solver execution

The design (and `code-layout.md`) says the API binary contains "API + solver workers". In the current
code the solver runs as in-process components driven by the **job manager** in `backend/internal/api/generation.go`
(`jobManager`: jobs map, worker pool = **1**, start/stop/continue/get/list — one generation job
runs at a time, the rest queue). Solver stage components
(`stageb.Optimizer`, `solver.BuildFeasible`) are plain Go types run in goroutines inside the API
process. **Multistart:** `generation.Solve` launches `SOLVER_PARALLELISM` (default
`max(1, runtime.GOMAXPROCS(0)-1)`) independent solvers per job in goroutines; each runs stage A+B
on its own `engine.Schedule` with seed `base + index`, sharing the read-only `engine.Problem` and
`solver.Graph`; best is chosen by fewer unplaced → fewer hard → lower soft → lower solver number;
`stop_when_zero` cancels the rest; cancellation/`/stop` stops all and saves best-so-far; progress
reports the best schedule across solvers and sums steps attempted in the current job; exactly one schedule is saved per job;
`/continue` starts N solvers from the best checkpoint with a fresh time budget and rescored weights. Job pool = 1 so jobs don't share cores.
`stageb.Optimizer.Best` uses `atomic.Pointer` for the best snapshot.

---

## 4. Module map (backend)

| Package | Responsibility | Key files |
|---|---|---|
| `internal/domain` | Value types: `Day`, `Parity`, `Slot`, `Grid`, audiences (`Member`, `Audience`), IDs | `time.go`, `audience.go`, `doc.go` |
| `internal/engine` | In-memory model: `Problem` (+`Input`/`NewProblem` validation), `Schedule` (+occupancy counters, `Place/CanPlace/Unplace/SetPinned`), hard/soft/move helpers live in subpackages | `problem.go`, `schedule.go`, `doc.go` |
| `internal/engine/hard` | Hard rules **H1–H8**, `Policy` (Hard/HeavySoft/Off), `Violation`, `Check`, `Split`, `Involving` — **single source of truth** for schedule correctness | `hard.go` (+`hard_test.go`) |
| `internal/engine/soft` | Soft criteria (10), `Weights`, `DefaultWeights`, `Evaluator`, scopes (GroupDay/TeacherDay/TeacherWeek/Item/Lesson/Room), `Full`/`Measure`/`AddLesson`, delta computation | `soft.go` (+`soft_test.go`) |
| `internal/engine/move` | `Move{Changes}`, builders `Relocate/ChangeRoom/Swap/Unplace/Pin`, `Validate`, `Apply` (atomic batch; swap evaluated as one state) | `move.go` (+`move_test.go`) |
| `internal/engine/enginetest`, `internal/engine/itc` | Test fixtures + ITC-2007 benchmark instances | `enginetest/*`, `itc/*` |
| `internal/solver` | Conflict graph, DSatur, repair, room assignment, stage A orchestration | `graph.go`, `dsatur.go`, `repair.go`, `rooms.go`, `stagea.go`, `*_test.go` |
| `internal/solver/stageb` | Stage B: **Simulated Annealing**, checker, options/state/snapshot/stats | `stageb.go`, `check.go`, `*_test.go` |
| `internal/generation` | Job orchestration: `Solve` (stage A+B in memory), `Generate` (load → solve → save), `Progress`/`Preview`/`Result`, weights snapshot | `generation.go`, `generation_test.go` |
| `internal/edit` | Human/AI edit pipeline: JSON `Slot` conversion, `Service.Evaluate`, `Service.Commit` (persist + audit in one tx) | `edit.go`, `edit_test.go` |
| `internal/review` | `Analyze(ttx.Batch)` → `Report`: hard violations + soft criteria + per-entity scores; policy adapted to missing data | `review.go`, `improve.go`, `*_test.go` |
| `internal/store` | `Store` facade, `WithAudit`, `InTx`, `LoadProblem`; DB access via sqlc `internal/store/db`; SQL in `internal/store/queries`; goose migrations | `store.go`, `audit.go`, `loader.go`, `migrate.go`, `errors.go`, `fs.go`, `doc.go`, `migrations/*.sql`, `queries/*.sql` |
| `internal/auth` | Login/logout/refresh/me, JWT (HS256 access 15 min, refresh session 30 days), RBAC (`Require`, `RoleAdmin`), login rate limit, argon2id password | `service.go`, `token.go`, `middleware.go`, `ratelimit.go`, `password.go`, `principal.go`, `config.go` |
| `internal/ingest` | Detect + convert uploaded files → `ttx.Batch`: `Load` → sheet adapters (generic xls/xlsx) → `tandem` (Тандем Университет T1) → `ttx` (JSON Lines) | `ingest.go`, `sheet/*`, `tandem/tandem.go`, `ttx/ttx.go` |
| `internal/workload` | Turn observed timetable data into synthetic curriculum load | `aggregate.go` |
| `internal/snapshot` | `.rasp` snapshot format + exporter/importer (design stage) | `doc.go` |
| `internal/mcp` | MCP server package for AI agents (doc placeholder so far) | `doc.go` |
| `internal/httpx` | JSON error envelope `{"error":{"code","message"}}`, decode helpers | `httpx.go` |

### 4.1 Frontend module map

| Area | Location under `frontend/src` | Purpose |
|---|---|---|
| App | `app/main.tsx`, `app/router/`, `app/ui/`, `app/styles/` | Startup, query provider, navigation, and stylesheet order. Routes are `/` and `/make-timetable` for generation, `/vizualize-timetable` for visualization, `/review` as a redirect, and `/status` for API status. |
| Scheduler | `pages/scheduler/` | Authenticated workspace, data status, generation job lifecycle, live preview and saved schedules. |
| Timetable | `pages/timetable/` | File import and TTX handoff, selection and view preferences, timetable grids, comparisons and violations. |
| Review | `pages/review/`, `entities/review-report/` | Legacy review screen and the report contract used by both review and timetable. |
| Dataset editor | `widgets/dataset-editor/`, `entities/dataset/` | Dataset forms, JSON import, validation and dataset API. |
| Weights and export | `features/edit-weight-profile/`, `features/export-schedule/` | Weight profile editor, TTX serialization and Excel download. |
| HTTP and domain APIs | `shared/api/`, `entities/` | Common HTTP transport with session refresh and domain-specific endpoints and models. |

The frontend follows [Feature-Sliced Design](https://feature-sliced.design/docs/reference/layers).
Across slices, import from the lower layer's public `index.ts` using `@/`. Within a slice, use
relative imports. The schedule exposes its lesson type to generation jobs through the entity
reference `entities/schedule/@x/generation-job.ts`. Keep page-specific UI and state in the page's `ui` and `model` segments.
The app stylesheet entry imports slice styles in cascade order.

#### Frontend migration plan

1. Establish the app entry point, route table, aliases and shared HTTP transport. Map existing
   endpoints to domain slices and keep the route and storage contracts.
2. Decompose the generation workspace into session, job and result flows. Split the dataset editor
   into draft state, JSON import, per-step forms and workload summary. Extract the weight profile
   workflow and export code.
3. Decompose timetable visualization into file loading, selection state and individual screens.
   Share the report contract with the legacy review screen and split its upload and result UI.
4. Integrate the slice APIs and styles. Verify route behavior, import direction, type checking,
   lint, the frontend tests and the production build.

---

## 5. How modules work together (cross-module flows)

### 5.1 Generation flow (the core happy path)

```
React (SchedulerPage)
  │  POST /api/schedule-jobs {name, budget_seconds, seed, weights?, stop_when_zero, continuation_of?}
  ▼
api (generation.registerGeneration → postScheduleJob → jobManager.start)
  │  jobManager.run(ctx, actor, in, job)
  ▼
generation.Service.Generate(ctx, actor, opt, report)
  │  st.LoadProblem(ctx)                 ─► store/loader.go → db queries → engine.Problem
  │  Solve(ctx, p, opt, report)
  │     │  Stage A: solver.BuildFeasible(solver.NewGraph(p), sch, StageAOptions{Seed, RepairTime, Policy})
  │     │      DSatur(g, s, seed) → leftovers → Repair(g, s, leftovers, RepairOptions{...})
  │     │      → AssignRooms(s) → forcePlace leftovers (fallback, HeavySoft policy)
  │     │  Stage B: stageb.New(g, sch, stageb.Options{Weights, Budget, Seed, Resume, StopWhenZero, OnProgress})
  │     │      → optimizer.Run(ctx) → best snapshot, state checkpoint
  │     ▼
  │  save(ctx, actor, p, sch, result, weights, weightProfileID)
  │     │  store.WithAudit(ctx, actor, Change{Entity:"schedule",...}, fn)
  │     │      fn: db.CreateSchedule → db.UpdateScheduleWeights → db.UpsertAssignment×n
  │     ▼
  │  Result{ScheduleID, Placed, HardViolations, SoftPenalty, Steps, Duration, Violations, Soft[], WeightsSnapshot, StageBState}
  ▼
api returns jobView (status running → completed, result, stageBState)
  ▼
React polls GET /api/schedule-jobs/{id} (or receives progress) → shows progress/preview →
React reads GET /api/schedules/{id} when done.
```

Continuation: `POST /api/schedule-jobs/{id}/continue` re-enters stage B from a saved `stageb.State`
(checkpoint: step, elapsed, temperature, RNG, current assignments, best snapshot).

### 5.2 Edit flow (human / AI / solver — one pipeline)

```
Change {Lesson, To Slot/Room/Pinned}  (JSON slot: {"day":"TU","period":3,"parity":"every"})
  │
  ▼
edit.Service.Evaluate(ctx, scheduleID, changes)
  │  toMove(p, sch, changes) → move.Move
  │  move.Validate (structural only: slot in grid, parity matches lesson, room exists)
  │  move.Apply(sch, m) on a scratch copy → returns undo (dry run)
  │  engine/hard.Check + engine/soft delta (Evaluator scopes)
  │  → Evaluation{Move, HardViolations, SoftDelta,...}
  │
edit.Service.Commit(ctx, actor, scheduleID, changes, reason)
  │  evaluate again on current state
  │  write placements back into schedule + single store transaction with audit row
  │  (EXCLUDE constraints in DB make hard conflicts physically un-writable — double booking protection)
  ▼
```

All three editors (drag&drop UI, MCP agent `commit`, solver move) funnel into `move.Move` → `Evaluate` → `Commit`.

### 5.3 Review flow

```
POST /api/review  (ttx batch: Excel (Tandem)/TTX JSON Lines)
  │
  ▼
ingest.Load / ttx.Batch → engine.Problem (engine.NewProblem) → Schedule
  │  every lesson placed as PUBLISHED (pinned) → hard.Check with policy adjusted to missing data
  │  soft criteria (soft.Evaluator.Full) → per-criterion + per-entity (group/teacher) scores
  │  → Report{Violations, Soft, Scores, Issues, Notes}
  ▼
React ReviewPage: upload → report → ViolationsPage + MergePanel (merge multiple reports)
```

### 5.4 Ingest flow

```
File upload (admin: /api/dataset, /api/demo/dataset, template download)
  │  ingest.Load(name, data) → detect ttx JSON Lines vs spreadsheet (sheet.IsSpreadsheet)
  │     → sheet.Read (xls BIFF8/xlsx, cell grid + merged ranges)
  │     → tandem.Detect / tandem.Convert (Тандем T1 layout)
  │     → ttx.Read (JSON Lines batch)
  ▼
ttx.Batch → engine.Problem / workload / review / synthetic-dataset CLI
```

---

## 6. Algorithms

### 6.1 Hard constraints (source of truth: `backend/internal/engine/hard/hard.go`)

| Code | Rule | Meaning |
|---|---|---|
| **H1** | `H1TeacherBusy` | Teacher double-booked |
| **H2** | `H2GroupBusy` | Group/subgroup/stream double-booked |
| **H3** | `H3RoomBusy` | Room double-booked |
| **H4** | `H4Availability` | Teacher/room unavailable in slot |
| **H5** | `H5RoomType` | Room type does not suit lesson |
| **H6** | `H6Capacity` | Room too small for audience |
| **H7** | `H7Completeness` | Lesson not placed / no room |
| **H8** | `H8SameDay` | Same curriculum item twice in one day / daily load exceeded |

`hard.Policy` maps each rule to `Strictness`: `Hard` (violation = invalid), `HeavySoft` (allowed but
heavily penalized — used by stage A fallback for forced lessons), `Off` (disabled).

### 6.2 Soft criteria (source: `backend/internal/engine/soft/soft.go`)

10 criteria with stable JSON keys (`Criterion.Key()`) and default weights (`soft.DefaultWeights()`):

| Criterion | Key | Default weight |
|---|---|---|
| Gaps | `gaps` | 5 |
| Building transitions | `corpus_transitions` | 5 |
| Teacher compactness | `teacher_compactness` | 1 |
| Min working days | `min_working_days` | 2 |
| Curriculum compactness | `curriculum_compactness` | 2 |
| Room stability | `room_stability` | 1 |
| Capacity waste | `room_capacity_waste` | 1 |
| Edge slots | `edge_slots` | 2 |
| Room count | `room_count` | 0 (disabled by default) |
| Preferences | `teacher_preferences` | 5 |

Soft total = Σ(value × weight); each is evaluated per scope: GroupDay, TeacherDay, TeacherWeek, Item, Lesson, Room.
Move deltas are measured on touched scopes only (ScopeSet + Evaluator.AddLesson + Measure).

### 6.3 Conflict graph and domains (source: `backend/internal/solver/graph.go`)

- Vertices = lessons. Edges (`Adj`) = lessons that cannot share a slot (same teacher or overlapping audiences).
- `Domain[l]` = candidate slots (grid positions with correct parity for the lesson's biweekly-ness, minus teacher-unavailable cells minus cells without a suitable free room).
- `Siblings[l]` = other lessons of the same curriculum item (H8: no repeats within a day).
- Equivalence documented in ADR-0001: graph-colouring view (colours = slots) ≡ occupancy-cell model (cell = (day, period, week∈{odd,even})).

### 6.4 Stage A — build feasible schedule (`backend/internal/solver/stagea.go`, `dsatur.go`, `repair.go`, `rooms.go`)

1. **DSatur** (`solver/dsatur.go`): heap keyed by saturation (free-slot count), tie-break by degree then seeded random; slot choice = least-constraining-value (impact = number of unplaced neighbours losing an option), room = suitable free room (capacity ≥ audience, available, prefer smallest). Deterministic per seed; returns unplaced leftovers.
2. **Repair** (`solver/repair.go`): conflict-directed back-tracking search with forward checking, MRV, tabu tenure, eviction; bounded by deadline (default 10s) / max steps.
3. **AssignRooms** (`solver/rooms.go`): room assignment for a time position = bipartite matching/min-cost (fewest empty seats), parity-aware, pinned lessons keep rooms.
4. **Fallback** (`stagea.forcePlace`): if repair fails → force lessons into the slot with fewest hard violations (cost: H1/H2 conflicts ×10, H8 ×3, teacher unavailability ×5, room-fit penalties), room chosen by fit; forced lessons → their broken rules become `HeavySoft` (design §5) instead of failing.

### 6.5 Stage B — Simulated Annealing (`backend/internal/solver/stageb/stageb.go`)

- Moves: **Relocate** (50%), **Swap** (35%), **ChangeRoom** (15%); optional change penalty (default behavior adds one "put-back" move per 10 to escape random relocations).
- Cost = `soft.Total(weights) + ChangePenalty × changes + hardWeight × conflicts` (`hardWeight = 1e6` so hard conflicts dominate; infeasible starts get repaired first).
- Acceptance: `dc <= 0` → accept; else accept with probability `exp(-dc / temp)` (SA). Temperature schedule: auto-calibrated `T0` (samples 2000 feasible moves; accepts average uphill move w.p. 0.3, `TEnd = T0/1000`), cooled as `T = T0 * (TEnd/T0)^(frac)`.
- Anytime: stop on budget (default 60s), `MaxSteps`, context cancel, or `StopWhenZero` (no conflicts AND zero soft penalty).
- Best snapshot kept in `atomic.Pointer[Snapshot]`; progress via `OnProgress`; checkpoint state (`State`: step, elapsed, temperature, RNG, current, best) for resume.
- Local move feasibility judged by `stageb/checker.go` `local(l)` — O(lesson) conflict counting from occupancy counters, only `Hard`-strict rules counted.

### 6.6 Move evaluation details (`backend/internal/engine/move`, `soft`)

- A `Move` is a **batch** of changes; moves are applied atomically (swap = one state).
- Delta evaluation: `Evaluator.AddLesson` accumulates affected scopes (Item/Lesson/GroupDay/TeacherDay/TeacherWeek/Room) before and after; soft delta = `Measure(after) − Measure(before)`; conflicts delta via checker; `feasible = after_conflicts ≤ before_conflicts`.

---

## 7. Storage & data model (summary)

Migrations `backend/internal/store/migrations/00001..00006`:

| # | File | Adds |
|---|---|---|
| 1 | `00001_core_schema.sql` | `time_grid` (single row: days, periods_per_day — see ADR-0001), `periods`, `buildings`, `room_types`, `rooms`, `groups`, `subgroups`, `teachers`, `disciplines`, `teacher_availability`, `room_availability`, `curriculum_items`, `curriculum_audience`, `lessons` |
| 2 | `00002_double_booking_exclusions.sql` | `assignments.cells int4range` (generated, week parity aware), teacher/room **GiST EXCLUDE** constraints (`WITH &&`), audience cube overlap exclusion, parity-mismatch trigger, teacher backfill |
| 3 | `00003_audit_log.sql` | audit log table |
| 4 | `00004_users_sessions.sql` | users + sessions |
| 5 | `00005_weight_profiles.sql` | weight profiles + `schedules.weights_snapshot`, `weight_profile_id` |
| 6 | `00006_schedule_jobs.sql` | solver job history (`schedule_jobs`) |

Other storage pieces: `internal/store/queries/*.sql` (sqlc), `internal/store/db/*` (generated), `internal/store/audit.go` (`Actor{Type,ID,ViaAssistant}`, `Change{Entity,EntityID,Before,After,Diff}`), `internal/store/loader.go` (`LoadProblem`).

DB-level hard enforcement: `EXCLUDE USING gist (schedule_id WITH =, teacher_id WITH =, cells WITH &&)` etc. — physical double-booking prevention (design §7).

---

## 8. API surface (route groups)

Base: `/api`. Spec: `backend/api/openapi.yaml` (+ test `backend/api/openapi_test.go` enforcing sync with handlers). Error envelope: `{"error":{"code":...,"message":...}}`; codes like `validation_failed`, `already_exists`, `in_use`, `invalid_reference`.

| Group | Endpoints |
|---|---|
| Health/meta | `GET /api/healthz`, `GET /api/openapi.yaml` |
| Auth | `POST /api/auth/login|refresh|logout`, `GET /api/auth/me` (+ refresh-session logic) |
| Reference CRUD (read: any user, write: admin) | buildings, room-types, rooms (+`/availability`), groups (+`/subgroups`), teachers (+`/availability`), disciplines, time-grid, periods, curriculum-items |
| Weight profiles | `GET|POST /api/weight-profiles`, `GET|PUT|DELETE /api/weight-profiles/{id}` |
| Dataset (admin) | `GET /api/dataset/template`, `POST /api/dataset`, `GET|POST /api/demo/dataset` |
| Generation jobs (admin) | `POST /api/schedule-jobs`, `GET /api/schedule-jobs`, `GET /api/schedule-jobs/{id}`, `POST /api/schedule-jobs/{id}/stop`, `POST /api/schedule-jobs/{id}/continue` |
| Schedules (read mostly) | `GET /api/schedules`, `GET /api/schedules/{id}` |
| Review | `POST /api/review` |
| Availability overrides | `GET|PUT .../availability` (teachers/rooms) |

---

## 9. Frontend ↔ backend integration points (where to look)

- Session and refresh retry use `frontend/src/entities/session/` and `frontend/src/shared/api/`.
- Generation uses `frontend/src/pages/scheduler/`, `frontend/src/entities/generation-job/`
  and `frontend/src/entities/schedule/`.
- Review upload and visualization use `frontend/src/entities/review-report/`,
  `frontend/src/pages/timetable/` and `frontend/src/pages/review/`.
- Dataset import and summary use `frontend/src/widgets/dataset-editor/` and
  `frontend/src/entities/dataset/`.
- Weight settings use `frontend/src/features/edit-weight-profile/` and
  `frontend/src/entities/weight-profile/`.
- TTX and Excel export use `frontend/src/features/export-schedule/`.

---

## 10. Data & exchange formats

- **ttx/1** — JSON Lines exchange format (`backend/internal/ingest/ttx/ttx.go`): one JSON record per line, `"kind"` field discriminates record type (periods, lessons, rooms, groups, teachers, sources…). Adapters: Tandem (`adapter: "tandem-xls-t1"`), generic spreadsheet, raw ttx.
- **Spreadsheet**: `backend/internal/ingest/sheet/*` (`xls.go` BIFF8, `xlsx.go`, `cfb.go`, `sheet.go` cell grid + merges).
- **`.rasp`** snapshot format: design in `backend/internal/snapshot/doc.go` + `docs/timetabling-algorithms-architecture.md` §11 (JSON: format, format_version, generated_at, source{run_id,checkpoint_seq,branch_id,objective_weights}, quality{penalty,progress_from_start_pct}, reference_data, assignments[{lecture_id,group_id,teacher_id,discipline_id,day,period,room_id,pinned}], checksum sha256). Planned extension format; code is design-stage only.
- **DB checkpoint**: `solver/stageb.State` persisted via `schedule_jobs`/schedules (stageBState).

---

## 11. Existing design documents (docs/) — read these for deep context

| File | Topic |
|---|---|
| `docs/timetabling-problem-research.md` | Problem statement, hard H1–H8, soft criteria — **requirements source** |
| `docs/timetabling-algorithms-architecture.md` | Algorithms & architecture design (§1 graphs → §2 NP-hardness → §3 pipeline → §4 complexity → §5 infeasible fallback → §6 deploy → §7 DB → §8 multi-start → §9 checkpoints → §10 edit/MCP → §11 .rasp → §12 ExportData → §13 modes → §14 config → §15 publish → §16 RBAC → §17 debts → §18 input forms → §19 testing → §20 decisions, §21 sources) |
| `docs/architecture/adr-0001-time-and-audience-model.md` | **ADR-0001**: week parity + subgroups/streams model; `Slot = (Day, Period, Parity)`, occupancy cells |
| `docs/architecture/code-layout.md` | Code layout, dependency direction, dev commands, auth env vars, REST error semantics, curriculum-item lesson generation |
| `docs/architecture/db.md` | DB schema, ER diagram, EXCLUDE constraints, triggers |
| `docs/flexible-data-model.md` | Flexible data model |
| `docs/roadmap/unified-timetable-lifecycle.md` | Roadmap: unify `/make-timetable` + `/vizualize-timetable` lifecycle |
| `docs/dev/seed.md` | Demo seed dataset |
| `docs/dev/weight-profiles-progress.md` | Weight profiles / weight progress (2026-11-26) |
| `docs/ai-move-policy-discussion.md` | Discussion: teaching the AI to improve timetables via moves (RL/labeling ideas) |

---

## 12. Where to find what information (quick lookup)

| You want to understand / find… | Open this file(s) |
|---|---|
| Domain time model (days, periods, parity, grid, slots) | `backend/internal/domain/time.go`, `backend/internal/domain/doc.go`, `docs/architecture/adr-0001-time-and-audience-model.md` |
| Audience/subgroup/stream model | `backend/internal/domain/audience.go`, ADR-0001 |
| In-memory schedule & occupancy counters | `backend/internal/engine/schedule.go` |
| Problem building/validation (resources, lessons, units, divisions) | `backend/internal/engine/problem.go` |
| Hard constraint implementation (H1–H8) | `backend/internal/engine/hard/hard.go` |
| Soft criteria & penalty evaluator | `backend/internal/engine/soft/soft.go` |
| Move types & dry-run/apply semantics | `backend/internal/engine/move/move.go` |
| Feasibility stage (DSatur) | `backend/internal/solver/dsatur.go`, `backend/internal/solver/graph.go` |
| Repair / backtracking | `backend/internal/solver/repair.go` |
| Room assignment | `backend/internal/solver/rooms.go` |
| Stage A orchestration | `backend/internal/solver/stagea.go` |
| Stage B optimizer (SA) | `backend/internal/solver/stageb/stageb.go`, `backend/internal/solver/stageb/check.go` |
| Generation orchestration | `backend/internal/generation/generation.go` |
| Edit pipeline (Evaluate/Commit) | `backend/internal/edit/edit.go` |
| Solver job manager (start/stop/continue) | `backend/internal/api/generation.go` |
| DB schema & migrations | `backend/internal/store/migrations/*.sql`, `backend/internal/store/queries/*.sql`, `backend/internal/store/db/*` |
| Audit | `backend/internal/store/audit.go` |
| Auth/RBAC | `backend/internal/auth/*.go` |
| HTTP error format / helpers | `backend/internal/httpx/httpx.go`, `backend/internal/api/errors.go`, `backend/internal/api/helpers.go` |
| File ingest adapters | `backend/internal/ingest/*.go`, `backend/internal/ingest/*/*.go` |
| Review analysis | `backend/internal/review/review.go` |
| Snapshot format | `backend/internal/snapshot/doc.go`, design doc §11 of `docs/timetabling-algorithms-architecture.md` |
| Frontend generation UI | `frontend/src/pages/scheduler/`, `frontend/src/entities/generation-job/` |
| Frontend visualizer | `frontend/src/pages/timetable/` |
| Frontend review UI | `frontend/src/pages/review/`, `frontend/src/entities/review-report/` |
| Tests / benchmarks | `backend/internal/engine/itc/` (ITC-2007), `backend/internal/solver/*_test.go`, `backend/internal/engine/*_test.go`, `frontend/src/**/*.test.ts(x)` |

---

## 13. Key design decisions worth remembering

- **One pipeline for edits**: human / AI / solver all use `Move` → `Evaluate` (dry run) → `Commit`; AI = `ai_agent` role principal (`backend/internal/auth` + `backend/internal/mcp`).
- **Hard constraints are never "soft" by default**; when stage A cannot place everything it forces lessons and downgrades broken rules to `HeavySoft` — reported to admin as an explicit violation list.
- **DB enforces hard constraints** via EXCLUDE constraints even if in-memory bugs exist (defense in depth).
- **Week model**: 2-week cycle; parities `every|odd|even`; an `every` lesson occupies 2 cells, odd/even — 1 cell each; occupancy tracked as flat arrays `[resource][cell]`.
- **Single admin** assumption; no concurrent-edit conflict resolution (design decision).
- **Solver anytime**: no optimality proof — stop by budget/`StopWhenZero`/cancel; best-so-far persisted.
- **Weight profiles**: effective weights stored as `weights_snapshot` on schedule + optional `weight_profile_id`; localStorage restore of last positive weights on frontend.

---

## 14. Dev commands (quick reference)

| Command | Purpose |
|---|---|
| `make dev` | API `:8080` + Vite dev server (`/api` proxied) |
| `make lint` / `make test` / `make build` | backend golangci-lint, backend `go test -race`, frontend oxlint+prettier+tsc+vitest, full builds |
| `make up` / `make down` | docker compose stack (postgres + api + web) |
| `make seed` | load demo dataset |
| `make sqlc` | regenerate sqlc Go code |
| Health: `curl localhost:8080/api/healthz` → `{"status":"ok"}` |

---

*This knowledge base was generated by exploring the repository. For normative design text see the
`docs/` directory and the source files referenced above; code comments (English) and design docs
(Russian) are kept in sync by the team.*
