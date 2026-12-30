package output

import (
	"strings"

	"github.com/matcra587/slack-cli/internal/blockkit"
	"github.com/matcra587/slack-cli/internal/cli/cliutil"
	"github.com/matcra587/slack-cli/internal/slackresponse"
	slackgo "github.com/slack-go/slack"
)

type Message struct {
	Metadata                *slackresponse.EventMetadata `json:"metadata,omitempty"`
	ClientMsgID             string                       `json:"client_msg_id,omitempty"`
	Type                    string                       `json:"type,omitempty"`
	Subtype                 *string                      `json:"subtype,omitempty"`
	User                    *string                      `json:"user,omitempty"`
	BotID                   *string                      `json:"bot_id,omitempty"`
	Text                    *string                      `json:"text,omitempty"`
	TS                      string                       `json:"ts,omitempty"`
	ThreadTS                *string                      `json:"thread_ts,omitempty"`
	Channel                 *string                      `json:"channel,omitempty"`
	SlackConversationFields                              // channel_name, channel_hr, channel_url
	Permalink               *string                      `json:"permalink,omitempty"`
	ReplyCount              *int                         `json:"reply_count,omitempty"`
	Replies                 []Message                    `json:"replies,omitempty"`
	RepliesPagination       *Pagination                  `json:"replies_pagination,omitempty"`
	Reactions               []ReactionSummary            `json:"reactions,omitempty"`
	Blocks                  *slackgo.Blocks              `json:"blocks,omitempty"`
	Attachments             []slackgo.Attachment         `json:"attachments,omitempty"`
	Files                   []slackgo.File               `json:"files,omitempty"`
	Edited                  *slackgo.Edited              `json:"edited,omitempty"`
}

type ReactionSummary struct {
	Name  string   `json:"name,omitempty"`
	Count int      `json:"count,omitempty"`
	Users []string `json:"users,omitempty"`
}

type Channel struct {
	ID         string  `json:"id,omitempty"`
	Name       string  `json:"name,omitempty"`
	HR         string  `json:"hr,omitempty"`
	URL        string  `json:"url,omitempty"`
	Type       string  `json:"type,omitempty"`
	IsMember   *bool   `json:"is_member,omitempty"`
	IsIM       *bool   `json:"is_im,omitempty"`
	User       *string `json:"user,omitempty"`
	Topic      *string `json:"topic,omitempty"`
	NumMembers *int    `json:"num_members,omitempty"`
	IsArchived *bool   `json:"is_archived,omitempty"`
}

type UserProfile struct {
	DisplayName      string `json:"display_name,omitempty"`
	RealName         string `json:"real_name,omitempty"`
	Title            string `json:"title,omitempty"`
	Pronouns         string `json:"pronouns,omitempty"`
	StatusEmoji      string `json:"status_emoji,omitempty"`
	StatusExpiration int    `json:"status_expiration,omitempty"`
}

type User struct {
	Profile    *UserProfile `json:"profile,omitempty"`
	ID         string       `json:"id,omitempty"`
	Name       string       `json:"name,omitempty"`
	Deleted    *bool        `json:"deleted,omitempty"`
	Timezone   *string      `json:"tz,omitempty"`
	Presence   *string      `json:"presence,omitempty"`
	StatusText *string      `json:"status_text,omitempty"`
}

type SearchMessage struct {
	Channel   SearchChannel `json:"channel"`
	User      string        `json:"user,omitempty"`
	Text      string        `json:"text,omitempty"`
	TS        string        `json:"ts,omitempty"`
	Permalink string        `json:"permalink,omitempty"`
	Snippet   string        `json:"snippet,omitempty"`
}

type SearchChannel struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	HR   string `json:"hr,omitempty"`
	URL  string `json:"url,omitempty"`
}

type ScheduledMessage struct {
	ID          string  `json:"id"`
	Channel     string  `json:"channel"`
	ChannelName string  `json:"channel_name,omitempty"`
	ChannelHR   string  `json:"channel_hr,omitempty"`
	ChannelURL  string  `json:"channel_url,omitempty"`
	ChannelType string  `json:"channel_type,omitempty"`
	ChannelUser *string `json:"channel_user,omitempty"`
	IsDM        *bool   `json:"is_dm,omitempty"`
	PostAt      int64   `json:"post_at"`
	PostAtISO   string  `json:"post_at_iso"`
	TextPreview string  `json:"text_preview,omitempty"`
}

// HealthNote preserves a Slack Status incident update.
type HealthNote struct {
	Body        string `json:"body"`
	DateCreated string `json:"date_created"`
}

type HealthIncident struct {
	ID          string       `json:"id,omitempty"`
	Title       string       `json:"title,omitempty"`
	Type        string       `json:"type,omitempty"`
	Status      string       `json:"status,omitempty"`
	URL         string       `json:"url,omitempty"`
	DateCreated string       `json:"date_created,omitempty"`
	DateUpdated string       `json:"date_updated,omitempty"`
	Services    []string     `json:"services,omitempty"`
	Notes       []HealthNote `json:"notes"`
	NoteCount   int          `json:"note_count"`
}

