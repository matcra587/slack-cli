package blockkit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

func DisplayTypes() []string { return []string{"container", "layout", "carousel", "task", "plan"} }

// CheckDisplay checks flag combinations before waiting for input.
func CheckDisplay(kind, title string) error {
	if !slices.Contains(DisplayTypes(), kind) {
		return fmt.Errorf("--display must be one of %s", strings.Join(DisplayTypes(), ", "))
	}
	switch kind {
	case "container", "layout", "plan":
		if strings.TrimSpace(title) == "" {
			return fmt.Errorf("--display %s requires --title", kind)
		}
	case "carousel":
		if title != "" {
			return errors.New("--display carousel takes a title inside each card")
		}
	}
	return nil
}

func NewDisplay(content, title, kind string) (Block, error) {
	switch kind {
	case "container":
		return newContainer(content, title)
	case "layout":
		return newLayout(content, title)
	case "carousel":
		return newCarousel(content, title)
	case "task":
		return newTask(content, title)
	case "plan":
		return newPlan(content, title)
	}
	return nil, fmt.Errorf("--display must be one of %s", strings.Join(DisplayTypes(), ", "))
}
