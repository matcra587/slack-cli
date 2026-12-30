package search

import (
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	slackgo "github.com/slack-go/slack"
)

func searchResults(messages *slackgo.SearchMessages, files *slackgo.SearchFiles, page int, combined bool) (Data, int, bool) {
	if messages == nil || messages.Matches == nil {
		return Data{}, 0, false
	}
	pages, valid := searchPageBounds(messages.Pagination, messages.Paging, page, len(messages.Matches), combined)
	if !valid {
		return Data{}, 0, false
	}
	data := Data{Matches: cliSearchMessagesFromSlack(messages.Matches)}
	if !combined {
		return data, pages, true
	}
	if files == nil || files.Matches == nil {
		return Data{}, 0, false
	}
	filePages, valid := searchPageBounds(files.Pagination, files.Paging, page, len(files.Matches), true)
	if !valid {
		return Data{}, 0, false
	}
	if page > pages {
		data.Matches = data.Matches[:0]
	}
	matches := []clioutput.SearchFile{}
	if page <= filePages {
		for _, f := range files.Matches {
			matches = append(matches, clioutput.SearchFile{
				ID: f.ID, Name: f.Name, Title: f.Title, Filetype: f.Filetype, Size: f.Size,
			})
		}
	}
	data.Files = &matches
	return data, max(pages, filePages), true
}
