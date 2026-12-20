#!/usr/bin/env python3
"""Desktop/mobile smoke of dispatcher UI using only a fresh loopback database."""
import importlib.util
import json
import os
import re
from copy import deepcopy
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

spec = importlib.util.spec_from_file_location("pilot", Path(__file__).with_name("pilot-browser.py"))
pilot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pilot)

DATASET = deepcopy(pilot.DATASET)
DATASET["time_grid"] = {"days": 6, "periods_per_day": 4}
DATASET["periods"] += [
    {"number": 3, "start": "20:40", "end": "22:10"},
    {"number": 4, "start": "22:20", "end": "23:50"},
]
DATASET["groups"] = [
    {**DATASET["groups"][0], "key": name, "size": size}
    for name, size in [("UI-A", 12), ("UI-B", 12), ("UI-LARGE", 150)]
]
DATASET["disciplines"] = [
    {"key": key, "name": name}
    for key, name in [("a", "Синтетическая математика"), ("b", "Синтетическая логика"), ("c", "Синтетический большой поток")]
]
DATASET["curriculum_items"] = [
    {"discipline": disc, "kind": "lecture", "teacher": "t", "room_type": "lecture",
     "semester_hours": 4, "audience": [{"group": group}]}
    for disc, group in [("a", "UI-A"), ("b", "UI-B"), ("c", "UI-LARGE")]
]
DAYS = {"MO": "Понедельник", "TU": "Вторник", "WE": "Среда", "TH": "Четверг",
        "FR": "Пятница", "SA": "Суббота"}


def checked(r):
    assert r.ok, f"{getattr(getattr(r, 'request', None), 'method', 'API')} {urlsplit(r.url).path}: {r.status} {r.text()[:350]}"
    return r.json()


def narrow(page):
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth + 1"), "page overflows viewport"


def snapshot(page, name):
    folder = os.environ.get("TT_UI_SCREENSHOTS")
    if folder:
        Path(folder).mkdir(parents=True, exist_ok=True)
        page.screenshot(path=str(Path(folder, name + ".png")), full_page=True)


def post(page, control, path):
    with page.expect_response(lambda r: r.request.method == "POST" and re.search(path, urlsplit(r.url).path)) as receipt:
        control.click()
    return checked(receipt.value)