func MessageFromSlack(message slackgo.Message, fallbackChannel string) Message {
	out := Message{
		ClientMsgID: message.ClientMsgID,
		Type:        message.Type,
		TS:          message.Timestamp,
		Attachments: message.Attachments,
		Files:       message.Files,
		Edited:      message.Edited,
	}
	if message.SubType != "" {
		out.Subtype = new(message.SubType)
	}
	if message.User != "" {
		out.User = new(message.User)
	}
	if message.BotID != "" {
		out.BotID = new(message.BotID)
	}
	if message.Text != "" {
		out.Text = new(message.Text)
	}
	if message.ThreadTimestamp != "" {
		out.ThreadTS = new(message.ThreadTimestamp)
	}
	channel := cliutil.FirstNonEmpty(message.Channel, fallbackChannel)
	if channel != "" {
		out.Channel = new(channel)
	}
	if message.Permalink != "" {
		out.Permalink = new(message.Permalink)
	}
	if message.ReplyCount > 0 {
		out.ReplyCount = new(message.ReplyCount)
	}
	out.Reactions = ReactionsFromSlack(message.Reactions)
	if len(message.Blocks.BlockSet) > 0 {
		blocks := message.Blocks
		out.Blocks = &blocks
	}
	return out
}

func ReactionsFromSlack(reactions []slackgo.ItemReaction) []ReactionSummary {
	if len(reactions) == 0 {
		return nil
	}
	out := make([]ReactionSummary, 0, len(reactions))
	for _, reaction := range reactions {
		out = append(out, ReactionSummary{Name: reaction.Name, Count: reaction.Count, Users: reaction.Users})
	}
	return out
}

func ChannelFromSlack(channel slackgo.Channel) Channel {
	out := Channel{
		ID:         channel.ID,
		Name:       channel.Name,
		Type:       conversationType(channel),
		IsMember:   new(channel.IsMember),
		IsIM:       new(channel.IsIM),
		NumMembers: new(channel.NumMembers),
		IsArchived: new(channel.IsArchived),
	}
	if channel.User != "" {
		out.User = new(channel.User)
	}
	if channel.Topic.Value != "" {
		out.Topic = new(channel.Topic.Value)
	}
	return out
}

func conversationType(channel slackgo.Channel) string {
	if channel.IsIM {
		return "im"
	}
	if channel.IsMpIM {
		return "mpim"
	}
	if channel.IsPrivate {
		return "private_channel"
	}
	return "channel"
}

func UserFromSlack(user slackgo.User) User {
	out := User{
		ID:       user.ID,
		Name:     user.Name,
		Deleted:  new(user.Deleted),
		Timezone: new(user.TZ),
	}
	if user.Presence != "" {
		out.Presence = new(user.Presence)
	}
	if user.Profile.StatusText != "" {
		out.StatusText = new(user.Profile.StatusText)
	}
	return out
}

func SearchMessageFromSlack(message slackgo.SearchMessage) SearchMessage {
	text := message.Text
	if text == "" {
		text = textFromBlocks(message.Blocks)
	}
	return SearchMessage{
		Channel: SearchChannel{
			ID:   message.Channel.ID,
			Name: message.Channel.Name,
		},
		User:      message.User,
		Text:      text,
		TS:        message.Timestamp,
		Permalink: message.Permalink,
	}
}

func textFromBlocks(blocks slackgo.Blocks) string {
	var parts []string
	for _, block := range blocks.BlockSet {
		switch b := block.(type) {
		case *slackgo.SectionBlock:
			if b.Text != nil && b.Text.Text != "" {
				parts = append(parts, b.Text.Text)
			}
			for _, field := range b.Fields {
				if field != nil && field.Text != "" {
					parts = append(parts, field.Text)
				}
			}
		case *slackgo.MarkdownBlock:
			if b.Text != "" {
				parts = append(parts, b.Text)
			}
		case *slackgo.TableBlock:
			if text := strings.TrimSuffix(blockkit.RenderMarkdown([]blockkit.Block{b}), "\n"); text != "" {
				parts = append(parts, text)
			}
		case *slackgo.ImageBlock:
			if b.AltText != "" {
				parts = append(parts, b.AltText)
			}
		case *slackgo.CardBlock, *slackgo.DataTableBlock, *slackgo.DataVisualizationBlock, *slackgo.ContainerBlock, *slackgo.LayoutBlock, *slackgo.CarouselBlock, *slackgo.TaskCardBlock, *slackgo.PlanBlock:
			if text := blockkit.StaticBlockText(b); text != "" {
				parts = append(parts, text)
			}
		case *slackgo.HeaderBlock:
			if b.Text != nil && b.Text.Text != "" {
				parts = append(parts, b.Text.Text)
			}
		case *slackgo.ContextBlock:
			for _, el := range b.ContextElements.Elements {
				if t, ok := el.(*slackgo.TextBlockObject); ok && t.Text != "" {
					parts = append(parts, t.Text)
				} else if image, ok := el.(*slackgo.ImageBlockElement); ok && image.AltText != "" {
					parts = append(parts, image.AltText)
				}
			}
		case *slackgo.RichTextBlock:
			if text := blockkit.RichTextPlain(b); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// invalidNameMessage returns a context-tailored message for Slack's
// invalid_name code. The caller hint (e.g. "emoji", "channel", "user")
// drives the wording so the user knows which field Slack rejected.
func invalidNameMessage(subject string) string {
	switch subject {
	case "emoji":
		return "invalid_name: Slack does not recognize that emoji name"
	case "channel":
		return "invalid_name: channel name is malformed or already in use"
	case "user", "username":
		return "invalid_name: username is invalid"
	case "file":
		return "invalid_name: file name is invalid"
	case "":
		return "invalid_name: Slack rejected the value as not recognized"
	default:
		return "invalid_name: Slack rejected the " + subject + " as not recognized"
	}
}
