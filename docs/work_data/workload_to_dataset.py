#!/usr/bin/env python3
"""workload_to_dataset.py — «Планируемые потоки» (xlsx из Тандема) -> timetable-dataset v2.

Берёт выгрузку нагрузки (одна строка = поток × вид занятий × преподаватель) и собирает
из неё groups / subgroups / teachers / disciplines / curriculum_items.

Чего в выгрузке нет (сетка времени, аудитории, корпуса, типы аудиторий) — берётся из
--base (любой готовый dataset v2, например backend/data/istu-synthetic-dataset.json).
Без --base подставляется заглушка (см. stub_reference), её нужно заменить на реальные аудитории.

Пример:
  python workload_to_dataset.py нагрузка.xlsx -o dataset.json --base istu-synthetic-dataset.json
  python workload_to_dataset.py нагрузка.xlsx -o upload.json --base base.json --wrap   # для POST /api/dataset

Только стандартная библиотека + openpyxl.
"""
from __future__ import annotations

import argparse
import collections
import json
import os
import re
import sys
from dataclasses import dataclass, field
from typing import Any

import openpyxl

FORMAT, VERSION = "timetable-dataset", 2

# ---------------------------------------------------------------- конфиг по умолчанию
DEFAULT_CONFIG: dict[str, Any] = {
    # Вид потока -> kind датасета
    "kinds": {"Л": "lecture", "П": "seminar", "ЛБ": "lab"},
    # kind -> код типа аудитории (должен существовать в room_types базового датасета)
    "room_types": {"lecture": "lecture", "seminar": "seminar", "lab": "computer"},
    # переопределения по названию дисциплины: первое совпавшее правило выигрывает
    # {"match": "регулярка", "room_type": "gym", "kinds": ["seminar"]}  (kinds необязательно)
    "discipline_room_rules": [],
    # Проверенные обозначения из нагрузки -> ключи справочника кафедр сервера.
    "department_keys": {},
    # какие типы мероприятий в «(… , Д № 123)» брать: Д — дисциплина; ПП/УП — практики, ВКР, ГЭ — пропускаем
    "event_kinds": ["Д"],
    # формы обучения, которые берём (в Строках: очн / заочн / очно-заочн)
    "forms": ["очн"],
}

# ---------------------------------------------------------------- модель
@dataclass
class Row:
    n: int                      # номер строки в xlsx
    stream: str
    kind_raw: str
    stream_type: str            # Г / ПГ / П
    event: str
    hours: Any
    teacher_raw: str
    teacher_full: str
    division: str               # «Способ деления»
    element: str                # «Элемент деления»
    n_groups: Any
    n_students: Any
    lines: str                  # «Строки»
    # вычисляемое
    groups: list[str] = field(default_factory=list)
    entries: list[dict] = field(default_factory=list)   # {cnt, group, course, spec, form}
    name: str = ""
    event_kind: str = ""


class Report:
    def __init__(self) -> None:
        self.counts: collections.Counter = collections.Counter()
        self.notes: dict[str, list] = collections.defaultdict(list)

    def skip(self, reason: str, row: Row | None = None) -> None:
        self.counts["skipped: " + reason] += 1
        if row is not None and len(self.notes["skipped: " + reason]) < 30:
            self.notes["skipped: " + reason].append(f"row {row.n}: {row.stream} | {row.event[:60]} | {row.kind_raw}")

    def warn(self, key: str, msg: str) -> None:
        self.counts["warn: " + key] += 1
        if len(self.notes["warn: " + key]) < 30:
            self.notes["warn: " + key].append(msg)


# ---------------------------------------------------------------- чтение xlsx
HEADERS = {
    "Поток": "stream", "Вид потока": "kind", "Тип потока": "stream_type", "Мероприятие": "event",
    "Нагрузка": "hours", "Преподаватель": "teacher", "Распределено на план. ППС": "teacher_full",
    "Способ деления": "division", "Элемент деления": "element", "Строки": "lines",
}


