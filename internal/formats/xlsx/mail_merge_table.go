package xlsx

import (
	"bytes"
	"fmt"

	"github.com/xuri/excelize/v2"
)

// ReadLocalTable reads local cached/formatted cell values without altering the
// workbook, refreshing connections, or recalculating formulas.
func ReadLocalTable(path, sheet string, maxRows, maxColumns int) ([][]string, error) {
	source, err := loadWorkbookSource(path)
	if err != nil {
		return nil, err
	}
	workbook, err := excelize.OpenReader(bytes.NewReader(source.content))
	if err != nil {
		return nil, err
	}
	defer workbook.Close()
	if sheet == "" {
		sheets := workbook.GetSheetList()
		if len(sheets) == 0 {
			return nil, fmt.Errorf("the workbook has no worksheets")
		}
		sheet = sheets[0]
	}
	rows, err := workbook.Rows(sheet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	table := [][]string{}
	for rows.Next() {
		if len(table) >= maxRows {
			return nil, fmt.Errorf("the worksheet exceeds %d rows including its header", maxRows)
		}
		row, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		if len(row) > maxColumns {
			return nil, fmt.Errorf("the worksheet exceeds %d columns", maxColumns)
		}
		table = append(table, row)
	}
	if err := rows.Error(); err != nil {
		return nil, err
	}
	return table, nil
}
