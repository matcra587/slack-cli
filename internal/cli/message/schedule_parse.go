package message

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

var (
	ErrScheduleInPast        = errors.New("schedule time must be in the future")
	ErrScheduleBeyond120Days = errors.New("schedule time must be within 120 days")
	ErrScheduleUnparseable   = errors.New("schedule time must be RFC3339, Go duration, or Unix seconds")
)

const maxScheduleAhead = 120 * 24 * time.Hour

func parseScheduleWhen(input string, now time.Time) (time.Time, error) {
	value := strings.TrimSpace(input)
	if value == "" {
		return time.Time{}, ErrScheduleUnparseable
	}

	postAt, err := parseScheduleValue(value, now)
	if err != nil {
		return time.Time{}, err
	}
	// Slack receives integer Unix seconds; validate the same instant we send.
	postAt = postAt.Truncate(time.Second)
	if !postAt.After(now) {
		return time.Time{}, ErrScheduleInPast
	}
	if postAt.After(now.Add(maxScheduleAhead)) {
		return time.Time{}, ErrScheduleBeyond120Days
	}
	return postAt, nil
}

func parseScheduleValue(value string, now time.Time) (time.Time, error) {
	if parsed, err := parseScheduleInstant(value); err == nil {
		return parsed, nil
	}
	if duration, err := time.ParseDuration(value); err == nil {
		return now.Add(duration), nil
	}
	return time.Time{}, ErrScheduleUnparseable
}

func parseScheduleInstant(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	if unix, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.Unix(unix, 0).UTC(), nil
	}
	return time.Time{}, ErrScheduleUnparseable
}

// Compare the whole seconds Slack receives, including for fractional RFC3339 inputs.
func scheduledListBounds(since, until string) (string, string, error) {
	var oldest, latest time.Time
	var err error
	if since != "" {
		oldest, err = parseScheduleInstant(strings.TrimSpace(since))
		if err != nil {
			return "", "", errors.New("--since must be RFC3339 with a zone or Unix seconds")
		}
		since = strconv.FormatInt(oldest.Unix(), 10)
	}
	if until != "" {
		latest, err = parseScheduleInstant(strings.TrimSpace(until))
		if err != nil {
			return "", "", errors.New("--until must be RFC3339 with a zone or Unix seconds")
		}
		until = strconv.FormatInt(latest.Unix(), 10)
	}
	if since != "" && until != "" && oldest.Unix() >= latest.Unix() {
		return "", "", errors.New("--since must be earlier than --until in whole Unix seconds")
	}
	return since, until, nil
}
