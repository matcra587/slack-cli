package output

import (
	"regexp"
	"strings"

	"github.com/gechr/primer/table"
)

var (
	searchToken    = regexp.MustCompile(`(?:[^"\s]|"[^"]*"?)+`)
	searchModifier = regexp.MustCompile(`^[[:alpha:]_]+:([^/]|$)`)
)

// Slack's highlight option can replace a file name with its title. Only
// decorate visible text, leaving both the request and the result data intact.
func (c *CommandContext) searchCell(query string) func(string) table.Cell {
	if !c.IsTTY || !c.StdoutStyled() {
		return table.TextCell
	}
	pattern := searchPattern(query)
	if pattern == nil {
		return table.TextCell
	}
	bold := c.tableContext().Theme.RenderBold
	return func(text string) table.Cell {
		return table.StyledCell(pattern.ReplaceAllStringFunc(text, bold), text)
	}
}

func searchPattern(query string) *regexp.Regexp {
	var terms []string
	for _, token := range searchToken.FindAllString(query, -1) {
		if strings.HasPrefix(token, "-") || token == "OR" || token == "AND" {
			continue
		}
		if strings.HasPrefix(token, `"`) && strings.HasSuffix(token, `"`) {
			token = strings.Trim(token, `"`)
		} else if strings.Contains(token, `"`) || searchModifier.MatchString(token) {
			continue
		}
		if term := strings.TrimSpace(token); term != "" {
			terms = append(terms, regexp.QuoteMeta(term))
		}
	}
	if len(terms) == 0 {
		return nil
	}
	pattern, err := regexp.Compile("(?i)" + strings.Join(terms, "|"))
	if err != nil {
		return nil
	}
	pattern.Longest()
	return pattern
}
