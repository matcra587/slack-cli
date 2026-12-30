package message

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/matcra587/slack-cli/internal/agent"
	"github.com/matcra587/slack-cli/internal/blockkit"
	"github.com/spf13/cobra"
)

// Source describes a message body and how to interpret it.
type Source struct {
	Message  string
	File     string
	Blocks   bool
	chart    string
	display  string
	table    bool
	card     bool
	title    string
	pageSize int
}

func (s *Source) RegisterFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVarP(&s.Message, "message", "m", "", "Markdown text or JSON for the selected format")
	flags.StringVarP(&s.File, "file", "f", "", "Read a file or use - for stdin")
	flags.BoolVarP(&s.Blocks, "blocks", "b", false, "Treat message source as raw Block Kit JSON")
	flags.StringVarP(&s.display, "display", "G", "", "Turn JSON into a Slack block")
	flags.StringVarP(&s.chart, "chart", "g", "", "Plot a JSON object of numbers or rows with a label field")
	flags.BoolVarP(&s.table, "table", "d", false, "Show a JSON array of rows as a sortable table")
	flags.BoolVarP(&s.card, "card", "C", false, "Show a JSON object with title and body as a card")
	flags.StringVarP(&s.title, "title", "T", "", "Required for charts, tables, containers, layouts and plans")
	flags.IntVarP(&s.pageSize, "page-size", "P", 0, "Rows per page for --table (1 to 100)")
	cmd.MarkFlagsMutuallyExclusive("message", "file")
	cmd.Example += `

  # Choose a message format and see example inputs
  $ slick agent guide format-msg --section Decide --output=human`
}

// Structured reports whether Slack should build notification text from the blocks.
func (s Source) Structured() bool {
	return s.Blocks || s.display != "" || s.chart != "" || s.table || s.card
}

func (s Source) validate(cmd *cobra.Command) error {
	flags := cmd.Flags()
	if flags.Changed("chart") && !slices.Contains(blockkit.ChartTypes(), s.chart) {
		return fmt.Errorf("--chart must be one of %s", strings.Join(blockkit.ChartTypes(), ", "))
	}
	if flags.Changed("display") {
		if err := blockkit.CheckDisplay(s.display, s.title); err != nil {
			return err
		}
	}
	selected := false
	for _, active := range []bool{s.Blocks, s.display != "", s.chart != "", s.table, s.card} {
		if active && selected {
			return errors.New("choose only one of --blocks, --chart, --table, --card or --display")
		}
		selected = selected || active
	}
	if flags.Changed("title") {
		if strings.TrimSpace(s.title) == "" {
			return errors.New("--title must not be blank")
		}
		if s.chart == "" && !s.table && !s.card && s.display == "" {
			return errors.New("--title requires --chart, --table, --card or --display")
		}
	} else if s.chart != "" || s.table {
		return errors.New("supply --title for a chart or table")
	}
	if flags.Changed("page-size") {
		if !s.table {
			return errors.New("--page-size requires --table")
		}
		if s.pageSize < 1 || s.pageSize > 100 {
			return errors.New("--page-size must be between 1 and 100")
		}
	}
	return nil
}

// Compose validates the mode before reading a file or waiting for stdin.
func (s Source) Compose(cmd *cobra.Command, stdin io.Reader, attribution agent.Attribution) (string, []blockkit.Block, error) {
	if err := s.validate(cmd); err != nil {
		return "", nil, err
	}
	content, err := ReadMessageSource(stdin, s)
	if err != nil {
		return "", nil, err
	}
	var block blockkit.Block
	var mode string
	switch {
	case s.display != "":
		mode = "--display " + s.display
		block, err = blockkit.NewDisplay(content, s.title, s.display)
	case s.chart != "":
		mode = "--chart " + s.chart
		block, err = blockkit.NewChart(content, s.title, s.chart)
	case s.table:
		mode = "--table"
		block, err = blockkit.NewDataTable(content, s.title, s.pageSize)
	case s.card:
		mode = "--card"
		block, err = blockkit.NewCard(content, s.title)
	default:
		blocks, err := ComposeBlocks(content, s.Blocks, attribution)
		return content, blocks, err
	}
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", mode, err)
	}
	blocks, err := finishBlocks([]blockkit.Block{block}, attribution)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", mode, err)
	}
	return "", blocks, nil
}
