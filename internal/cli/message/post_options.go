package message

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	xfilepath "github.com/gechr/x/filepath"
	"github.com/matcra587/slack-cli/internal/cli/cliutil"
	clioutput "github.com/matcra587/slack-cli/internal/cli/output"
	"github.com/matcra587/slack-cli/internal/credentials"
	"github.com/matcra587/slack-cli/internal/slackresponse"
	slackgo "github.com/slack-go/slack"
	"github.com/spf13/cobra"
)

// Delivery describes the requested options without exposing metadata contents.
type Delivery struct {
	Metadata    bool  `json:"metadata,omitempty"`
	UnfurlLinks *bool `json:"unfurl_links,omitempty"`
	UnfurlMedia *bool `json:"unfurl_media,omitempty"`
	Broadcast   *bool `json:"broadcast,omitempty"`
}

func (d *Delivery) writePlain(c *clioutput.CommandContext) {
	if d == nil {
		return
	}
	event := c.ResultEventWithStyles("message.send")
	if d.Metadata {
		event.Bool("metadata", true)
	}
	clioutput.AddBoolField(event, "unfurl_links", d.UnfurlLinks)
	clioutput.AddBoolField(event, "unfurl_media", d.UnfurlMedia)
	clioutput.AddBoolField(event, "broadcast", d.Broadcast)
	event.Msg("Delivery options")
}

func RegisterPostFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("metadata-file", "M", "", "Read event metadata JSON from file or - for stdin (incompatible with --schedule)")
	cmd.Flags().BoolP("unfurl-links", "l", false, "Enable or disable link previews (omit to use Slack defaults)")
	cmd.Flags().BoolP("unfurl-media", "A", false, "Enable or disable media previews (omit to use Slack defaults)")
}

func ReadPostOptions(cmd *cobra.Command, stdin io.Reader, src Source, baseURL string) ([]slackgo.MsgOption, *Delivery, error) {
	var options []slackgo.MsgOption
	delivery := &Delivery{}
	flags := cmd.Flags()
	if flags.Changed("metadata-file") {
		if flags.Changed("schedule") {
			return nil, nil, errors.New("metadata-file cannot be combined with schedule")
		}
		path, _ := flags.GetString("metadata-file")
		metadata, err := readMetadata(stdin, path, src.File)
		if err != nil {
			return nil, nil, err
		}
		options = append(options, slackgo.MsgOptionMetadata(metadata))
		delivery.Metadata = true
	}
	if flags.Changed("unfurl-links") {
		links, _ := flags.GetBool("unfurl-links")
		delivery.UnfurlLinks = &links
		if links {
			options = append(options, slackgo.MsgOptionEnableLinkUnfurl())
		} else {
			options = append(options, slackgo.MsgOptionDisableLinkUnfurl())
		}
	}
	if flags.Changed("unfurl-media") {
		media, _ := flags.GetBool("unfurl-media")
		delivery.UnfurlMedia = &media
		if media {
			// The pinned SDK only exposes an option to disable media previews.
			endpoint, err := credentials.APIURL(baseURL)
			if err != nil {
				return nil, nil, err
			}
			method := "chat.postMessage"
			if flags.Changed("schedule") {
				method = "chat.scheduleMessage"
			}
			options = append(options, slackgo.UnsafeMsgOptionEndpoint(endpoint+method, func(form url.Values) { form.Set("unfurl_media", "true") }))
		} else {
			options = append(options, slackgo.MsgOptionDisableMediaUnfurl())
		}
	}
	if flags.Changed("broadcast") {
		broadcast, _ := flags.GetBool("broadcast")
		delivery.Broadcast = &broadcast
		if broadcast {
			options = append(options, slackgo.MsgOptionBroadcast())
		}
	}
	if *delivery == (Delivery{}) {
		delivery = nil
	}
	return options, delivery, nil
}

func readMetadata(stdin io.Reader, path, bodyFile string) (slackgo.SlackMetadata, error) {
	var metadata slackgo.SlackMetadata
	var raw []byte
	var err error
	switch {
	case strings.TrimSpace(path) == "":
		return metadata, errors.New("metadata-file must not be empty")
	case path == "-":
		if bodyFile == "-" {
			return metadata, errors.New("message and metadata cannot both use stdin")
		}
		if stdin == nil {
			return metadata, errors.New("stdin is unavailable")
		}
		raw, err = cliutil.ReadInput(stdin, maxMessageBytes, "metadata from stdin")
	default:
		raw, err = cliutil.ReadInputFile(xfilepath.Expand(path), maxMessageBytes, "metadata file")
	}
	if err != nil {
		return metadata, err
	}
	invalid := errors.New("metadata must be a JSON object with an event_type and an event_payload object")
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return metadata, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return metadata, invalid
	}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return metadata, invalid
		}
		switch key {
		case "event_type":
			if metadata.EventType != "" || decoder.Decode(&metadata.EventType) != nil {
				return metadata, invalid
			}
			if metadata.EventType == "" || strings.IndexFunc(metadata.EventType, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
			}) >= 0 {
				return metadata, errors.New("metadata event_type must contain only letters, digits, hyphens and underscores")
			}
		case "event_payload":
			if metadata.EventPayload != nil || decoder.Decode(&metadata.EventPayload) != nil || metadata.EventPayload == nil {
				return metadata, invalid
			}
		default:
			return metadata, invalid
		}
	}
	if metadata.EventType == "" || metadata.EventPayload == nil {
		return metadata, invalid
	}
	return metadata, nil
}

func Post(cmd *cobra.Command, client *slackgo.Client, channel string, options []slackgo.MsgOption, result *SendData) (string, string, slackgo.Message, error) {
	ctx := cmd.Context()
	if cmd.Flags().Changed("metadata-file") {
		var warnings *[]string
		ctx, warnings = slackresponse.WithMetadataWarning(ctx)
		defer func() {
			result.Warnings = *warnings
		}()
	}
	return client.PostMessageWithResponseContext(ctx, channel, options...)
}
