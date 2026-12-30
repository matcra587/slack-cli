package blockkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	slackgo "github.com/slack-go/slack"
)

type planBlock struct{ slackgo.PlanBlock }

// Slack omits type on nested tasks, but the SDK always serializes it.
func (b planBlock) MarshalJSON() ([]byte, error) {
	type nestedTask struct {
		slackgo.TaskCardBlock
		Type slackgo.MessageBlockType `json:"type,omitempty"`
	}
	tasks := make([]nestedTask, len(b.Tasks))
	for i, task := range b.Tasks {
		tasks[i].TaskCardBlock = task
	}
	return json.Marshal(struct {
		slackgo.PlanBlock
		Tasks []nestedTask `json:"tasks"`
	}{b.PlanBlock, tasks})
}

func newPlan(content, title string) (Block, error) {
	rows, err := parseRecords(content, 50)
	if err != nil {
		return nil, err
	}
	plan := slackgo.NewPlanBlock(title)
	for i, row := range rows {
		task, err := readTask(row, "", i+1)
		if err != nil {
			return nil, fmt.Errorf("task %d: %w", i+1, err)
		}
		task.Type = ""
		plan.Tasks = append(plan.Tasks, task)
	}
	if err := validatePlan(*plan); err != nil {
		return nil, err
	}
	return &planBlock{*plan}, nil
}

func validatePlan(b slackgo.PlanBlock) error {
	if strings.TrimSpace(b.Title) == "" {
		return errors.New("plan requires a title")
	}
	if len(b.Tasks) == 0 || len(b.Tasks) > 50 {
		return errors.New("plan requires 1 to 50 tasks")
	}
	ids := make(map[string]bool, len(b.Tasks))
	for i, task := range b.Tasks {
		if task.Type != "" {
			return fmt.Errorf("plan task %d must omit type", i+1)
		}
		if err := validateTaskFields(task); err != nil {
			return fmt.Errorf("task %d: %w", i+1, err)
		}
		if ids[task.TaskID] {
			return fmt.Errorf("plan task %d has a duplicate ID", i+1)
		}
		ids[task.TaskID] = true
	}
	return nil
}

func planPlain(b slackgo.PlanBlock) string {
	lines := []string{b.Title}
	for _, task := range b.Tasks {
		lines = append(lines, taskSummary(task))
	}
	return strings.Join(lines, "\n")
}
