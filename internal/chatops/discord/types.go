// Package discord connects the ledger to Discord through an HTTP
// Interactions endpoint: Discord POSTs each slash command, button click,
// autocomplete keystroke and form submit to /webhooks/discord, and the
// response body is the reply. No always-on bot connection is needed.
//
// Discord API reference: https://discord.com/developers/docs/interactions/receiving-and-responding
package discord

import "encoding/json"

// Interaction types Discord sends.
const (
	typePing         = 1
	typeCommand      = 2
	typeComponent    = 3
	typeAutocomplete = 4
	typeModalSubmit  = 5
)

// Response types we send back.
const (
	respPong         = 1
	respMessage      = 4 // a new message
	respUpdate       = 7 // edit the message the button was on
	respAutocomplete = 8
	respModal        = 9
)

// flagEphemeral makes a message visible only to the person who triggered it.
const flagEphemeral = 1 << 6

type user struct {
	ID string `json:"id"`
}

type interaction struct {
	Type   int             `json:"type"`
	Data   json.RawMessage `json:"data"`
	Member *struct {
		User user `json:"user"`
	} `json:"member"` // set in servers
	User *user `json:"user"` // set in DMs
}

// userID is the Discord user who triggered the interaction.
func (i interaction) userID() string {
	if i.Member != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

type option struct {
	Name    string          `json:"name"`
	Value   json.RawMessage `json:"value"`
	Focused bool            `json:"focused"`
}

type commandData struct {
	Name    string   `json:"name"`
	Options []option `json:"options"`
}

// opt returns a string option's value, or "".
func (d commandData) opt(name string) string {
	for _, o := range d.Options {
		if o.Name == name {
			var s string
			if json.Unmarshal(o.Value, &s) == nil {
				return s
			}
		}
	}
	return ""
}

func (d commandData) focused() (option, bool) {
	for _, o := range d.Options {
		if o.Focused {
			return o, true
		}
	}
	return option{}, false
}

type componentData struct {
	CustomID string `json:"custom_id"`
}

// modalComponent covers both modal layouts: action rows holding text inputs,
// and the newer label components wrapping a single component.
type modalComponent struct {
	CustomID   string           `json:"custom_id"`
	Value      string           `json:"value"`
	Components []modalComponent `json:"components"`
	Component  *modalComponent  `json:"component"`
}

type modalData struct {
	CustomID   string           `json:"custom_id"`
	Components []modalComponent `json:"components"`
}

// values flattens a submitted modal into custom_id → value.
func (d modalData) values() map[string]string {
	out := map[string]string{}
	var walk func([]modalComponent)
	walk = func(cs []modalComponent) {
		for _, c := range cs {
			if c.CustomID != "" {
				out[c.CustomID] = c.Value
			}
			walk(c.Components)
			if c.Component != nil {
				walk([]modalComponent{*c.Component})
			}
		}
	}
	walk(d.Components)
	return out
}

// ---- responses ----

type response struct {
	Type int `json:"type"`
	Data any `json:"data,omitempty"`
}

type message struct {
	Content         string      `json:"content,omitempty"`
	Embeds          []embed     `json:"embeds"`
	Components      []actionRow `json:"components"`
	Flags           int         `json:"flags,omitempty"`
	AllowedMentions *struct {
		Parse []string `json:"parse"`
	} `json:"allowed_mentions,omitempty"`
}

type embed struct {
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	Color       int          `json:"color,omitempty"`
	Fields      []embedField `json:"fields,omitempty"`
}

type embedField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitempty"`
}

type actionRow struct {
	Type       int   `json:"type"` // 1
	Components []any `json:"components"`
}

type button struct {
	Type     int    `json:"type"` // 2
	Style    int    `json:"style"`
	Label    string `json:"label"`
	CustomID string `json:"custom_id"`
}

// Button styles.
const (
	styleSecondary = 2
	styleDanger    = 4
)

type textInput struct {
	Type        int    `json:"type"` // 4
	CustomID    string `json:"custom_id"`
	Style       int    `json:"style"` // 1 short
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	Value       string `json:"value,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	MaxLength   int    `json:"max_length,omitempty"`
}

type modal struct {
	CustomID   string      `json:"custom_id"`
	Title      string      `json:"title"`
	Components []actionRow `json:"components"`
}

type choice struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
