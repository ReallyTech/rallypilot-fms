package reports

import (
	"encoding/csv"
	"io"
)

// utf8ByteOrderMark makes Excel read the file as UTF-8, so Chinese names survive.
const utf8ByteOrderMark = "\xef\xbb\xbf"

// WriteCSV writes a report as RFC 4180 CSV with CRLF line endings. The radio
// kiosk format is plain "team,key" lines: no byte order mark and no header.
func WriteCSV(writer io.Writer, report Report, radioKioskFormat bool) error {
	if !radioKioskFormat {
		if _, err := io.WriteString(writer, utf8ByteOrderMark); err != nil {
			return err
		}
	}
	output := csv.NewWriter(writer)
	output.UseCRLF = true
	if !radioKioskFormat {
		if err := output.Write(report.Columns); err != nil {
			return err
		}
	}
	if err := output.WriteAll(report.Rows); err != nil {
		return err
	}
	output.Flush()
	return output.Error()
}
