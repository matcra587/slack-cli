package output

import (
	"strconv"

	"github.com/gechr/primer/table"
)

// SearchFile exposes file metadata without download URLs or private content.
type SearchFile struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Title    string `json:"title,omitempty"`
	Filetype string `json:"filetype,omitempty"`
	Size     int    `json:"size"`
}

func (c *CommandContext) writeSearchFiles(files []SearchFile, cell func(string) table.Cell) error {
	columns := []table.Column[SearchFile]{
		{Name: "id", Header: "FILE ID", Render: func(f SearchFile, _ *table.RenderContext) table.Cell {
			return c.hashCell("file:"+f.ID, f.ID)
		}},
		{Name: "filetype", Header: "TYPE", Render: func(f SearchFile, _ *table.RenderContext) table.Cell {
			return table.TextCell(terminalText(f.Filetype))
		}},
		{Name: "size", Header: "BYTES", Render: func(f SearchFile, _ *table.RenderContext) table.Cell {
			return table.TextCell(strconv.Itoa(f.Size))
		}},
		{Name: "name", Header: "NAME", Flex: true, Render: func(f SearchFile, _ *table.RenderContext) table.Cell {
			return cell(terminalText(f.Name))
		}},
		{Name: "title", Header: "TITLE", Flex: true, Render: func(f SearchFile, _ *table.RenderContext) table.Cell {
			return cell(terminalText(f.Title))
		}},
	}
	return c.WriteString(renderTable(c, columns, files))
}
