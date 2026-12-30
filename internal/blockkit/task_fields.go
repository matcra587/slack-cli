package blockkit

import (
	"errors"
	"fmt"
	"strings"

	slackgo "github.com/slack-go/slack"
)

func readTask(row dataRecord, title string, index int) (slackgo.TaskCardBlock, error) {
	task := slackgo.NewTaskCardBlock(fmt.Sprintf("task_%d", index), title)
	for _, key := range row.keys {
		value, ok := row.fields[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return *task, errors.New("task fields must be nonblank strings")
		}
		switch key {
		case "id":
			task.TaskID = value
		case "title":
			if title != "" {
				return *task, errors.New("supply the task title either in JSON or with --title")
			}
			task.Title = value
		case "status":
			task.Status = slackgo.TaskCardStatus(value)
		case "details":
			task.Details = taskText(value)
		case "output":
			task.Output = taskText(value)
		default:
			return *task, errors.New("task fields must be id, title, status, details or output")
		}
	}
	return *task, validateTaskFields(*task)
}

func taskText(value string) *RichTextBlock {
	return slackgo.NewRichTextBlock("", slackgo.NewRichTextSection(slackgo.NewRichTextSectionTextElement(value, nil)))
}

func validateTaskFields(task slackgo.TaskCardBlock) error {
	if strings.TrimSpace(task.TaskID) == "" || strings.TrimSpace(task.Title) == "" {
		return errors.New("task requires an ID and title")
	}
	switch task.Status {
	case slackgo.TaskCardStatusInProgress, slackgo.TaskCardStatusComplete, slackgo.TaskCardStatusError:
	default:
		return errors.New("task status must be in_progress, complete or error")
	}
	if task.HideTitle || len(task.Sources) > 0 {
		return errors.New("task requires a visible title and supports no sources")
	}
	for _, block := range []*RichTextBlock{task.Details, task.Output} {
		if block == nil {
			continue
		}
		if block.Type != slackgo.MBTRichText || len(block.Elements) != 1 {
			return errors.New("task details and output require a single rich text section")
		}
		section, ok := elementValue(block.Elements[0]).(RichTextSection)
		if !ok || section.Type != slackgo.RTESection || len(section.Elements) != 1 {
			return errors.New("task details and output require one text element")
		}
		text, ok := elementValue(section.Elements[0]).(RichTextSectionTextElement)
		if !ok || text.Type != slackgo.RTSEText || text.Style != nil || strings.TrimSpace(text.Text) == "" {
			return errors.New("task details and output require nonblank literal text")
		}
	}
	return nil
}

func taskSummary(task slackgo.TaskCardBlock) string {
	lines := []string{fmt.Sprintf("[%s] %s", task.Status, task.Title)}
	for _, block := range []*RichTextBlock{task.Details, task.Output} {
		if block != nil {
			lines = append(lines, RichTextPlain(block))
		}
	}
	return strings.Join(lines, "\n")
}