def read_rows(path: str) -> list[Row]:
    wb = openpyxl.load_workbook(path, read_only=True, data_only=True)
    ws = wb[wb.sheetnames[0]]
    grid = [list(r) for r in ws.iter_rows(values_only=True)]
    hdr = next((i for i, r in enumerate(grid[:30]) if r and str(r[0] or "").strip() == "Поток"), None)
    if hdr is None:
        sys.exit("Не нашёл строку заголовков (ячейка «Поток» в колонке A в первых 30 строках)")
    cols: dict[str, int] = {}
    for j, v in enumerate(grid[hdr]):
        v = (str(v).strip() if v is not None else "")
        if v in HEADERS:
            cols[HEADERS[v]] = j
        if v == "Состав":
            sub = grid[hdr + 1]
            for k in range(j, min(j + 3, len(sub))):
                s = str(sub[k] or "").strip()
                if s == "ГР": cols["n_groups"] = k
                if s == "ОБ": cols["n_students"] = k
    need = set(HEADERS.values()) | {"n_groups", "n_students"}
    if need - set(cols):
        sys.exit(f"Не нашёл колонки: {sorted(need - set(cols))}")
    first = hdr + 2   # шапка двухстрочная (ГР/ОБ/ПР во второй строке)
    rows: list[Row] = []

    def g(r, k):
        v = r[cols[k]] if cols[k] < len(r) else None
        return "" if v is None else v

    for i in range(first, len(grid)):
        r = grid[i]
        if not r or not str(g(r, "stream")).strip():
            continue
        rows.append(Row(
            n=i + 1, stream=str(g(r, "stream")).strip(), kind_raw=str(g(r, "kind")).strip(),
            stream_type=str(g(r, "stream_type")).strip(), event=str(g(r, "event")).strip(),
            hours=g(r, "hours"), teacher_raw=str(g(r, "teacher")).strip(),
            teacher_full=str(g(r, "teacher_full")).strip(), division=str(g(r, "division")).strip(),
            element=str(g(r, "element")).strip(), n_groups=g(r, "n_groups"), n_students=g(r, "n_students"),
            lines=str(g(r, "lines")).strip()))
    return rows


# ---------------------------------------------------------------- разбор полей
EVENT_META = re.compile(r"\s*\(([^()]*)\)\s*$")
EVENT_ID = re.compile(r"(?:^|,\s*)([А-ЯA-Z]+)\s*№\s*(\d+)\s*$")


def parse_event(s: str) -> tuple[str, str]:
    """'Физика (4 з.е., 144 ч., 1/1, Д № 123)' -> ('Физика', 'Д')"""
    m = EVENT_META.search(s)
    if not m:
        return s.strip(), ""
    meta = m.group(1)
    mid = EVENT_ID.search(meta)
    return s[:m.start()].strip(), (mid.group(1) if mid else "")


ENTRY = re.compile(
    r"(?P<cnt>\d+) — (?P<grp>[^\s,]+), (?P<course>\d+) курс, (?P<spec>.+?), "
    r"(?P<form>очно-заочн|очн-заочн|заочн|очн)[,\s]")


