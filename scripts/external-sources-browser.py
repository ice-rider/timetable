#!/usr/bin/env python3
"""Desktop verification of exact external source reservations on an empty loopback stack."""
import base64
from copy import deepcopy
import importlib.util
import io
import os
from pathlib import Path
import re
from urllib.parse import urlsplit

from openpyxl import Workbook
from playwright.sync_api import expect, sync_playwright

spec = importlib.util.spec_from_file_location("pilot", Path(__file__).with_name("pilot-browser.py"))
pilot = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pilot)


def workbook(rows):
    wb = Workbook()
    wb.active.title = "Synthetic-only"
    for row in rows:
        wb.active.append(row)
    blob = io.BytesIO()
    wb.save(blob)
    return base64.b64encode(blob.getvalue()).decode()


def checked(response):
    assert response.ok, f"{response.request.method} {urlsplit(response.url).path}: HTTP {response.status}"
    return response.json()


def run():
    base = os.environ["TT_PILOT_URL"].rstrip("/")
    origin = urlsplit(base)
    if (
        origin.scheme != "http" or origin.hostname not in {"127.0.0.1", "::1", "localhost"}
        or origin.username or origin.password or origin.path or origin.query or origin.fragment
        or os.environ.get("TT_ALLOW_EMPTY_PILOT") != "1"
    ):
        raise SystemExit("Use a fresh synthetic-only loopback installation.")
    ds = deepcopy(pilot.DATASET)
    ds["name"] = "Synthetic external source verification"
    ds["time_grid"]["periods_per_day"] = 3
    ds["periods"] = [
        {"number": 1, "start": "11:50", "end": "13:20"},
        {"number": 2, "start": "13:30", "end": "15:00"},
        {"number": 3, "start": "15:10", "end": "16:40"},
    ]
    ds["rooms"][0]["source_status"] = "Эксплуатируется"
    ds["disciplines"].append({"key": "ofp", "name": "Общая физическая подготовка"})
    ofp_item = deepcopy(ds["curriculum_items"][0])
    ofp_item.update(discipline="ofp", semester_hours=4)
    ds["curriculum_items"].append(ofp_item)
    ofp_source = workbook([
        ("Группа", "Расписание на Общая физическая подготовка"),
        ("PILOT-1", "Понедельник, 12:20 - 13:50 (3 пара)"),
    ])
    vuc_source = workbook([
        ("Группа", "День ВУЦ"),
        ("PILOT-1", "Четверг"),
        ("PILOT-2", "Пятница"),
        ("PILOT-3", "Суббота"),
    ])
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(
            executable_path=os.environ.get("TT_PILOT_BROWSER"), args=["--no-sandbox", "--disable-dev-shm-usage"]
        )
        try:
            page = browser.new_page(viewport={"width": 1440, "height": 900})
            page.set_default_timeout(15000)
            errors = []
            page.on("pageerror", lambda err: errors.append(str(err)))
            page.goto(base + "/make-timetable/upload")
            page.get_by_label("Логин", exact=True).fill(os.environ["TT_PILOT_LOGIN"])
            page.get_by_label("Пароль", exact=True).fill(os.environ["TT_PILOT_PASSWORD"])
            page.get_by_role("button", name="Войти", exact=True).click()
            expect(page.get_by_role("heading", name="Загрузка", exact=True)).to_be_visible()
            for key in ("groups", "rooms", "schedules", "group-calendars"):
                assert not checked(page.request.get(f"{base}/api/{key}")), "not a fresh database"
            ofp = checked(page.request.post(f"{base}/api/dataset/ofp/preview", data={"dataset": ds, "workbook": ofp_source}))
            assert ofp["can_replace"]
            assert {i["code"] for i in ofp["issues"]} == {"clock_differs_from_grid", "weekly_recurrence_unconfirmed"}
            source = ofp["dataset"]["external_pe"][0]
            assert source["declared_period"] == 3 and (source["start_minute"], source["end_minute"]) == (740, 830)
            assert not source.get("weeks") and not source.get("teachers")
            vuc = checked(page.request.post(f"{base}/api/dataset/vuc-days/preview",
                                            data={"base": ofp["dataset"], "workbook": vuc_source}))
            assert vuc["can_replace"] and len(vuc["dataset"]["external_pe"]) == 1
            assert [g["vuc_day"] for g in vuc["dataset"]["groups"]] == ["TH", "FR", "SA"]
            assert not checked(page.request.get(f"{base}/api/groups")), "preview unexpectedly activated data"
            imported = checked(page.request.post(f"{base}/api/dataset", data={
                "dataset": vuc["dataset"], "academic_period": "Synthetic external", "confirm_replace": True,
            }))
            assert imported["groups"] == 3 and imported["rooms"] == 1
            assert checked(page.request.put(f"{base}/api/group-calendars/{pilot.CALENDAR_KEY}", data=pilot.CALENDAR))["confirmed"]
            print("PASS exact source workbook preview with no manual discipline/period mapping, all VUC forms and explicit activation", flush=True)

            # Activation used the authenticated API above; reload the UI to
            # pick up that active revision as a different dispatch tab would.
            page.reload(wait_until="domcontentloaded")
            expect(page.get_by_role("heading", name="Загрузка", exact=True)).to_be_visible()
            nav = page.get_by_role("navigation", name="Этапы планирования")
            nav.get_by_role("button", name=re.compile("Правила")).click()
            page.get_by_label("Название профиля").filter(visible=True).fill("Synthetic External")
            with page.expect_response(lambda r: r.request.method == "POST" and urlsplit(r.url).path == "/api/weight-profiles") as receipt:
                page.get_by_role("button", name="Сохранить профиль", exact=True).click()
            profile = checked(receipt.value)
            expect(page.get_by_role("combobox", name="Профиль весов", exact=True)).to_have_value(str(profile["id"]))
            nav.get_by_role("button", name=re.compile("Очная форма")).click()
            page.get_by_label("Название варианта").fill("Synthetic External")
            page.get_by_label("Работать до остановки").check()
            start = page.get_by_role("button", name="Создать сценарий и начать V1", exact=True)
            try:
                expect(start).to_be_enabled()
            except AssertionError as exc:
                disabled = page.locator("#generation-unavailable")
                raise AssertionError(disabled.text_content(timeout=1000) if disabled.count() else str(exc)) from exc
            with page.expect_response(lambda r: r.request.method == "POST" and urlsplit(r.url).path == "/api/schedule-jobs") as receipt:
                start.click()
            job = checked(receipt.value)
            expect(page.get_by_role("heading", name="Промежуточное расписание", exact=True)).to_be_visible()
            page.get_by_role("button", name="Остановить и сохранить", exact=True).click()
            page.wait_for_function("""async id => {
              const r = await fetch('/api/schedule-jobs/' + id);
              if (!r.ok) return false;
              const j = await r.json();
              return j.schedule_id || j.result?.schedule_id;
            }""", arg=job["id"], timeout=25000)
            stored_job = checked(page.request.get(f"{base}/api/schedule-jobs/{job['id']}"))
            sid = stored_job.get("schedule_id") or stored_job["result"]["schedule_id"]
            saved = checked(page.request.get(f"{base}/api/schedules/{sid}"))
            assert saved["hard_violations"] == 0 and not saved["ready"]
            facts = {f["kind"]: f for f in saved["external_facts"]}
            assert set(facts) == {"ofp", "vuc"}
            assert facts["ofp"]["start_minute"] == 740 and facts["ofp"]["end_minute"] == 830
            assert facts["ofp"]["weekly_source"] and facts["ofp"]["room_display"] == "Зал"
            assert facts["vuc"]["day"] == "TH" and "start_minute" not in facts["vuc"]
            ordinary = [l for l in saved["lessons"] if l["placed"]]
            assert len(ordinary) == 1
            assert ordinary[0]["day"] != "TH"
            assert (ordinary[0]["day"], ordinary[0]["period"]) not in [("MO", 1), ("MO", 2)]
            assert sum(row["missing_hours"] for row in saved["missing_diagnostics"]["items"]
                       if row["reason_code"] == "external_pe_reconciliation") == 4, saved["missing_diagnostics"]
            scenario = job["scenario_id"]
            page.goto(f"{base}/make-timetable/review?scenario_id={scenario}&schedule_id={sid}&profile_id={profile['id']}")
            summary = page.get_by_text(re.compile(r"Внешние занятия и ограничения \(2\)")).first
            expect(summary).to_be_visible()
            summary.click()
            exact = page.get_by_text(re.compile(r"12:20–13:50.*Зал")).first
            expect(exact).to_be_visible()
            expect(page.get_by_text(re.compile(r"ВУЦ.*PILOT-1.*Четверг")).first).to_be_visible()
            page.set_viewport_size({"width": 1280, "height": 800})
            expect(exact).to_be_visible()
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth + 1")
            assert not errors, errors
            print("PASS 1440/1280 desktop: authored 12:20–13:50 / external hall; VUC all day; no duplicated OFP hours or classroom", flush=True)
        finally:
            browser.close()


if __name__ == "__main__":
    run()
