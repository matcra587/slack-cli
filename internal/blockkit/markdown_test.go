package blockkit_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matcra587/slack-cli/internal/blockkit"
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

func TestFromMarkdownPreservesUnsupportedBlockSourceFallback(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "list",
			input: "- alpha\n- beta\n",
			want:  "- alpha\n- beta",
		},
		{
			// Markdown blockquote — `>` is escaped to `&gt;` on the wire.
			// Verified live against Slack: the UI decodes `&gt;` before
			// mrkdwn parsing, so the blockquote still renders visually.
			// No user-visible regression.
			name:  "blockquote",
			input: "> quoted\n> source\n",
			want:  "&gt; quoted\n&gt; source",
		},
		{
			name:  "fenced code",
			input: "```sh\necho hello\n```\n",
			want:  "```sh\necho hello\n```",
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