def parse_lines(row: Row, rep: Report) -> list[dict]:
    """Разбор «Строк»: '12 — Б22-591-1, 5 курс, <спец>, очн, ... Д № 24424 — Б22-...'.

    Число студентов и номер плана приклеены друг к другу ('№ 2442' + '4 — ...'), поэтому для
    склеенных границ перебираем разбиения и выбираем то, где сумма совпала с колонкой ОБ.
    """
    text = row.lines
    ms = list(ENTRY.finditer(text))
    if not ms:
        return []
    runs: list[tuple[str, bool]] = []          # (digits, glued_to_previous_id)
    for m in ms:
        glued = bool(re.search(r"№\s*$", text[:m.start("cnt")]))
        runs.append((m.group("cnt"), glued))
    total = int(row.n_students) if isinstance(row.n_students, (int, float)) else None

    # варианты счёта для каждой записи
    options: list[list[int]] = []
    for digits, glued in runs:
        if not glued:
            options.append([int(digits)])
        else:
            opts = [int(digits[-k:]) for k in (1, 2, 3) if len(digits) - k >= 3 and digits[-k] != "0"]
            options.append(opts or [int(digits)])

    chosen = [o[0] for o in options]
    # быстрый путь: длина номера плана известна из «Мероприятия» ('Д № 42441' -> 5 цифр)
    idm = re.search(r"№\s*(\d+)\s*\)\s*$", row.event)
    if idm and total is not None:
        L = len(idm.group(1))
        fast = [int(d[L:]) if g and len(d) > L else int(d) for d, g in runs]
        if sum(fast) == total:
            return [dict(cnt=c, group=m.group("grp"), course=int(m.group("course")),
                         spec=m.group("spec"), form=m.group("form")) for c, m in zip(fast, ms)]
    if any(len(o) > 1 for o in options) and total is not None:
        sols: list[list[int]] = []

        def rec(i: int, left: int, acc: list[int]) -> None:
            if len(sols) > 1:
                return
            if i == len(options):
                if left == 0:
                    sols.append(acc[:])
                return
            for v in options[i]:
                if v <= left:
                    acc.append(v); rec(i + 1, left - v, acc); acc.pop()
        rec(0, total, [])
        if sols:
            chosen = sols[0]
            if len(sols) > 1:
                rep.warn("ambiguous counts", f"row {row.n}: {row.stream} — несколько разбиений, взято первое {chosen}")
        else:
            rep.warn("counts != ОБ", f"row {row.n}: {row.stream} ОБ={total}, не нашёл разбиения")
    elif total is not None and sum(chosen) != total:
        rep.warn("counts != ОБ", f"row {row.n}: {row.stream} ОБ={total}, сумма по строкам {sum(chosen)}")

    return [dict(cnt=c, group=m.group("grp"), course=int(m.group("course")),
                 spec=m.group("spec"), form=m.group("form")) for c, m in zip(chosen, ms)]


TEACHER_RE = re.compile(r"\s*([^()]+?)\s*\(([^()]*)\)")


def parse_teachers(row: Row) -> list[dict]:
    """'Иванов И.И. (Доцент, 16-ИС)Петров П.П. (Ассистент, 16-ИС)' -> список."""
    out = []
    for short, meta in TEACHER_RE.findall(row.teacher_raw):
        dept = meta.split(",")[-1].strip()
        out.append(dict(short=short.strip(), dept=dept, full=resolve_full(short.strip(), row.teacher_full)))
    return out


def resolve_full(short: str, full_text: str) -> str:
    m = re.match(r"^(.+?)\s+((?:[А-ЯЁ]\.?)+)$", short)
    if not m or not full_text:
        return short
    surname, initials = m.group(1), re.findall(r"[А-ЯЁ]", m.group(2))
    cand = re.search(re.escape(surname) + r"\s+([А-ЯЁ][а-яё\-]+)(?:\s+([А-ЯЁ][а-яё\-]+))?(?=[\s,(]|$)", full_text)
    if cand:
        words = [w for w in cand.groups() if w][:len(initials)]
        if len(words) == len(initials) and all(w[0] == i for w, i in zip(words, initials)):
            return " ".join([surname] + words)
    return short


