package blockkit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/blockkit"
	slackgo "github.com/slack-go/slack"
)

func TestFromMarkdownConvertsParagraphToSection(t *testing.T) {
	blocks, err := blockkit.FromMarkdown("Deploy *complete*")
	if err != nil {
		t.Fatalf("FromMarkdown returned error: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("block count = %d, want 1", len(blocks))
	}
	section, ok := blocks[0].(*blockkit.SectionBlock)
	if !ok {
		t.Fatalf("block type = %T, want SectionBlock", blocks[0])
	}
	if section.Text == nil {
		t.Fatal("section text is nil")
	}
	if section.Text.Text != "Deploy *complete*" {
		t.Fatalf("section text = %q, want Slack mrkdwn text", section.Text.Text)
	}
}

func TestFromMarkdownPreservesInlineSlackMrkdwn(t *testing.T) {
	blocks, err := blockkit.FromMarkdown("markdown: *bold* _italic_ `code`")
	if err != nil {
		t.Fatalf("FromMarkdown returned error: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("block count = %d, want 1", len(blocks))
	}
	section, ok := blocks[0].(*blockkit.SectionBlock)
	if !ok {
		t.Fatalf("block type = %T, want SectionBlock", blocks[0])
	}
	if section.Text == nil {
		t.Fatal("section text is nil")
	}
	if section.Text.Text != "markdown: *bold* _italic_ `code`" {
		t.Fatalf("section text = %q, want inline Slack mrkdwn preserved", section.Text.Text)
	}
}

func TestFromMarkdownPreservesParagraphLineBreaks(t *testing.T) {
	blocks, err := blockkit.FromMarkdown("first line\nsecond line\n")
	if err != nil {
		t.Fatalf("FromMarkdown returned error: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("block count = %d, want 1", len(blocks))
	}
	section, ok := blocks[0].(*blockkit.SectionBlock)
	if !ok {
		t.Fatalf("block type = %T, want SectionBlock", blocks[0])
	}
	if section.Text == nil {
		t.Fatal("section text is nil")
	}
	if section.Text.Text != "first line\nsecond line" {
		t.Fatalf("section text = %q, want paragraph newline preserved", section.Text.Text)
	}
}

func TestFromMarkdownConvertsFencedCode(t *testing.T) {
	input := "Before\n\n```go\ttitle=demo\n\n\tif x < y && z > 0 {  \n\t\t// <!channel>\n\t}\n\n```\n~~~\r\n  echo hi  \r\n~~~\r\nAfter"
	blocks, err := blockkit.FromMarkdown(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 4 {
		t.Fatalf("block count = %d, want 4", len(blocks))
	}
	for i, want := range []struct{ language, text string }{
		{"go", "\n\tif x < y && z > 0 {  \n\t\t// <!channel>\n\t}\n"},
		{"", "  echo hi  "},
	} {
		block, ok := blocks[i+1].(*blockkit.RichTextBlock)
		if !ok || block.Type != slackgo.MBTRichText || len(block.Elements) != 1 {
			t.Fatalf("block %d = %#v, want one rich text element", i+1, blocks[i+1])
		}
		pre, ok := block.Elements[0].(*slackgo.RichTextPreformatted)
		if !ok || pre.Type != slackgo.RTEPreformatted || pre.Language != want.language || len(pre.Elements) != 1 {
			t.Fatalf("element = %#v, want preformatted %q", block.Elements[0], want.language)
		}
		code, ok := pre.Elements[0].(*slackgo.RichTextSectionTextElement)
		if !ok || code.Text != want.text {
			t.Errorf("code = %#v, want %q", pre.Elements[0], want.text)
		}
	}
}

func TestFromMarkdownPreservesEmptyFenceOnly(t *testing.T) {
	input := "```go\n```"
	blocks, err := blockkit.FromMarkdown(input)
	if err != nil || len(blocks) != 1 {
		t.Fatalf("blocks = %v, err = %v", blocks, err)
	}
	section, ok := blocks[0].(*blockkit.SectionBlock)
	if !ok || section.Text.Text != input {
		t.Fatalf("block = %#v, want original fence", blocks[0])
	}
}

func TestFromMarkdownSkipsEmptyFences(t *testing.T) {
	blocks, err := blockkit.FromMarkdown("```go\n```\n~~~\n \t\n~~~\nAfter")
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 {
		t.Fatalf("block count = %d, want 1", len(blocks))
	}
}

func TestFromMarkdownNativeBlocks(t *testing.T) {
	blocks, err := blockkit.FromMarkdown("# **Release** & notes\n\n---\n\n3. **First**\n   - [x] `<@U123>`\n4. Next\n\n> _Before_\n> [after](https://example.test) :wave: <!here>\n\n![Graph](https://example.test/chart.png)")
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(blocks)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"type":"header"`, `"text":"Release \u0026 notes"`, `"type":"divider"`,
		`"style":"ordered","indent":0,"border":0,"offset":2`,
		`"style":"bullet","indent":1`, `"style":"ordered","indent":0,"border":0,"offset":3`,
		`"text":"First","style":{"bold":true}`, `"text":"[x] "`, `"style":{"code":true}`,
		`"type":"rich_text_quote"`, `"style":{"italic":true}`,
		`"url":"https://example.test"`, `"name":"wave"`, `"text":" \u003c!here\u003e"`,
		`"type":"image"`, `"alt_text":"Graph"`,
	} {
		if !strings.Contains(string(wire), want) {
			t.Errorf("missing %s in %s", want, wire)
		}
	}
}

func TestFromMarkdownRichInlineLiterals(t *testing.T) {
	const input = "> *bold* and ~~old~~ at 12:34:56 `&amp; :wave: <@U123>`\n> [bad](file:///x) \\:wave: <!channel>"
	blocks, err := blockkit.FromMarkdown(input)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(blocks)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`"type":"emoji"`, `"type":"link"`, `"type":"broadcast"`, `"type":"user"`} {
		if strings.Contains(string(wire), forbidden) {
			t.Errorf("unexpected %s in %s", forbidden, wire)
		}
	}
	for _, want := range []string{`"style":{"bold":true}`, `"style":{"strike":true}`, `"style":{"code":true}`} {
		if !strings.Contains(string(wire), want) {
			t.Errorf("missing %s in %s", want, wire)
		}
	}
	quote := blocks[0].(*blockkit.RichTextBlock).Elements[0].(*slackgo.RichTextQuote)
	var text strings.Builder
	for _, element := range quote.Elements {
		text.WriteString(element.(*slackgo.RichTextSectionTextElement).Text)
	}
	if got, want := text.String(), "bold and old at 12:34:56 &amp; :wave: <@U123>\n[bad](file:///x) :wave: <!channel>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFromMarkdownLongNativeFallbacks(t *testing.T) {
	for _, input := range []string{"# " + strings.Repeat("x", 3001), "![a](https://example.test/" + strings.Repeat("x", 3000) + ")"} {
		blocks, err := blockkit.FromMarkdown(input)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(blockkit.RenderPlain(blocks)); got != strings.TrimPrefix(input, "# ") {
			t.Errorf("lost long fallback text")
		}
	}
}

func TestFromMarkdownResumesNestedLists(t *testing.T) {
	blocks, err := blockkit.FromMarkdown("- first\n\n  7. one\n     - nested\n  8. two\n- second")
	if err != nil {
		t.Fatal(err)
	}
	lists := blocks[0].(*blockkit.RichTextBlock).Elements
	want := [][2]int{{0, 0}, {1, 6}, {2, 0}, {1, 7}, {0, 0}}
	if len(lists) != len(want) {
		t.Fatalf("lists = %#v", lists)
	}
	for i, element := range lists {
		list := element.(*slackgo.RichTextList)
		if got := ([2]int{list.Indent, list.Offset}); got != want[i] {
			t.Errorf("list %d indent and offset = %v, want %v", i, got, want[i])
		}
	}
}

func TestFromMarkdownNativeFallbacks(t *testing.T) {
	for _, input := range []string{
		"# " + strings.Repeat("x", 151), "![a](http://example.test/a)", "![](https://example.test/a)",
		"![a](https://localhost/a)", "![a](https://user@example.test/a)", "See ![a](https://example.test/a)",
		"> > nested", "- > nested", "0. zero",
		"![a](https://127.0.0.1/x)", "![a](https://host.internal/x)", "![a](https://host.localhost/x)",
		"![a](https://example.test:999/x)",
		"![" + strings.Repeat("a", 2001) + "](https://example.test/x)",
	} {
		blocks, err := blockkit.FromMarkdown(input)
		if err != nil || len(blocks) != 1 || blocks[0].BlockType() != slackgo.MBTSection {
			t.Errorf("%q: got %#v, %v", input, blocks, err)
		}
	}
}

func TestFromMarkdownPreservesUnsupportedBlockSourceFallback(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "quote with nested list",
			input: "> - alpha\n> - beta",
			want:  "&gt; - alpha\n&gt; - beta",
		},
		{
			// Raw HTML in user input — angle brackets are escaped, so Slack
			// renders the entities as literal `<` / `>`. Slack never
			// rendered HTML anyway, so end-user effect is identical.
			name:  "raw html",
			input: "<details>\n<summary>Deploy</summary>\n</details>\n",
			want:  "&lt;details&gt;\n&lt;summary&gt;Deploy&lt;/summary&gt;\n&lt;/details&gt;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks, err := blockkit.FromMarkdown(tt.input)
			if err != nil {
				t.Fatalf("FromMarkdown returned error: %v", err)
			}
			if len(blocks) != 1 {
				t.Fatalf("block count = %d, want 1", len(blocks))
			}
			section, ok := blocks[0].(*blockkit.SectionBlock)
			if !ok {
				t.Fatalf("block type = %T, want SectionBlock", blocks[0])
			}
			if section.Text == nil {
				t.Fatal("section text is nil")
			}
			if got := strings.TrimSpace(section.Text.Text); got != tt.want {
				t.Fatalf("section text = %q, want source-preserving fallback %q", got, tt.want)
			}
		})
	}
}

// TestFromMarkdownEscapesSlackMentionSentinels guards the canonical Slack
// mrkdwn escape applied to user-supplied content. Without escaping, a CI
// log piped through `slick message send` could contain `<!channel>`,
// `<@U999>`, `<#C123>`, or a phishing `<https://evil.com|trusted.com>` and
// Slack would auto-parse them. With slackutilsx.EscapeMessage in place,
// `<` and `>` become `&lt;` and `&gt;`, killing the sentinel.
func TestFromMarkdownEscapesSlackMentionSentinels(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"channel ping", "Look at <!channel>", "Look at &lt;!channel&gt;"},
		{"here ping", "Heads up <!here>", "Heads up &lt;!here&gt;"},
		{"everyone ping", "Hi <!everyone>", "Hi &lt;!everyone&gt;"},
		{"user mention", "FYI <@U999HUMAN>", "FYI &lt;@U999HUMAN&gt;"},
		{"channel ref", "See <#C123>", "See &lt;#C123&gt;"},
		{"subteam", "Ping <!subteam^S123>", "Ping &lt;!subteam^S123&gt;"},
		{"phishing link", "Click <https://evil.com|trusted.com>", "Click &lt;https://evil.com|trusted.com&gt;"},
		{"ampersand", "A & B", "A &amp; B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks, err := blockkit.FromMarkdown(tt.input)
			if err != nil {
				t.Fatalf("FromMarkdown returned error: %v", err)
			}
			if len(blocks) != 1 {
				t.Fatalf("block count = %d, want 1", len(blocks))
			}
			section, ok := blocks[0].(*blockkit.SectionBlock)
			if !ok {
				t.Fatalf("block type = %T, want SectionBlock", blocks[0])
			}
			if got := strings.TrimSpace(section.Text.Text); got != tt.want {
				t.Fatalf("section text = %q, want %q (escape sentinel)", got, tt.want)
			}
		})
	}
}

func TestFromMarkdownConvertsTableToSlackTableBlock(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "blockkit", "markdown_table.md"))
	if err != nil {
		t.Fatalf("ReadFile returned error: %v", err)
	}

	blocks, err := blockkit.FromMarkdown(string(raw))
	if err != nil {
		t.Fatalf("FromMarkdown returned error: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("block count = %d, want 1", len(blocks))
	}

	table, ok := blocks[0].(blockkit.TableBlock)
	if !ok {
		t.Fatalf("block type = %T, want TableBlock", blocks[0])
	}
	if len(table.Rows) != 3 {
		t.Fatalf("table rows = %d, want header plus two body rows", len(table.Rows))
	}
	if blockkit.RenderPlain([]blockkit.Block{table}) != "Service\tStatus\nAPI\tOK\nWorker\tDegraded\n" {
		t.Fatalf("unexpected table cells: %#v", table.Rows)
	}
}

func TestMarkdownPreservesTableContentAndAdjacentBlocks(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"table", "|Code|Link|\n|---|---|\n|`abc_123`|<https://example.test>|\n|[docs](https://example.test/docs)|[bad](file:///tmp/a)|\n\nAfter", "Code\tLink\nabc_123\thttps://example.test\ndocs\t[bad](file:///tmp/a)\nAfter\n"},
		{"indented", "    foo\nAfter", "foo\nAfter\n"},
		{"fences", "```go\nfoo\n```\n```\nbar\n```\nAfter", "```go\nfoo\n```\n```\nbar\n```\nAfter\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			blocks, err := blockkit.FromMarkdown(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if got := blockkit.RenderMarkdown(blocks); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.name == "table" {
				wire, err := json.Marshal(blocks)
				if err != nil || !strings.Contains(string(wire), `"url":"https://example.test/docs"`) || strings.Contains(string(wire), `"url":"file:`) {
					t.Fatalf("table links: %s, %v", wire, err)
				}
			}
		})
	}
}
