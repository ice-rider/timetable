#!/usr/bin/env python3
"""Exercise the real dispatcher UI against an empty, isolated local installation."""

import json
import os
import re
from pathlib import Path
from urllib.parse import urlparse
from zipfile import ZipFile

from playwright.sync_api import expect, sync_playwright


CALENDAR_KEY = "pilot-browser-synthetic"
FORMS = ("full_time", "part_time", "correspondence")
DATASET = {
    "format": "timetable-dataset",
    "version": 2,
    "name": "Synthetic browser pilot",
    "exact_weeks": True,
    "semester_weeks": 2,
    "time_grid": {"days": 6, "periods_per_day": 2},
    "periods": [
        {"number": 1, "start": "17:20", "end": "18:50"},
        {"number": 2, "start": "19:00", "end": "20:30"},
    ],
    "room_types": [{"code": "lecture", "name": "Lecture"}],
    "buildings": [{"key": "b", "name": "Building"}],
    "rooms": [{"key": "r", "building": "b", "name": "Room", "type": "lecture", "capacity": 40, "source_status": "available"}],
    "teachers": [{"key": "t", "full_name": "Synthetic Teacher"}],
    "disciplines": [{"key": "d", "name": "Synthetic subject"}],
    "subgroups": [],
    "groups": [
        {
            "key": f"PILOT-{i}", "size": 10, "study_form": form, "course": 1,
            "education_level": "bachelor", "calendar_key": CALENDAR_KEY,
        }
        for i, form in enumerate(FORMS, start=1)
    ],
    "curriculum_items": [
        {
            "discipline": "d", "kind": "lecture", "teacher": "t", "room_type": "lecture",
            "semester_hours": 2, "audience": [{"group": f"PILOT-{i}"}],
        }
        for i in range(1, 4)
    ],
}
CALENDAR = {
    "key": CALENDAR_KEY,
    "start_date": "2027-02-01",
    "end_date": "2027-02-14",
    "weeks": [1, 2],
    "week_starts": {"1": "2027-02-01", "2": "2027-02-08"},
    "first_cycle": "A",
    "confirmed": True,
}


def require_response(response):
    if not response.ok:
        raise AssertionError(f"{response.request.method} {response.url}: HTTP {response.status}")
    return response.json()


