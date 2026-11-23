package schedule

import (
	"encoding/csv"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"io"
	"slices"
	"strconv"
)

const firstSurrogateColumn = 7

var header = []string{"number", "red1", "red2", "red3", "blue1", "blue2", "blue3", "red1_surrogate", "red2_surrogate", "red3_surrogate", "blue1_surrogate", "blue2_surrogate", "blue3_surrogate"}

// WriteCSV writes matches in the import format.
func WriteCSV(w io.Writer, matches []Match) error {
	writer := csv.NewWriter(w)
	if err := writer.Write(header); err != nil {
		return err
	}
	for _, match := range matches {
		row := []string{strconv.Itoa(match.Number)}
		for _, team := range slots(match) {
			row = append(row, strconv.Itoa(team))
		}
		for _, surrogate := range surrogateFlags(match) {
			if surrogate {
				row = append(row, "1")
			} else {
				row = append(row, "0")
			}
		}
		if err := writer.Write(row); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// ReadCSV parses the import format, reporting the row of any problem.
func ReadCSV(r io.Reader) ([]Match, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	headerRow, err := reader.Read()
	if err != nil {
		return nil, messages.WrapCause(nil, err, "schedule.csv_row", "row", 1)
	}
	if !slices.Equal(headerRow, header) {
		return nil, messages.Wrap(nil, "schedule.csv_header")
	}
	matches := []Match{}
	for rowNumber := 2; ; rowNumber++ {
		columns, err := reader.Read()
		if err == io.EOF {
			return matches, nil
		}
		if err != nil {
			return nil, messages.WrapCause(nil, err, "schedule.csv_row", "row", rowNumber)
		}
		if len(columns) != len(header) {
			return nil, messages.Wrap(nil, "schedule.csv_columns", "row", rowNumber)
		}
		values := make([]int, len(columns))
		for column, text := range columns {
			values[column], err = strconv.Atoi(text)
			if err != nil {
				return nil, messages.Wrap(nil, "schedule.csv_number", "row", rowNumber, "column", column+1)
			}
			if column >= firstSurrogateColumn && values[column] != 0 && values[column] != 1 {
				return nil, messages.Wrap(nil, "schedule.csv_surrogate", "row", rowNumber)
			}
		}
		match := Match{Number: values[0]}
		for station := range maxTeamsPerAlliance {
			match.Red[station] = values[station+1]
			match.Blue[station] = values[station+4]
			match.RedSurrogate[station] = values[station+7] == 1
			match.BlueSurrogate[station] = values[station+10] == 1
		}
		matches = append(matches, match)
	}
}
