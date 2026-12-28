package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strconv"

	publicapi "github.com/matcra587/slack-cli/api"
	"github.com/matcra587/slack-cli/internal/slackcatalog"
	"github.com/spf13/cobra"
)

func callPages(cmd *cobra.Command, client *publicapi.Client, method slackcatalog.Method, parameters map[string]any, opts *callOptions, report func(int)) (CallData, error) {
	data := CallData{Method: method.Name}
	params := maps.Clone(parameters)
	if !opts.paginate {
		err := client.CallWithContext(cmd.Context(), method.Name, params, &data.Response)
		return data, err
	}
	complete := false
	data.Complete = &complete
	data.Pages = []json.RawMessage{}
	seen := map[string]bool{}
	if method.Pagination == "cursor" {
		if _, exists := params["cursor"]; !exists && method.CursorInitial != "" {
			params["cursor"] = method.CursorInitial
		}
	}
	remaining := 64 << 20
	for pageIndex := range opts.maxPages {
		report(pageIndex + 1)
		cursor, _ := params["cursor"].(string)
		if cursor != "" {
			seen[cursor] = true
		}
		var response json.RawMessage
		if err := client.CallWithContext(cmd.Context(), method.Name, params, &response); err != nil {
			return data, err
		}
		if len(response) > remaining {
			return data, &publicapi.Error{Method: method.Name, Code: "response_too_large"}
		}
		remaining -= len(response)
		data.Pages = append(data.Pages, response)
		data.CompletedPages++
		var object map[string]any
		if err := json.Unmarshal(response, &object); err != nil {
			return data, errors.New("invalid pagination response")
		}
		if method.Pagination == "cursor" {
			next, err := nextCursor(object)
			if err != nil {
				return data, err
			}
			data.NextCursor = next
			if next == "" {
				complete = true
				return data, nil
			}
			if seen[next] {
				return data, errors.New("slack repeated a pagination cursor")
			}
			params["cursor"] = next
		} else {
			expected := 1
			if value, exists := params["page"]; exists {
				expected, _ = strconv.Atoi(fmt.Sprint(value))
			}
			page, pages, ok := pageBounds(method.Name, object, expected)
			if !ok {
				return data, errors.New("missing documented pagination metadata")
			}
			if page >= pages {
				data.NextPage = 0
				complete = true
				return data, nil
			}
			next := page + 1
			key := strconv.Itoa(next)
			if seen[key] {
				return data, errors.New("slack repeated a pagination page")
			}
			seen[key] = true
			data.NextPage = next
			params["page"] = next
		}
	}
	return data, nil
}

type cursorState struct {
	next        string
	found, more bool
}

func (c *cursorState) read(metadata map[string]any) error {
	if value, exists := metadata["has_more"]; exists {
		more, ok := value.(bool)
		if !ok {
			return errors.New("malformed pagination has_more flag")
		}
		c.more = c.more || more
	}
	if value, exists := metadata["next_cursor"]; exists {
		text, ok := value.(string)
		if (!ok && value != nil) || (c.found && c.next != text) {
			return errors.New("malformed or conflicting pagination cursors")
		}
		c.next, c.found = text, true
	}
	return nil
}

func nextCursor(object map[string]any) (string, error) {
	var cursor cursorState
	messages, _ := object["messages"].(map[string]any)
	files, _ := object["files"].(map[string]any)
	for _, resource := range []map[string]any{object, messages, files} {
		if resource == nil {
			continue
		}
		page, pages, valid := collectionBounds(resource)
		if !valid {
			return "", errors.New("malformed or conflicting pagination bounds")
		}
		cursor.more = cursor.more || page < pages
		if err := cursor.read(resource); err != nil {
			return "", err
		}
		for _, key := range []string{"response_metadata", "pagination", "paging"} {
			value, exists := resource[key]
			if !exists {
				continue
			}
			metadata, ok := value.(map[string]any)
			if !ok {
				return "", errors.New("malformed pagination metadata")
			}
			if err := cursor.read(metadata); err != nil {
				return "", err
			}
		}
	}
	if cursor.next == "" && cursor.more {
		return "", errors.New("pagination response has more results but no next cursor")
	}
	return cursor.next, nil
}

func pageBounds(method string, object map[string]any, expected int) (int, int, bool) {
	if method != "search.all" {
		if method == "search.files" {
			object, _ = object["files"].(map[string]any)
		}
		page, pages, ok := collectionBounds(object)
		return page, pages, ok && page > 0 && page == expected
	}

	// Slack may keep an exhausted collection at its last page while the
	// other collection continues to advance.
	var maxPages int
	for _, name := range []string{"messages", "files"} {
		resource, _ := object[name].(map[string]any)
		page, pages, ok := collectionBounds(resource)
		if !ok || page != min(expected, max(1, pages)) {
			return 0, 0, false
		}
		maxPages = max(maxPages, pages)
	}
	return expected, maxPages, expected > 0 && expected <= max(1, maxPages)
}

// Cursor-only replies have no page bounds. When Slack supplies both
// pagination formats they must describe the same page of the same collection.
func collectionBounds(object map[string]any) (int, int, bool) {
	var page, pages int
	for _, key := range []string{"paging", "pagination"} {
		value, exists := object[key]
		if !exists {
			continue
		}
		paging, ok := value.(map[string]any)
		if !ok {
			return 0, 0, false
		}
		_, hasPage := paging["page"]
		_, hasPages := paging["pages"]
		_, hasCount := paging["page_count"]
		if key == "pagination" && !hasPage && !hasPages && !hasCount {
			continue
		}
		current, validPage := nonnegativeInteger(paging["page"])
		total, validTotal := pageCount(paging)
		if !validPage || !validTotal || current < 1 || current > max(total, 1) {
			return 0, 0, false
		}
		if page != 0 && (page != current || pages != total) {
			return 0, 0, false
		}
		page, pages = current, total
	}
	return page, pages, true
}

func pageCount(paging map[string]any) (int, bool) {
	if pages, exists := paging["pages"]; exists {
		total, valid := nonnegativeInteger(pages)
		if count, exists := paging["page_count"]; exists {
			other, ok := nonnegativeInteger(count)
			valid = valid && ok && total == other
		}
		return total, valid
	}
	if count, exists := paging["page_count"]; exists {
		return nonnegativeInteger(count)
	}
	count, validCount := nonnegativeInteger(paging["count"])
	total, validTotal := nonnegativeInteger(paging["total"])
	if !validCount || !validTotal || count == 0 {
		return 0, false
	}
	pages := total / count
	if total%count != 0 {
		pages++
	}
	return pages, true
}

func nonnegativeInteger(value any) (int, bool) {
	number, ok := value.(float64)
	// JSON numbers above 2^53 cannot describe exact integer bounds. The
	// architecture's int bound is checked separately before conversion.
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 1<<53 || number >= float64(math.MaxInt) || math.Trunc(number) != number {
		return 0, false
	}
	return int(number), true
}