def run():
    base = os.environ.get("TT_PILOT_URL", "http://127.0.0.1:8080").rstrip("/")
    url = urlparse(base)
    if (
        url.scheme not in {"http", "https"} or url.hostname not in {"127.0.0.1", "::1", "localhost"}
        or url.username or url.password or url.path or url.query or url.fragment
    ):
        raise SystemExit("TT_PILOT_URL must be the origin of an isolated loopback installation")
    if os.environ.get("TT_ALLOW_EMPTY_PILOT") != "1":
        raise SystemExit("Set TT_ALLOW_EMPTY_PILOT=1 only for a new synthetic-only test installation")
    login = os.environ.get("TT_PILOT_LOGIN", "pilot-admin")
    password = os.environ["TT_PILOT_PASSWORD"]

    with sync_playwright() as playwright:
        executable = os.environ.get("TT_PILOT_BROWSER")
        launch = {"executable_path": executable} if executable else {}
        browser = playwright.chromium.launch(**launch)
        try:
            page = browser.new_context(viewport={"width": 390, "height": 844}, accept_downloads=True).new_page()
            page.set_default_timeout(12000)
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.goto(f"{base}/make-timetable/upload", wait_until="domcontentloaded")
            page.get_by_label("Логин", exact=True).fill(login)
            page.get_by_label("Пароль", exact=True).fill(password)
            page.get_by_role("button", name="Войти", exact=True).click()
            expect(page.get_by_role("heading", name="Загрузка", exact=True)).to_be_visible()
            for resource in ("groups", "teachers", "rooms", "schedules", "group-calendars"):
                if require_response(page.request.get(f"{base}/api/{resource}")):
                    raise SystemExit(f"Refusing a nonempty installation (found {resource})")
            def post(path, control, status, tab=page):
                button = tab.get_by_role("button", name=control)
                with tab.expect_response(
                    lambda r: r.request.method == "POST" and re.search(path, urlparse(r.url).path),
                    timeout=15000,
                ) as receipt:
                    button.click()
                body = require_response(receipt.value)
                assert receipt.value.status == status
                return body

            page.get_by_label("Выбрать файлы источников", exact=True).set_input_files({
                "name": "synthetic-pilot.json",
                "mimeType": "application/json",
                "buffer": json.dumps(DATASET).encode(),
            })
            page.get_by_role("button", name="Открыть в редакторе набора", exact=True).click()
            page.get_by_label("Учебный период (необязательно)").fill("Synthetic two-week pilot")
            page.once("dialog", lambda dialog: dialog.accept())
            imported = post(r"^/api/dataset$", re.compile("Проверить и загрузить набор"), 200)
            assert imported["groups"] == 3 and imported["lessons"] == 3
            print("PASS: authenticated UI JSON import, three synthetic cohorts", flush=True)
            page.get_by_label("Выбрать файлы источников", exact=True).set_input_files([
                {"name": "synthetic-calendar.json", "mimeType": "application/json",
                 "buffer": json.dumps(CALENDAR).encode()},
                {"name": "synthetic-unsupported.txt", "mimeType": "text/plain", "buffer": b"not a source"},
            ])
            queue = page.get_by_role("list", name="Очередь файлов источников")
            expect(queue.get_by_text(re.compile("Распознан: Календари групп"))).to_be_visible()
            expect(queue.get_by_text(re.compile("Поддерживаются.*XLSX"))).to_be_visible()
            queue.get_by_role("button", name="Назначить файл", exact=True).click()
            calendar_url = f"{base}/api/group-calendars/{CALENDAR_KEY}"
            page.route(calendar_url, lambda route: route.abort(), times=1)
            page.get_by_role("button", name="Загрузить календари", exact=True).click()
            expect(page.get_by_role("list", name="Результаты импорта календарей")).to_contain_text(
                f"{CALENDAR_KEY}: ошибка"
            )
            with page.expect_response(
                lambda r: r.request.method == "PUT" and urlparse(r.url).path == f"/api/group-calendars/{CALENDAR_KEY}",
                timeout=15000,
            ) as receipt:
                page.get_by_role("button", name="Загрузить календари", exact=True).click()
            assert require_response(receipt.value)["confirmed"] is True
            expect(page.get_by_role("list", name="Результаты импорта календарей")).to_contain_text(
                f"{CALENDAR_KEY}: сохранён"
            )
            print("PASS: calendar retry retained the assigned source after network failure and an invalid sibling", flush=True)

            nav = page.get_by_role("navigation", name="Этапы планирования")
            upload = nav.get_by_role("button", name=re.compile("^Загрузка"))
            reconcile = nav.get_by_role("button", name=re.compile("^Сверка"))
            upload.focus()
            page.keyboard.press("Tab")
            expect(reconcile).to_be_focused()
            assert reconcile.evaluate("(el) => el.matches(':focus-visible')")
            page.keyboard.press("Enter")
            expect(page.get_by_role("heading", name="Сверка", exact=True)).to_be_focused()
            nav.get_by_role("button", name=re.compile("Правила")).click()
            expect(page.get_by_role("heading", name="Правила", exact=True)).to_be_focused()
            page.get_by_text("Сроки курсов", exact=True).click()
            terms = page.get_by_role("list", name="Позиции учебной нагрузки")
            terms.get_by_role("button", name=re.compile("Synthetic subject")).first.click()
            page.get_by_role("spinbutton", name=re.compile("Начальная неделя")).fill("2")
            page.get_by_role("spinbutton", name="Число учебных недель").fill("1")
            page.get_by_role("checkbox", name="Срок подтверждён").check()
            with page.expect_response(
                lambda r: r.request.method == "PUT" and re.fullmatch(
                    r"/api/dataset-versions/\d+/course-terms/\d+", urlparse(r.url).path
                )
            ) as receipt:
                page.get_by_role("button", name="Сохранить срок", exact=True).click()
            terms_snapshot = require_response(receipt.value)
            assert terms_snapshot["revision"] == 1
            assert sum(item["course_term"] is not None for item in terms_snapshot["items"]) == 1
            page.get_by_label("Название профиля").filter(visible=True).fill("Synthetic pilot rules")
            profile = post(r"^/api/weight-profiles$", "Сохранить профиль", 201)
            profiles = page.get_by_role("combobox", name="Профиль весов", exact=True)
            expect(profiles).to_have_value(str(profile["id"]))
            page.wait_for_url(re.compile(rf"profile_id={profile['id']}"))
            nav.get_by_role("button", name=re.compile("Очная форма")).click()
            page.get_by_label("Название варианта").fill("Synthetic browser pilot")

            scenario_id = 0
            for index, (layer, next_step) in enumerate(
                zip(("full_time", "full_time_part_time", "all_forms"), ("part-time", "distance", "review")),
                start=1,
            ):
                page.get_by_label("Работать до остановки").check()
                label = "Создать сценарий и начать V1" if index == 1 else re.compile("Начать слой")
                started = post(r"^/api/schedule-jobs$", label, 202)
                assert started["layer"] == layer
                assert not scenario_id or started["scenario_id"] == scenario_id
                scenario_id = started["scenario_id"]
                expect(page.get_by_role("heading", name="Промежуточное расписание")).to_be_visible(timeout=15000)
                if index == 1:
                    page.wait_for_url(re.compile(rf"scenario_id={scenario_id}\b"))
                    other = page.context.new_page()
                    try:
                        other.goto(page.url, wait_until="domcontentloaded")
                        expect(other.get_by_role("heading", name="Промежуточное расписание")).to_be_visible(timeout=15000)
                        stopped = post(r"^/api/schedule-jobs/[^/]+/stop$", "Остановить и сохранить", 200, tab=other)
                        assert stopped["id"] == started["id"]
                    finally:
                        other.close()
                else:
                    post(r"^/api/schedule-jobs/[^/]+/stop$", "Остановить и сохранить", 200)
                expect(page.get_by_role("heading", name="Остановлено", exact=True)).to_be_visible(timeout=15000)
                if index == 1:
                    continued = post(
                        r"^/api/schedule-jobs/[^/]+/continue$", re.compile("Продолжить текущий слой"), 202
                    )
                    assert continued["continuation_of"] == started["id"]
                    page.wait_for_function(
                        """async (id) => {
                          const r = await fetch('/api/schedule-jobs/' + id)
                          if (!r.ok) return false
                          const job = await r.json()
                          return Boolean(job.preview)
                        }""",
                        arg=continued["id"],
                        timeout=15000,
                    )
                    stopped = post(r"^/api/schedule-jobs/[^/]+/stop$", "Остановить и сохранить", 200)
                    assert stopped["id"] == continued["id"]
                    expect(page.get_by_role("heading", name="Остановлено", exact=True)).to_be_visible(timeout=15000)
                post(rf"^/api/scenarios/{scenario_id}/layers/advance$", "Зафиксировать слой и перейти дальше", 200)
                page.wait_for_url(re.compile(rf"/make-timetable/{next_step}\?"))
                print(f"PASS: UI started, stopped and saved V{index} ({layer})", flush=True)

            history = require_response(page.request.get(f"{base}/api/scenarios/{scenario_id}/history"))
            layers = [v for v in history if v["kind"] == "layer"]
            assert [v["layer"] for v in layers] == ["full_time", "full_time_part_time", "all_forms"]
            assert [v["placed"] for v in layers] == [1, 2, 3]
            final_version, final_schedule = layers[-1]["id"], layers[-1]["schedule_id"]
            page.get_by_role("button", name=re.compile(rf"#{final_version}\b")).click()
            page.get_by_role("button", name="Открыть расписание", exact=True).click()
            page.wait_for_url(re.compile(rf"schedule_id={final_schedule}\b"))
            page.reload(wait_until="domcontentloaded")
            expect(page.get_by_label("Выбрать сохранённое расписание")).to_have_value(str(final_schedule))
            final_view = require_response(page.request.get(f"{base}/api/schedules/{final_schedule}"))
            assert final_view["course_terms"][0]["start_week"] == 2
            with page.expect_download(timeout=12000) as receipt:
                page.get_by_role("button", name="Скачать JSON (TTX/2)", exact=True).click()
            ttx = [json.loads(line) for line in Path(receipt.value.path()).read_text(encoding="utf-8").splitlines()]
            assert ttx[0]["format"] == "ttx/2" and ttx[0]["teaching_weeks"] == [1, 2]
            assert len([row for row in ttx if row["kind"] == "lesson"]) == 3

            with page.expect_download(timeout=12000) as receipt:
                page.get_by_role("button", name="Скачать Excel", exact=True).click()
            assert receipt.value.suggested_filename.endswith(".xlsx")
            with ZipFile(receipt.value.path()) as workbook:
                assert workbook.testzip() is None
                assert "Учебные недели" in workbook.read("xl/workbook.xml").decode()
            assert not errors, errors
            print("PASS: V3 reopened after reload and exported three lessons to TTX/2 and a valid Excel workbook", flush=True)
        finally:
            browser.close()


if __name__ == "__main__":
    run()
