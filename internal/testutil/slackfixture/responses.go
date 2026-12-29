// Package slackfixture contains synthetic replacements for the Slack fields
// checked by TestLiveResponseContracts and replayed by offline tests.
package slackfixture

const (
	Auth    = `{"ok":true,"team_id":"T123","user_id":"U123","user":"reviewer"}`
	Channel = `{"ok":true,"channel":{"id":"C123","name":"review","is_private":false,"is_member":true,"is_archived":false}}`
	User    = `{"ok":true,"user":{"id":"U123","name":"reviewer","deleted":false}}`

	message        = `"type":"message","user":"U123","ts":"1746284582.000001","text":"Release review"`
	History        = `{"ok":true,"messages":[{` + message + `}],"has_more":false}`
	HistoryEmpty   = `{"ok":true,"messages":[],"has_more":false}`
	reaction       = `{"ok":true,"type":"message","channel":"C123","message":{` + message
	ReactionsEmpty = reaction + `}}`
	ReactionsEyes  = reaction + `,"reactions":[{"name":"eyes","count":1,"users":["U123"]}]}}`

	Acknowledged    = `{"ok":true}`
	PostMessage     = `{"ok":true,"channel":"C123","ts":"1746284582.000001","message":{` + message + `}}`
	UpdateMessage   = `{"ok":true,"channel":"C123","ts":"1746284582.000001","text":"Release review approved","message":{"type":"message","user":"U123","text":"Release review approved"}}`
	DeleteMessage   = `{"ok":true,"channel":"C123","ts":"1746284582.000001"}`
	ScheduleMessage = `{"ok":true,"channel":"C123","scheduled_message_id":"Q123","post_at":1780000000,"message":{"type":"message","user":"U123","text":"Queued review"}}`

	MessageMissing = `{"ok":false,"error":"message_not_found"}`
	ThreadMissing  = `{"ok":false,"error":"thread_not_found"}`
)
