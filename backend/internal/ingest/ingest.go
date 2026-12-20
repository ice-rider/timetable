// Package ingest turns uploaded files into ttx batches. A file is either ttx itself (JSON
// Lines, any producer) or a spreadsheet that one of the adapters recognises.
package ingest

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/tandem"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/ttx"
)

// ErrUnsupported is returned when no adapter accepts the file.
var ErrUnsupported = errors.New("unsupported file: expected TTX JSON Lines, a Timetable-exported Excel workbook, or a Тандем .xls/.xlsx timetable")

// Load detects the file type and converts it. name is used for the source description only.
func Load(name string, data []byte) (*ttx.Batch, error) {
	if trimmed := bytes.TrimLeft(data, " \t\r\n\xef\xbb\xbf"); len(trimmed) > 0 && trimmed[0] == '{' {
		return ttx.Read(bytes.NewReader(trimmed))
	}
	if !sheet.IsSpreadsheet(data) {
		return nil, ErrUnsupported
	}
	wb, err := sheet.Read(data)
	if err != nil {
		return nil, fmt.Errorf("read spreadsheet: %w", err)
	}
	for _, worksheet := range wb.Sheets {
		// Exported workbooks carry canonical TTX JSON Lines in a hidden column.
		if worksheet.At(sheet.Pos{Row: 0, Col: 26}) != "TIMETABLE_TTX_ROUNDTRIP_V1" {
			continue
		}
		var lines strings.Builder
		for row := 1; row <= worksheet.MaxRow; row++ {
			if value := worksheet.At(sheet.Pos{Row: row, Col: 26}); value != "" {
				lines.WriteString(value)
				lines.WriteByte('\n')
			}
		}
		return ttx.Read(strings.NewReader(lines.String()))
	}
	if tandem.Detect(wb) {
		return tandem.Convert(wb, name, data)
	}
	return nil, ErrUnsupported
}
