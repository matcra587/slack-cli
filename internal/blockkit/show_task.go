package blockkit

import slackgo "github.com/slack-go/slack"

func newTask(content, title string) (Block, error) {
	rows, err := parseRecords(content, 0)
	if err != nil {
		return nil, err
	}
	task, err := readTask(rows[0], title, 1)
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func validateTask(b slackgo.TaskCardBlock) error { return validateTaskFields(b) }

func taskPlain(b slackgo.TaskCardBlock) string { return taskSummary(b) }