# ---------------------------------------------------------------- сборка
def build(rows: list[Row], cfg: dict, weeks: int, rep: Report, on_missing_teacher: str,
          min_units: int, size_policy: str, exact_weeks: bool = False) -> dict:
    kinds = cfg["kinds"]
    allowed_forms = set(cfg["forms"])
    allowed_events = set(cfg["event_kinds"])
    rules = [(re.compile(r["match"], re.I), r["room_type"], set(r.get("kinds") or [])) for r in cfg["discipline_room_rules"]]
    rep.counts["rows read"] = len(rows)

    for r in rows:
        r.name, r.event_kind = parse_event(r.event)
        r.groups = [re.sub(r"\s*\([^)]*\)\s*$", "", t).strip() for t in r.stream.split(",")]
        r.entries = parse_lines(r, rep)

    # In the source workbook a teacher can be written once for consecutive
    # lecture/practice rows of the same stream and discipline. Carry the value
    # only within that contiguous block; a new discipline or stream resets it.
    previous: Row | None = None
    for r in rows:
        if (not r.teacher_raw and not r.teacher_full and previous is not None
                and r.stream == previous.stream and r.name == previous.name
                and r.event_kind == previous.event_kind and previous.teacher_raw):
            r.teacher_raw = previous.teacher_raw
            r.teacher_full = previous.teacher_full
            rep.warn("преподаватель унаследован из соседней строки", f"row {r.n} <- row {previous.n}")
        previous = r

    # --- соседние строки «подгрупп без названия деления»: считаем ДО фильтрации,
    # чтобы пропущенный преподавателем-без-назначения брат не сбивал нумерацию частей
    siblings: dict[tuple, list[Row]] = collections.defaultdict(list)
    for r in rows:
        if r.stream_type == "ПГ" and not r.division:
            siblings[(tuple(sorted(r.groups)), r.event, r.kind_raw)].append(r)

    def entry_size(r: Row, grp: str) -> int:
        s = sum(e["cnt"] for e in r.entries if e["group"] == grp)
        if s == 0 and len(r.groups) == 1 and isinstance(r.n_students, (int, float)):
            s = int(r.n_students)
        return s

    part_of: dict[int, tuple[str, int]] = {}
    for key, sib in siblings.items():
        n = len(sib)
        order = sorted(range(n), key=lambda i: (-sum(entry_size(sib[i], g) for g in sib[i].groups),
                                                sib[i].teacher_raw, sib[i].n))
        for rank, i in enumerate(order, 1):
            part_of[sib[i].n] = (f"{n} подгр.", rank)

    elements: dict[str, list[str]] = collections.defaultdict(list)
    for r in rows:
        if r.division and r.element and r.element not in elements[r.division]:
            elements[r.division].append(r.element)
    for d in elements:
        elements[d].sort()

    fulls: dict[str, set] = collections.defaultdict(set)
    for r in rows:
        for t in parse_teachers(r):
            if t["full"] != t["short"]:
                fulls[t["short"]].add(t["full"])

    def teacher_key(t: dict) -> tuple[str, str]:
        """Один человек = один ключ: «Фамилия Имя Отчество», иначе «Фамилия И.О.». Кафедра в ключ не входит."""
        cand = fulls.get(t["short"], set())
        full = next(iter(cand)) if len(cand) == 1 else t["full"]
        return full, full

    teachers: dict[str, dict] = {}
    disciplines: dict[str, dict] = {}
    items: list[dict] = []
    seen_dups: set = set()
    department_keys = cfg.get("department_keys", {})
    group_whole: dict[str, list[int]] = collections.defaultdict(list)
    group_course: dict[str, collections.Counter] = collections.defaultdict(collections.Counter)
    sub_sizes: dict[tuple, list[int]] = collections.defaultdict(list)

    for r in rows:
        if r.kind_raw not in kinds:
            rep.skip(f"неизвестный вид занятий «{r.kind_raw}»", r); continue
        if r.event_kind not in allowed_events:
            rep.skip(f"тип мероприятия «{r.event_kind or '?'}» (практики/ВКР/ГЭ)", r); continue
        if not r.entries:
            rep.skip("нет разбираемых «Строк»", r); continue
        if not all(e["form"] in allowed_forms for e in r.entries):
            rep.skip("форма обучения не из " + "/".join(sorted(allowed_forms)), r); continue
        if not isinstance(r.hours, (int, float)):
            rep.skip(f"нагрузка не число («{r.hours}»)", r); continue
        if exact_weeks and (r.hours <= 0 or r.hours != int(r.hours)):
            rep.skip("нагрузка не является положительным целым числом", r)
            continue
        hours = int(round(r.hours))
        if not exact_weeks and round(hours / weeks) == 0 and not (kinds[r.kind_raw] == "lab" and hours == 16):
            if min_units == 0:
                rep.skip("мало часов (round(часы/недели)=0 — частота не выразима)", r); continue
            hours = weeks   # округляем до одного занятия раз в 2 недели
        tl = parse_teachers(r)
        if not tl:
            if on_missing_teacher == "skip":
                rep.skip("преподаватель не назначен", r); continue
            tl = [dict(short=f"Не назначен #{r.n}", dept="", full=f"Не назначен #{r.n}")]
        # Порядок преподавателей в источнике задаёт ведущего и кафедру позиции.
        department = tl[0]["dept"]
        department_key = department_keys.get(department, "") if department else ""
        team = {}
        for teacher in tl:
            key, full_name = teacher_key(teacher)
            team.setdefault(key, {"key": key, "full_name": full_name, "short_name": teacher["short"]})
        teacher_ids = list(team)

        # дубликаты целых групп/потоков (не подгруппы)
        if r.stream_type != "ПГ" and not r.division:
            k = (r.stream, r.event, r.kind_raw, tuple(teacher_ids), department, r.hours, r.stream_type)
            if k in seen_dups:
                rep.skip("точный дубликат строки (Г/П)", r); continue
            seen_dups.add(k)

        # аудитория
        aud = []
        for grp in r.groups:
            sz = entry_size(r, grp)
            if r.division:
                if r.element not in elements[r.division]:
                    rep.skip("деление без элемента", r); aud = []; break
                a = {"group": grp, "division": r.division, "part": elements[r.division].index(r.element) + 1}
                sub_sizes[(grp, a["division"], a["part"])].append(sz)
            elif r.n in part_of:
                dv, pt = part_of[r.n]
                a = {"group": grp, "division": dv, "part": pt}
                sub_sizes[(grp, dv, pt)].append(sz)
            else:
                a = {"group": grp}
                group_whole[grp].append(sz)
            aud.append(a)
        if not aud:
            continue
        for e in r.entries:
            group_course[e["group"]][e["course"]] += 1

        # справочники
        for key, teacher in team.items():
            teachers.setdefault(key, teacher)
        if r.name not in disciplines:
            disciplines[r.name] = {"key": r.name, "name": r.name}
        room_type = cfg["room_types"][kinds[r.kind_raw]]
        for rx, rt, ks in rules:
            if rx.search(r.name) and (not ks or kinds[r.kind_raw] in ks):
                room_type = rt; break
        item = {
            "discipline": r.name, "kind": kinds[r.kind_raw], "teacher": teacher_ids[0], "room_type": room_type,
            "semester_hours": hours,
            "audience": aud,
        }
        if len(teacher_ids) > 1:
            item["teacher_ids"] = teacher_ids
        if department_key:
            item["department_key"] = department_key
        else:
            reason = "неизвестная кафедра" if department else "кафедра не указана"
            rep.warn(reason, f"row {r.n}: {department}" if department else f"row {r.n}")
        items.append(item)

    rep.counts["curriculum_items"] = len(items)

    # группы и размеры
    used_groups = sorted({a["group"] for it in items for a in it["audience"]})
    pick = max if size_policy == "max" else (lambda v: collections.Counter(v).most_common(1)[0][0])
    groups, subgroups = [], []
    part_sum: dict[tuple, int] = collections.defaultdict(int)
    for (g, dv, pt), v in sub_sizes.items():
        if g in used_groups:
            part_sum[(g, dv)] += pick(v)
    for g in used_groups:
        whole = pick(group_whole[g]) if group_whole[g] else 0
        parts = max([s for (gg, _), s in part_sum.items() if gg == g], default=0)
        size = max(whole, parts)
        if len({*group_whole[g]}) > 1:
            rep.warn("размер группы менялся между строками", f"{g}: {sorted(set(group_whole[g]))} -> взято {size} ({size_policy})")
        course = group_course[g].most_common(1)[0][0] if group_course[g] else 0
        groups.append({"key": g, "course": course, "size": size})
    for (g, dv, pt), v in sorted(sub_sizes.items()):
        if g in used_groups:
            subgroups.append({"group": g, "division": dv, "part": pt, "size": pick(v)})

    used_t = {key for it in items for key in it.get("teacher_ids", [it["teacher"]])}
    return {
        "groups": groups, "subgroups": subgroups,
        "teachers": sorted((t for k, t in teachers.items() if k in used_t), key=lambda t: t["key"]),
        "disciplines": sorted(disciplines.values(), key=lambda d: d["key"]),
        "curriculum_items": items,
    }


