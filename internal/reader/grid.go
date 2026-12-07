package reader

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/HituziANDO/md2xls/internal/parser"
	"github.com/xuri/excelize/v2"
)

// In the native layout, only a table with a shaded header uses columns beyond A.
func hasGridData(f *excelize.File, sheet string, rows [][]string) (bool, error) {
	inTable := false
	styles := make(map[int]*parsedStyle)
	for i, row := range rows {
		if len(row) == 0 {
			inTable = false
			continue
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		id, err := f.GetCellStyle(sheet, cell)
		if err != nil {
			return false, err
		}
		style, err := getCachedStyle(f, id, styles)
		if err != nil {
			return false, err
		}
		inTable = hasAllBorders(style.Border) && (hasFillColor(style.Fill, "#DDDDDD") || (inTable && hasFillColor(style.Fill, "#FFFFFF")))
		if len(row) > 1 && !inTable {
			return true, nil
		}
	}
	return false, nil
}

// rowBlock occupies a known range of worksheet rows, including internal blank rows.
type rowBlock struct {
	component parser.Component
	height    int
}

// gridHeadings finds the heading rows of a grid sheet. A heading is the only
// value in its row, all of its text is bold, and the cell has no borders. The
// content after it, past any blank rows, must be a picture or a row whose
// first value is further right: a bold value followed by text in its own
// column stays a bold paragraph. Headings start at topLevel and go one level
// deeper for each heading column further right.
func (r *Reader) gridHeadings(f *excelize.File, sheet string, rows [][]string, images []parser.Image, blocks map[int]rowBlock, styles map[int]*parsedStyle, topLevel int) (map[int]rowBlock, error) {
	covered := make(map[int]bool)
	for start, block := range blocks {
		for row := start; row < start+block.height; row++ {
			covered[row] = true
		}
	}
	columns := make(map[int]int) // heading row -> zero-based column
	texts := make(map[int]string)
	for i, row := range rows {
		number := i + 1
		col := firstValueColumn(row)
		if col < 0 || covered[number] || firstValueColumn(row[col+1:]) >= 0 || strings.Contains(row[col], "\n") ||
			continuesTableAbove(rows, i, col, columns) {
			continue
		}
		text := row[col]
		if r.stripHeadingNumber() {
			text = WithoutHeadingNumber(text)
		}
		if text == "" || !introducesIndentedContent(rows, i, col, images) {
			continue
		}
		cell, _ := excelize.CoordinatesToCellName(col+1, number)
		id, err := f.GetCellStyle(sheet, cell)
		if err != nil {
			return nil, err
		}
		style, err := getCachedStyle(f, id, styles)
		if err != nil {
			return nil, err
		}
		if hasBorder(style.Border) || !entirelyBold(cellRichText(f, sheet, cell, row[col], style.Font, "")) {
			continue
		}
		columns[number] = col
		texts[number] = text
	}

	levels := slices.Compact(slices.Sorted(maps.Values(columns)))
	headings := make(map[int]rowBlock, len(columns))
	for row, col := range columns {
		level := min(topLevel+slices.Index(levels, col), 6)
		headings[row] = rowBlock{component: gridHeading(level, texts[row], row), height: 1}
	}
	return headings, nil
}

// continuesTableAbove reports whether the cell at col in rows[i] is a row of
// the table above, such as a group label or a subtotal, and not a heading:
// a row above it, back to a blank row or a heading, has a value in col, or
// the rows above it, back to a blank row, include a row with several values
// and do not start at a heading.
func continuesTableAbove(rows [][]string, i, col int, headings map[int]int) bool {
	table := false
	for above := i - 1; above >= 0 && firstValueColumn(rows[above]) >= 0; above-- {
		if _, ok := headings[above+1]; ok {
			return false
		}
		if col < len(rows[above]) && rows[above][col] != "" {
			return true
		}
		first := firstValueColumn(rows[above])
		table = table || firstValueColumn(rows[above][first+1:]) >= 0
	}
	return table
}

// introducesIndentedContent reports whether the content after rows[i], past
// blank rows, is a picture or a row whose first value is right of col.
func introducesIndentedContent(rows [][]string, i, col int, images []parser.Image) bool {
	next := i + 1
	for next < len(rows) && firstValueColumn(rows[next]) < 0 {
		next++
	}
	// Image lines and worksheet rows are one-based.
	for _, img := range images {
		if img.Line > i+1 && (next == len(rows) || img.Line < next+1) {
			return true
		}
	}
	return next < len(rows) && firstValueColumn(rows[next]) > col
}

// firstValueColumn returns the zero-based column of the first value in row, or -1.
func firstValueColumn(row []string) int {
	return slices.IndexFunc(row, func(value string) bool { return value != "" })
}

func hasBorder(borders []excelize.Border) bool {
	return slices.ContainsFunc(borders, func(b excelize.Border) bool { return b.Style > 0 })
}

// entirelyBold reports whether every visible character of a cell is bold.
func entirelyBold(segments []parser.RichTextSegment) bool {
	return len(segments) > 0 && !slices.ContainsFunc(segments, func(s parser.RichTextSegment) bool {
		return !s.Bold && strings.TrimSpace(s.Text) != ""
	})
}

func gridHeading(level int, text string, row int) parser.Component {
	switch level {
	case 1:
		return parser.H1{Text: text, Line: row}
	case 2:
		return parser.H2{Text: text, Line: row}
	case 3:
		return parser.H3{Text: text, Line: row}
	case 4:
		return parser.H4{Text: text, Line: row}
	case 5:
		return parser.H5{Text: text, Line: row}
	default:
		return parser.H6{Text: text, Line: row}
	}
}

// Non-empty rows between blank rows or previously identified blocks belong
// to the same grid region.
func gridRunLength(rows [][]string, firstRow int, blocks map[int]rowBlock) int {
	end := 0
	for end < len(rows) && len(rows[end]) > 0 && blocks[firstRow+end].height == 0 {
		end++
	}
	return end
}

// Blank rows separate tables. Keep each occupied column at the same position
// throughout a table, including columns whose first value occurs late in it.
func gridBlocks(f *excelize.File, sheet string, rows [][]string, images []parser.Image, rowBlocks map[int]rowBlock) ([]parser.Component, error) {
	styles := make(map[int]*parsedStyle)
	// A table remains intact if a floating picture is anchored inside its rows.
	slices.SortStableFunc(images, func(a, b parser.Image) int { return cmp.Compare(a.Line, b.Line) })
	rowNumber := 1
	var blocks []parser.Component
	for len(rows) > 0 || len(images) > 0 {
		if len(images) > 0 && (len(rows) == 0 || images[0].Line < rowNumber) {
			blocks = append(blocks, images[0])
			images = images[1:]
			continue
		}
		if block, ok := rowBlocks[rowNumber]; ok {
			blocks = append(blocks, block.component)
			rowNumber += block.height
			rows = rows[block.height:]
			continue
		}
		if len(rows[0]) == 0 {
			rowNumber++
			rows = rows[1:]
			continue
		}
		end := gridRunLength(rows, rowNumber, rowBlocks)
		var columns []int
		used := map[int]bool{}
		for _, row := range rows[:end] {
			for j, value := range row {
				if value != "" && !used[j] {
					columns = append(columns, j)
					used[j] = true
				}
			}
		}
		slices.Sort(columns)
		var data [][]string
		var rich [][][]parser.RichTextSegment
		for i, row := range rows[:end] {
			cells := make([]string, len(columns))
			segments := make([][]parser.RichTextSegment, len(columns))
			for j, c := range columns {
				if c >= len(row) || row[c] == "" {
					continue
				}
				cells[j] = row[c]
				cell, _ := excelize.CoordinatesToCellName(c+1, rowNumber+i)
				id, err := f.GetCellStyle(sheet, cell)
				if err != nil {
					return nil, err
				}
				style, err := getCachedStyle(f, id, styles)
				if err != nil {
					return nil, err
				}
				// Font families in arbitrary workbooks do not identify inline code.
				segments[j] = cellRichText(f, sheet, cell, row[c], style.Font, "")
			}
			data = append(data, cells)
			rich = append(rich, segments)
		}
		if len(columns) == 1 {
			for i, row := range data {
				blocks = append(blocks, parser.PlainText{Text: row[0], RichText: rich[i][0]})
				for len(images) > 0 && images[0].Line <= rowNumber+i {
					blocks = append(blocks, images[0])
					images = images[1:]
				}
			}
		} else if len(columns) > 1 {
			blocks = append(blocks, parser.Table{Header: data[0], Data: data[1:], HeaderRichText: rich[0], DataRichText: rich[1:]})
		}
		rowNumber += end
		rows = rows[end:]
	}
	return blocks, nil
}

// A run of boxed cells with the same horizontal extent is a one-column table.
// Only inspect blocks that would otherwise be plain text. Sparse data rows in
// a wider table must stay with their original header.
func singleColumnTables(f *excelize.File, sheet string, rows [][]string, merges map[string]string, styles map[int]*parsedStyle, native bool) (map[int]rowBlock, error) {
	tables := make(map[int]rowBlock)
	for start := 0; start < len(rows); {
		end := start
		for end < len(rows) && len(rows[end]) > 0 {
			end++
		}
		column := soleValueColumn(rows[start:end])
		if column < 0 || end-start < 2 {
			start = end + 1
			continue
		}

		var table *parser.Table
		lastCol := 0
		for i := start; i < end; i++ {
			cell, _ := excelize.CoordinatesToCellName(column+1, i+1)
			id, err := f.GetCellStyle(sheet, cell)
			if err != nil {
				return nil, err
			}
			style, err := getCachedStyle(f, id, styles)
			if err != nil {
				return nil, err
			}
			rightCol, err := boxedCellEnd(f, sheet, cell, merges[cell], style, styles)
			if err != nil {
				return nil, err
			}
			if rightCol == 0 || (native && hasAllBorders(style.Border) && hasFillColor(style.Fill, "#DDDDDD")) {
				table = nil
				continue
			}
			value := rows[i][column]
			rich := [][]parser.RichTextSegment{cellRichText(f, sheet, cell, value, style.Font, "")}
			if table == nil || rightCol != lastCol {
				table = &parser.Table{Header: []string{value}, HeaderRichText: rich, Line: i + 1}
				lastCol = rightCol
				continue
			}
			table.Data = append(table.Data, []string{value})
			table.DataRichText = append(table.DataRichText, rich)
			tables[table.Line] = rowBlock{component: table, height: 1 + len(table.Data)}
		}
		start = end + 1
	}
	return tables, nil
}

// soleValueColumn returns the column occupied in every row, or -1 for other layouts.
func soleValueColumn(rows [][]string) int {
	column := -1
	for _, row := range rows {
		occupied := false
		for i, value := range row {
			if value != "" {
				if column >= 0 && column != i {
					return -1
				}
				column, occupied = i, true
			}
		}
		if !occupied {
			return -1
		}
	}
	return column
}

// Excel can store the right border on the last physical cell of a merged row.
func boxedCellEnd(f *excelize.File, sheet, cell, merged string, style *parsedStyle, styles map[int]*parsedStyle) (int, error) {
	col, row, _ := excelize.CellNameToCoordinates(cell)
	last := col
	border := style.Border
	if merged != "" {
		_, end, _ := strings.Cut(merged, ":")
		endCol, endRow, _ := excelize.CellNameToCoordinates(end)
		if endRow != row {
			return 0, nil
		}
		last = endCol
		if !hasAllBorders(border) {
			id, err := f.GetCellStyle(sheet, end)
			if err != nil {
				return 0, err
			}
			endStyle, err := getCachedStyle(f, id, styles)
			if err != nil {
				return 0, err
			}
			for _, edge := range endStyle.Border {
				if edge.Type == "right" && edge.Style > 0 {
					border = append(slices.Clone(border), edge)
					break
				}
			}
		}
	}
	if hasAllBorders(border) {
		return last, nil
	}
	return 0, nil
}
