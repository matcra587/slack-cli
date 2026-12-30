package blockkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	slackgo "github.com/slack-go/slack"
)

func ChartTypes() []string {
	return []string{"pie", "bar", "line", "area"}
}

// NewChart accepts a label-to-number object, or rows for multiple series.
func NewChart(content, title, kind string) (Block, error) {
	if !slices.Contains(ChartTypes(), kind) {
		return nil, fmt.Errorf("--chart must be one of %s", strings.Join(ChartTypes(), ", "))
	}
	if strings.TrimSpace(title) == "" {
		return nil, errors.New("--chart requires a nonblank --title")
	}
	var axis slackgo.DataVisualizationAxisConfig
	var series []slackgo.DataVisualizationDataSeries
	if kind != "pie" && strings.HasPrefix(strings.TrimLeft(content, " \t\r\n"), "[") {
		rows, err := parseRecords(content, 20)
		if err != nil {
			return nil, err
		}
		axis, series, err = chartSeries(rows)
		if err != nil {
			return nil, err
		}
	} else {
		records, err := parseRecords(content, 0)
		if err != nil {
			return nil, err
		}
		row := records[0]
		limit := 20
		if kind == "pie" {
			limit = 12
		}
		if len(row.keys) > limit {
			return nil, fmt.Errorf("%s chart accepts at most %d labels", kind, limit)
		}
		var segments []slackgo.DataVisualizationSegment
		values := slackgo.NewDataVisualizationDataSeries("Value")
		for i, label := range row.keys {
			value, err := chartNumber(row.fields[label])
			if err != nil {
				return nil, fmt.Errorf("chart field %d: %w", i+1, err)
			}
			if kind == "pie" {
				segments = append(segments, slackgo.NewDataVisualizationSegment(label, value))
			} else {
				values.Data = append(values.Data, slackgo.NewDataVisualizationDataPoint(label, value))
			}
		}
		if kind == "pie" {
			return slackgo.NewDataVisualizationBlock(title, slackgo.NewDataVisualizationPieChart(segments...)), nil
		}
		axis = slackgo.NewDataVisualizationAxisConfig(row.keys...)
		series = []slackgo.DataVisualizationDataSeries{values}
	}
	var chart slackgo.DataVisualizationChart
	switch kind {
	case "bar":
		chart = slackgo.NewDataVisualizationBarChart(axis, series...)
	case "line":
		chart = slackgo.NewDataVisualizationLineChart(axis, series...)
	case "area":
		chart = slackgo.NewDataVisualizationAreaChart(axis, series...)
	}
	return slackgo.NewDataVisualizationBlock(title, chart), nil
}

func chartSeries(rows []dataRecord) (slackgo.DataVisualizationAxisConfig, []slackgo.DataVisualizationDataSeries, error) {
	var axis slackgo.DataVisualizationAxisConfig
	keys := rows[0].keys
	var series []slackgo.DataVisualizationDataSeries
	for _, key := range keys {
		if key != "label" {
			series = append(series, slackgo.NewDataVisualizationDataSeries(key))
		}
	}
	if len(series) < 1 || len(series) > 12 {
		return axis, nil, errors.New("chart rows require a label and 1 to 12 numeric series")
	}
	for i, row := range rows {
		if !row.matches(keys) {
			return axis, nil, fmt.Errorf("chart row %d must have the same fields as row 1", i+1)
		}
		label, ok := row.fields["label"].(string)
		if !ok || strings.TrimSpace(label) == "" {
			return axis, nil, fmt.Errorf("chart row %d requires a nonblank string field named label", i+1)
		}
		axis.Categories = append(axis.Categories, label)
		for j := range series {
			s := &series[j]
			n, err := chartNumber(row.fields[s.Name])
			if err != nil {
				return axis, nil, fmt.Errorf("chart row %d series %d: %w", i+1, j+1, err)
			}
			s.Data = append(s.Data, slackgo.NewDataVisualizationDataPoint(label, n))
		}
	}
	return axis, series, nil
}

func chartNumber(value any) (float64, error) {
	n, ok := value.(json.Number)
	if !ok {
		return 0, errors.New("expected a JSON number without quotes")
	}
	if !preservesNumber(n) {
		return 0, errors.New("number would lose precision")
	}
	return n.Float64()
}