# ---------------------------------------------------------------- справочники (база или заглушка)
def stub_reference(parts: dict, cfg: dict, weeks: int) -> dict:
    """Заглушка, если нет --base: сетка 6×7, по одному корпусу и набору аудиторий на тип."""
    starts = [("08:30", "10:00"), ("10:10", "11:40"), ("12:20", "13:50"), ("14:00", "15:30"),
              ("15:40", "17:10"), ("17:20", "18:50"), ("19:00", "20:30")]
    size = {g["key"]: g["size"] for g in parts["groups"]}
    sub = {(s["group"], s["division"], s["part"]): s["size"] for s in parts["subgroups"]}
    need: dict[str, int] = collections.defaultdict(lambda: 30)
    for it in parts["curriculum_items"]:
        tot = sum(sub.get((a["group"], a.get("division"), a.get("part")), 0) if a.get("division") else size.get(a["group"], 0)
                  for a in it["audience"])
        need[it["room_type"]] = max(need[it["room_type"]], tot)
    types = sorted({it["room_type"] for it in parts["curriculum_items"]})
    rooms = []
    for t in types:
        for i in range(1, 31):
            rooms.append({"key": f"{t}-{i}", "building": "b1", "name": f"{t}-{i}", "type": t, "capacity": need[t]})
    return {
        "semester_weeks": weeks,
        "time_grid": {"days": 6, "periods_per_day": 7},
        "periods": [{"number": i + 1, "start": s, "end": e} for i, (s, e) in enumerate(starts)],
        "room_types": [{"code": t, "name": t} for t in types],
        "buildings": [{"key": "b1", "name": "Корпус (заглушка)"}],
        "rooms": rooms,
    }


