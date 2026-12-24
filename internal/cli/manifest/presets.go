package manifest

import (
	"errors"
	"slices"
	"strings"
)

type templatePreset struct {
	Name        string
	Description string
	Scopes      []string
}

var presets = buildPresets()

func buildPresets() []templatePreset {
	public := []string{"channels:history", "channels:read"}
	private := []string{"groups:history", "groups:read"}
	dmRead := []string{"im:history", "im:read", "mpim:history", "mpim:read"}
	dmOpen := []string{"im:write", "mpim:write"}
	post := []string{"chat:write"}
	reactions := []string{"reactions:read", "reactions:write"}
	upload := []string{"files:write"}
	search := []string{"search:read"}
	status := []string{"users.profile:write"}
	dnd := []string{"dnd:read", "dnd:write"}
	pins := []string{"pins:read", "pins:write"}
	bookmarks := []string{"bookmarks:read", "bookmarks:write"}

	channels := slices.Concat(public, private, post, reactions, []string{"users:read"})
	readonly := slices.Concat(public, private, dmRead, []string{"reactions:read", "users:read"})
	dms := slices.Concat(dmRead, dmOpen)
	messaging := slices.Concat(channels, dms, []string{"users:read.email"})
	organize := slices.Concat(bookmarks, dnd, pins)
	return []templatePreset{
		{"readonly", "Read channels, DMs, reactions and users.", readonly},
		{"messaging", "Default. Read and send messages including DMs, resolve emails and manage reactions.", messaging},
		{"files", "Messaging plus file uploads.", slices.Concat(messaging, upload)},
		{"search", "Readonly plus workspace search.", slices.Concat(readonly, search)},
		{"organize", "Manage DND, pins and bookmarks.", organize},
		{"full", "All task permissions.", slices.Concat(messaging, organize, upload, search, status)},

		{"public-reader", "List public channels and read their history.", public},
		{"notifications", "Look up public channels and post messages.", []string{"channels:read", "chat:write"}},
		{"channels", "Read public and private channels, post, manage reactions and look up users.", channels},
		{"assistant", "Channels plus workspace search.", slices.Concat(channels, search)},

		{"post", "Post, edit and delete messages by conversation ID.", post},
		{"dm-send", "Open and send DMs by user ID.", slices.Concat(post, dmOpen)},
		{"dms", "List, read and open direct and group DMs. Add post to send.", dms},
		{"reactions", "Read, add and remove reactions.", reactions},
		{"upload", "Upload files.", upload},
		{"search-only", "Search workspace messages.", search},
		{"status", "Set and clear your profile status.", status},
		{"dnd", "Read and manage notification pauses.", dnd},
		{"pins", "List, add and remove pins.", pins},
		{"bookmarks", "List, add, edit and remove bookmarks.", bookmarks},
	}
}

// PresetNames lists the available scope presets in help order.
func PresetNames() []string {
	names := make([]string, len(presets))
	for i, preset := range presets {
		names[i] = preset.Name
	}
	return names
}

// PresetScopes combines selected presets, then subtracts all exclusions.
func PresetScopes(selection string) ([]string, error) {
	if strings.TrimSpace(selection) == "" {
		selection = DefaultPreset
	}
	var included, excluded []string
	for item := range strings.SplitSeq(selection, ",") {
		name, subtract := strings.CutPrefix(strings.TrimSpace(item), "-")
		i := slices.IndexFunc(presets, func(p templatePreset) bool {
			return strings.EqualFold(p.Name, name)
		})
		if i < 0 {
			return nil, errors.New("invalid scope preset, see slick manifest template --help")
		}
		if subtract {
			excluded = append(excluded, presets[i].Scopes...)
		} else {
			included = append(included, presets[i].Scopes...)
		}
	}
	included = slices.DeleteFunc(included, func(scope string) bool {
		return slices.Contains(excluded, scope)
	})
	if len(included) == 0 {
		return nil, errors.New("scope presets must select at least one permission")
	}
	return normalizeScopes(included), nil
}
