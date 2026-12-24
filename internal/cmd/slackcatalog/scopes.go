package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/matcra587/slack-cli/internal/slackcatalog"
)

func refreshScopes(ctx context.Context, client *http.Client, source, output string) error {
	raw, err := readIndex(ctx, client, source)
	if err != nil {
		return err
	}
	var names []string
	for line := range strings.Lines(string(raw)) {
		row, ok := strings.CutPrefix(line, "| [")
		if !ok {
			continue
		}
		name, link, ok := strings.Cut(row, "](https://docs.slack.dev/reference/scopes/")
		page := strings.ReplaceAll(name, ":", ".") + ".md) |"
		if !ok || !slackcatalog.ValidScopeName(name) || !strings.HasPrefix(link, page) {
			return errors.New("invalid Slack scope index row")
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return errors.New("no scopes found in the Slack scope index")
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != len(names) {
		return errors.New("duplicate Slack scope index entry")
	}
	path, err := stageFile(output, []byte(strings.Join(names, "\n")+"\n"), 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()
	return os.Rename(path, output)
}