def base_reference(path: str, weeks: int | None) -> dict:
    with open(path, encoding="utf-8") as f:
        b = json.load(f)
    if b.get("format") != FORMAT or b.get("version") != VERSION:
        sys.exit(f"--base: ожидается {FORMAT} v{VERSION}")
    out = {k: b[k] for k in ("semester_weeks", "time_grid", "periods", "room_types", "buildings", "rooms")}
    if b.get("room_availability"):
        out["room_availability"] = b["room_availability"]
    if weeks:
        out["semester_weeks"] = weeks
    return out


# ---------------------------------------------------------------- самопроверка по схеме
def validate(ds: dict) -> list[str]:
    err: list[str] = []
    def uniq(sec, key):
        seen = set()
        for x in ds[sec]:
            if x[key] in seen: err.append(f"{sec}: дубль {key}={x[key]!r}")
            if x[key] != x[key].strip(): err.append(f"{sec}: пробелы по краям {x[key]!r}")
            seen.add(x[key])
        return seen
    rt, bl = uniq("room_types", "code"), uniq("buildings", "key")
    rooms = uniq("rooms", "key"); gr = uniq("groups", "key"); te = uniq("teachers", "key"); di = uniq("disciplines", "key")
    for r in ds["rooms"]:
        if r["building"] not in bl: err.append(f"room {r['key']}: нет здания {r['building']}")
        if r["type"] not in rt: err.append(f"room {r['key']}: нет типа {r['type']}")
        if r["capacity"] <= 0: err.append(f"room {r['key']}: capacity <= 0")
    w = ds["semester_weeks"]
    if not 1 <= w <= 52: err.append("semester_weeks вне 1..52")
    if len(ds["periods"]) != ds["time_grid"]["periods_per_day"]: err.append("periods != periods_per_day")
    sub = set()
    for s in ds["subgroups"]:
        k = (s["group"], s["division"], s["part"])
        if k in sub: err.append(f"subgroup дубль {k}")
        sub.add(k)
        if s["group"] not in gr: err.append(f"subgroup {k}: нет группы")
        if not s["division"] or s["part"] < 1 or s["size"] < 0: err.append(f"subgroup {k}: некорректно")
    for g in ds["groups"]:
        if g["course"] < 0 or g["size"] < 0: err.append(f"group {g['key']}: course/size < 0")
    for i, it in enumerate(ds["curriculum_items"]):
        p = f"item#{i}"
        if it["discipline"] not in di: err.append(f"{p}: нет дисциплины")
        if any(key not in te for key in it.get("teacher_ids", [it["teacher"]])):
            err.append(f"{p}: нет преподавателя")
        if it["room_type"] not in rt: err.append(f"{p}: нет типа аудитории {it['room_type']!r}")
        if it["kind"] not in ("lecture", "seminar", "lab"): err.append(f"{p}: kind")
        if not 1 <= it["semester_hours"] <= 40 * w: err.append(f"{p}: semester_hours={it['semester_hours']}")
        if not it["audience"]: err.append(f"{p}: пустая audience")
        seen = set()
        for a in it["audience"]:
            k = (a["group"], a.get("division", ""), a.get("part", 0))
            if k in seen: err.append(f"{p}: дубль в audience {k}")
            seen.add(k)
            if a["group"] not in gr: err.append(f"{p}: нет группы {a['group']}")
            if a.get("division") and (a["group"], a["division"], a["part"]) not in sub:
                err.append(f"{p}: нет subgroup {k}")
    for sec in ("room_types", "buildings", "rooms", "groups", "teachers", "disciplines", "curriculum_items"):
        if not ds[sec]: err.append(f"секция {sec} пуста")
    return err


