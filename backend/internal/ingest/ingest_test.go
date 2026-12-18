package ingest

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"
)

const roundTripTTX = `{"kind":"source","id":"schedule-3","format":"ttx/2","adapter":"timetable-generator","teaching_weeks":[1,2]}
{"kind":"period","n":1,"start":"08:30","end":"10:00"}
{"kind":"period","n":2,"start":"10:10","end":"11:40"}
{"kind":"group","key":"G & \"one\"","size":null}
{"kind":"teacher","key":"Teacher \"A\""}
{"kind":"teacher","key":"Teacher & B"}
{"kind":"place","key":"shared_facility:Center \"A\" & B","title":"Center \"A\" & B","virtual":true}
{"kind":"lesson","id":1,"refs":[],"audience":[{"group":"G & \"one\"","subgroup":1,"division":"lab"}],"day":"mon","period":1,"parity":"odd","weeks":[1],"duration":2,"alternating_with":2,"lesson_type":"lab","discipline":"Course \"X\" & Y","teachers":["Teacher \"A\"","Teacher & B"],"place":"shared_facility:Center \"A\" & B"}
{"kind":"lesson","id":2,"refs":[],"audience":[{"group":"G & \"one\"","subgroup":2,"division":"lab"}],"day":"mon","period":1,"parity":"even","weeks":[2],"duration":2,"alternating_with":1,"lesson_type":"lab","discipline":"Course \"X\" & Y","teachers":["Teacher \"A\"","Teacher & B"],"place":"shared_facility:Center \"A\" & B"}`

func makeRoundTripXLSX(t *testing.T, payload string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zw := zip.NewWriter(&buffer)
	files := map[string]string{
		"xl/workbook.xml":            `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="G" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet"/></Relationships>`,
	}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="AA1" t="inlineStr"><is><t>TIMETABLE_TTX_ROUNDTRIP_V1</t></is></c></row>`)
	for i, line := range strings.Split(payload, "\n") {
		if line == "" {
			continue
		}
		fmt.Fprintf(&sheet, `<row r="%d"><c r="AA%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c></row>`, i+2, i+2, xmlEscape(line))
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	files["xl/worksheets/sheet1.xml"] = sheet.String()
	for name, content := range files {
		entry, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func xmlEscape(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	return value
}

func TestLoadTTXRoundTripPreservesNormalizedLessons(t *testing.T) {
	batch, err := Load("schedule.ttx", []byte(roundTripTTX))
	if err != nil {
		t.Fatal(err)
	}
	if batch.Source.Format != "ttx/2" || len(batch.Source.TeachingWeeks) != 2 || len(batch.Lessons) != 2 {
		t.Fatalf("unexpected batch summary: %+v", batch)
	}
	first := batch.Lessons[0]
	if first.Duration != 2 || first.AlternatingWith != 2 || first.Weeks[0] != 1 || first.Audience[0].Subgroup == nil || *first.Audience[0].Subgroup != 1 || first.Place != `shared_facility:Center "A" & B` || len(first.Teachers) != 2 {
		t.Fatalf("round-trip fields lost: %+v", first)
	}
}

func TestLoadExcelRoundTripUsesCanonicalTTXPayload(t *testing.T) {
	batch, err := Load("schedule.xlsx", makeRoundTripXLSX(t, roundTripTTX))
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Lessons) != 2 || batch.Lessons[1].AlternatingWith != 1 || batch.Lessons[1].Weeks[0] != 2 {
		t.Fatalf("Excel adapter lost exact lesson data: %+v", batch.Lessons)
	}
}

func TestLoadExcelRoundTripRejectsMalformedPayload(t *testing.T) {
	if _, err := Load("schedule.xlsx", makeRoundTripXLSX(t, `{"kind":`)); err == nil {
		t.Fatal("expected malformed hidden TTX payload to fail")
	}
}