def run():
    base = os.environ["TT_PILOT_URL"].rstrip("/")
    host = urlsplit(base)
    if host.scheme != "http" or host.hostname not in {"127.0.0.1", "::1", "localhost"} or host.username or host.password or host.path or host.query or host.fragment:
        raise SystemExit("Use a private loopback test origin")
    if os.environ.get("TT_ALLOW_EMPTY_PILOT") != "1":
        raise SystemExit("Use a fresh synthetic-only test database")

    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=os.environ.get("TT_PILOT_BROWSER"), args=["--no-sandbox"])
        page = browser.new_page(viewport={"width": 1440, "height": 900})
        page.set_default_timeout(15000)
        errors = []
        page.on("pageerror", lambda e: errors.append(str(e)))
        try:
            page.goto(base + "/make-timetable/upload")
            page.get_by_label("Логин", exact=True).fill(os.environ["TT_PILOT_LOGIN"])
            page.get_by_label("Пароль", exact=True).fill(os.environ["TT_PILOT_PASSWORD"])
            page.get_by_role("button", name="Войти", exact=True).click()
            expect(page.get_by_role("heading", name="Загрузка", exact=True)).to_be_visible()
            for name in ["groups", "schedules", "rooms", "group-calendars"]:
                assert not checked(page.request.get(base + "/api/" + name)), "not a fresh database"
            calls = []
            page.on("request", lambda r: calls.append((r.method, urlsplit(r.url).path)))
            page.locator(".bulk-source-drop").evaluate("""
              (el, inputs) => {
                const data = new DataTransfer()
                for (const [filename, contents] of inputs) data.items.add(new File([contents], filename))
                el.dispatchEvent(new DragEvent('drop', {bubbles: true, cancelable: true, dataTransfer: data}))
              }
            """, [
                ["workload.data", json.dumps(DATASET)],
                ["renamed_calendar.data", json.dumps(pilot.CALENDAR)],
                ["unknown.txt", "not a valid data file"],
            ])
            queue = page.get_by_role("list", name="Очередь файлов источников")
            expect(queue.get_by_text("workload.data", exact=True)).to_be_visible()
            expect(queue.get_by_text("renamed_calendar.data", exact=True)).to_be_visible()
            expect(queue.get_by_text("unknown.txt", exact=True)).to_be_visible()
            editor = queue.get_by_role("button", name="Открыть в редакторе набора", exact=True)
            expect(editor).to_be_visible()
            assert not any(m in {"POST", "PUT", "PATCH", "DELETE"} for m, _ in calls), calls
            snapshot(page, "01-bulk-upload-desktop")
            editor.click()
            page.once("dialog", lambda d: d.accept())
            imported = post(page, page.get_by_role("button", name=re.compile("Проверить и загрузить набор")), r"^/api/dataset$")
            assert imported["groups"] == 3
            checked(page.request.put(base + "/api/group-calendars/" + pilot.CALENDAR_KEY, data=pilot.CALENDAR))
            print("PASS mixed drag/drop recognized by contents; explicit activation only", flush=True)

            nav = page.get_by_role("navigation", name="Этапы планирования")
            nav.get_by_role("button", name=re.compile("Правила")).click()
            page.get_by_label("Название профиля").filter(visible=True).fill("Synthetic UI profile")
            profile = post(page, page.get_by_role("button", name="Сохранить профиль", exact=True), r"^/api/weight-profiles$")
            expect(page.get_by_role("combobox", name="Профиль весов", exact=True)).to_have_value(str(profile["id"]))
            nav.get_by_role("button", name=re.compile("Очная форма")).click()
            page.get_by_label("Название варианта").fill("Synthetic UI draft")
            page.get_by_label("Работать до остановки").check()
            started = post(page, page.get_by_role("button", name="Создать сценарий и начать V1", exact=True), r"^/api/schedule-jobs$")
            expect(page.get_by_role("heading", name="Промежуточное расписание", exact=True)).to_be_visible()
            post(page, page.get_by_role("button", name="Остановить и сохранить", exact=True), r"^/api/schedule-jobs/[^/]+/stop$")
            job_id = started["id"]
            page.wait_for_function("""async id => {
                const r = await fetch('/api/schedule-jobs/' + id)
                if (!r.ok) return false
                const j = await r.json()
                return Boolean(j.schedule_id || j.result?.schedule_id)
            }""", arg=job_id)
            job = checked(page.request.get(base + "/api/schedule-jobs/" + job_id))
            sid = job.get("schedule_id") or job["result"]["schedule_id"]
            scenario = started["scenario_id"]
            details = page.get_by_role("link", name="К причинам недобора в сохранённом варианте")
            expect(details).to_be_visible()
            details.click()
            page.wait_for_url(re.compile(r"/make-timetable/review\?"))

            saved = checked(page.request.get(f"{base}/api/schedules/{sid}"))
            diag = saved["missing_diagnostics"]
            assert diag["total_hours"] == saved["missing_hours"] > 0
            assert sum(i["missing_hours"] for i in diag["items"]) == diag["total_hours"], diag
            panel = page.get_by_role("region", name="Диагностика расчёта").filter(has_text="По этому варианту расписания")
            expect(panel.get_by_role("heading", name=re.compile("Не удалось разместить"))).to_be_visible()
            expect(panel).to_be_focused()
            expect(panel).to_contain_text("Синтетический большой поток")
            expect(panel).to_contain_text("UI-LARGE")
            expect(panel).to_contain_text("Synthetic Teacher")
            expect(panel).to_contain_text("Исходный файл и строка не зафиксированы")
            expect(panel).to_contain_text("Нет подходящей аудитории")
            panel.get_by_role("searchbox").fill("чего нет")
            expect(panel.get_by_role("status")).to_contain_text("ничего не найдено")
            panel.get_by_role("searchbox").fill("")
            snapshot(page, "02-missing-hours-desktop")
            narrow(page)
            print("PASS saved native breakdown sums to exact missing hours and shows identity, reason, unknown provenance", flush=True)

            nav.get_by_role("button", name=re.compile("Очная форма")).click()
            advanced = page.get_by_role("button", name="Зафиксировать слой и перейти дальше", exact=True)
            expect(advanced).to_be_enabled()
            advanced.click()
            page.wait_for_url(re.compile(r"/make-timetable/part-time\?"))
            layers = checked(page.request.get(f"{base}/api/scenarios/{scenario}/layers"))
            sid = layers["parent_schedule_id"]
            where = f"{base}/make-timetable/review?scenario_id={scenario}&schedule_id={sid}&profile_id={profile['id']}"
            page.goto(where)
            saved = checked(page.request.get(f"{base}/api/schedules/{sid}"))

            candidates = [x for x in saved["lessons"] if x["placed"] and x.get("weeks") and not x.get("pinned")]
            conflict = next(
                (a, b) for a in candidates for b in candidates
                if a["id"] != b["id"] and a["teacher"] == b["teacher"] and set(a["weeks"]) & set(b["weeks"])
                and (a["day"], a["period"]) != (b["day"], b["period"])
            )
            current, other = conflict
            source_button = page.get_by_role("button", name=f"Перенести: {current['discipline']}", exact=True).filter(visible=True)
            source_button.first.focus()
            page.keyboard.press("Enter")
            occupied_day = DAYS[other["day"]]
            page.get_by_role("button", name=f"Выбрать место: {occupied_day}, пара {other['period']}", exact=True).filter(visible=True).click()
            editor = page.get_by_role("button", name="Проверить перенос", exact=True)
            with page.expect_response(lambda r: r.request.method == "POST" and urlsplit(r.url).path.endswith("/draft/evaluate")) as packet:
                editor.click()
            bad = checked(packet.value)
            assert bad["valid"] is False, bad
            before_count = sum(1 for m, path in calls if m == "POST" and path.endswith("/draft/move"))
            expect(page.get_by_role("button", name="Подтвердить перенос в черновик", exact=True)).to_have_count(0)
            violations = page.get_by_role("status", name="Результат проверки переноса")
            expect(violations).to_be_visible()
            snapshot(page, "03-native-conflict-desktop")
            print("PASS keyboard move selection, authoritative rejection, no draft write", flush=True)

            page.get_by_role("button", name="Открыть в визуализаторе", exact=True).click()
            page.wait_for_url(re.compile(r"/vizualize-timetable\?"))
            switch = page.get_by_role("button", name="Перенос в черновике", exact=True)
            expect(switch).to_be_visible()
            assert "продолжение блока" not in page.locator("body").inner_text().casefold()
            switch.click()
            pane = page.get_by_role("region", name="Черновик визуализатора")
            expect(pane.get_by_role("heading", name="Перенос занятий", exact=True)).to_be_visible()
            source = pane.get_by_role("button", name=f"Перенести: {current['discipline']}", exact=True)
            expect(source).to_be_visible()
            free_day = next(d for d in ("TU", "WE", "TH", "FR", "SA") if all(x["day"] != d for x in candidates))
            target = pane.locator(f'[data-schedule-slot="{free_day}:1"]')
            source.locator("..").drag_to(target)
            with page.expect_response(lambda r: r.request.method == "POST" and urlsplit(r.url).path.endswith("/draft/evaluate")) as packet:
                pane.get_by_role("button", name="Проверить перенос", exact=True).click()
            ok = checked(packet.value)
            assert ok["valid"] is True, ok
            assert sum(1 for m, path in calls if m == "POST" and path.endswith("/draft/move")) == before_count
            snapshot(page, "04-visualizer-drag-preview-desktop")
            outcome = post(page, pane.get_by_role("button", name="Подтвердить перенос в черновик", exact=True), r"/draft/move$")
            assert outcome["draft"]["revision"] == ok["revision"] + 1
            assert outcome["draft"]["scenario_id"] == scenario
            assert sum(1 for m, path in calls if m == "POST" and path.endswith("/draft/move")) == before_count + 1
            unchanged = checked(page.request.get(f"{base}/api/schedules/{sid}"))
            assert [(x["id"], x.get("day"), x.get("period")) for x in unchanged["lessons"]] == [
                (x["id"], x.get("day"), x.get("period")) for x in saved["lessons"]
            ], "immutable base was modified"
            expect(pane.get_by_text("Перенос сохранён в черновике", exact=False)).to_be_visible()
            stale = page.request.post(f"{base}/api/schedules/{sid}/draft/move", data={
                **packet.value.request.post_data_json, "revision": outcome["draft"]["revision"]
            })
            assert stale.status == 409, f"stale layer write accepted: {stale.status}"
            narrow(page)
            print("PASS desktop visualizer drag, dry-run and confirmed draft write only, stale layer rejected", flush=True)

            page.set_viewport_size({"width": 1280, "height": 800})
            expect(pane.get_by_role("table")).to_be_visible()
            narrow(page)
            print("PASS 1280px multi-day desktop grid", flush=True)

            page.set_viewport_size({"width": 390, "height": 844})
            expect(pane.get_by_role("group", name="День недели")).to_be_visible()
            narrow(page)
            snapshot(page, "05-mobile-sanity")
            assert not errors, errors
            print("PASS 390px mobile day view and no root horizontal overflow", flush=True)
        finally:
            browser.close()


if __name__ == "__main__":
    run()