# ---------------------------------------------------------------- CLI
def write_local(path: str, value: dict) -> None:
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as output:
        json.dump(value, output, ensure_ascii=False, indent=1)


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("input", help="xlsx «Планируемые потоки»")
    ap.add_argument("-o", "--output", required=True)
    ap.add_argument("--base", help="готовый dataset v2: оттуда берутся сетка, аудитории, корпуса, типы аудиторий")
    ap.add_argument("--config", help="JSON с переопределением kinds / room_types / discipline_room_rules / department_keys / event_kinds / forms")
    ap.add_argument("--semester-weeks", type=int, help="недель в семестре (по умолчанию из --base, иначе 18)")
    ap.add_argument("--on-missing-teacher", choices=["skip", "placeholder"], default="skip",
                    help="занятия без преподавателя: пропустить (по умолч.) или завести уникального «Не назначен #N»")
    ap.add_argument("--min-units", type=int, choices=[0, 1], default=0,
                    help="0 — строки, где round(часы/недели)=0, отбрасываются; 1 — округляются до «раз в 2 недели»")
    ap.add_argument("--size-policy", choices=["max", "mode"], default="max",
                    help="размер группы/подгруппы, если в разных строках разный: max (по умолч.) или самый частый")
    ap.add_argument("--exact-weeks", action="store_true", help="сохранить исходные целые часы для сверки календаря")
    ap.add_argument("--wrap", action="store_true", help='обернуть в {"confirm_replace": true, "dataset": ...} для POST /api/dataset')
    ap.add_argument("--report", help="записать подробный отчёт в JSON")
    ap.add_argument("--name", default="Нагрузка из Тандема")
    a = ap.parse_args()

    cfg = json.loads(json.dumps(DEFAULT_CONFIG))
    if a.config:
        with open(a.config, encoding="utf-8") as f:
            cfg.update(json.load(f))

    rows = read_rows(a.input)
    rep = Report()
    base = base_reference(a.base, a.semester_weeks) if a.base else None
    weeks = a.semester_weeks or (base["semester_weeks"] if base else 18)
    parts = build(rows, cfg, weeks, rep, a.on_missing_teacher, a.min_units, a.size_policy, a.exact_weeks)
    ref = base or stub_reference(parts, cfg, weeks)
    if not base:
        rep.warn("заглушка справочников", "аудитории/сетка времени сгенерированы автоматически — передайте --base с реальными")

    ds = {"format": FORMAT, "version": VERSION, "name": a.name,
          "source_notes": [f"Сгенерировано из {a.input.split('/')[-1]} (workload_to_dataset.py); часы=Нагрузка, формы={'/'.join(cfg['forms'])}"],
          **ref, **parts}
    if a.exact_weeks:
        ds["exact_weeks"] = True
    ds.setdefault("room_availability", [])
    if not ds["room_availability"]:
        del ds["room_availability"]
    order = ["format", "version", "name", "source_notes", "semester_weeks", "exact_weeks", "time_grid", "periods", "room_types",
             "buildings", "rooms", "groups", "subgroups", "teachers", "disciplines", "room_availability", "curriculum_items"]
    ds = {k: ds[k] for k in order if k in ds}

    errs = validate(ds)
    out = {"confirm_replace": True, "dataset": ds} if a.wrap else ds
    if a.report:
        write_local(a.report, {"counts": rep.counts, "examples": rep.notes, "validation_errors": errs})
    if errs:
        print(f"Ошибка валидации: {len(errs)} замечаний. Подробности доступны в локальном отчёте (--report).", file=sys.stderr)
        sys.exit(2)
    write_local(a.output, out)
    print(f"Конвертация завершена. Позиций нагрузки: {len(ds['curriculum_items'])}.")
    print("валидация схемы: OK")


if __name__ == "__main__":
    main()
