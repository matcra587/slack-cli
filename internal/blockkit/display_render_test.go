package blockkit_test

import (
	"testing"

	"github.com/matcra587/slack-cli/internal/blockkit"
	slackgo "github.com/slack-go/slack"
)

func TestStaticDisplay(t *testing.T) {
	series := []slackgo.DataVisualizationDataSeries{{Name: "Errors", Data: []slackgo.DataVisualizationDataPoint{{Label: "Mon", Value: -1.5}}}}
	for _, chart := range []slackgo.DataVisualizationChart{
		&slackgo.DataVisualizationBarChart{Series: series},
		&slackgo.DataVisualizationLineChart{Series: series},
		&slackgo.DataVisualizationAreaChart{Series: series},
	} {
		blocks := []blockkit.Block{
			&slackgo.CardBlock{HeroImage: &slackgo.ImageBlockElement{AltText: "Photo"}},
			&slackgo.DataTableBlock{Caption: "Report"},
			&slackgo.DataVisualizationBlock{Title: "Delta", Chart: chart},
		}
		const want = "Photo\nReport\nDelta\nErrors\nMon: -1.5\n"
		if blockkit.RenderMarkdown(blocks) != want || blockkit.RenderPlain(blocks) != want {
			t.Errorf("unexpected rendering for %T", chart)
		}
	}
}
