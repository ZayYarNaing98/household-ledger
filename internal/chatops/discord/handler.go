package discord

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/chatops"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

// Handler serves Discord's Interactions endpoint.
type Handler struct {
	bot *chatops.Bot
	key ed25519.PublicKey
	log *slog.Logger
	now func() time.Time
}

// NewHandler returns a handler that trusts requests signed with the
// application's public key (hex, from the Discord Developer Portal).
func NewHandler(bot *chatops.Bot, publicKeyHex string, log *slog.Logger) (*Handler, error) {
	key, err := hex.DecodeString(strings.TrimSpace(publicKeyHex))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("DISCORD_PUBLIC_KEY must be the 64-character hex public key from the Developer Portal")
	}
	return &Handler{bot: bot, key: key, log: log, now: time.Now}, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := verify(h.key, r, body, h.now()); err != nil {
		http.Error(w, "invalid request signature", http.StatusUnauthorized)
		return
	}
	var in interaction
	if err := json.Unmarshal(body, &in); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	resp := h.handle(r.Context(), in)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handler) handle(ctx context.Context, in interaction) response {
	switch in.Type {
	case typePing:
		return response{Type: respPong}
	case typeCommand:
		var d commandData
		_ = json.Unmarshal(in.Data, &d)
		if d.Name == "link" { // the only command that works before linking
			return h.reply(h.bot.Link(ctx, d.opt("code"), in.userID()))
		}
		return h.withMember(ctx, in, func(m ledger.Member) response { return h.command(ctx, m, d) })
	case typeAutocomplete:
		var d commandData
		_ = json.Unmarshal(in.Data, &d)
		return h.autocomplete(ctx, in, d)
	case typeComponent:
		var d componentData
		_ = json.Unmarshal(in.Data, &d)
		return h.withMember(ctx, in, func(m ledger.Member) response { return h.component(ctx, m, d.CustomID) })
	case typeModalSubmit:
		var d modalData
		_ = json.Unmarshal(in.Data, &d)
		return h.withMember(ctx, in, func(m ledger.Member) response { return h.modalSubmit(ctx, m, d) })
	default:
		return h.errorResponse(fmt.Errorf("unsupported interaction type %d", in.Type))
	}
}

// withMember looks up the linked member, or explains how to link.
func (h *Handler) withMember(ctx context.Context, in interaction, next func(ledger.Member) response) response {
	m, err := h.bot.Member(ctx, in.userID())
	if err != nil {
		return h.errorResponse(err)
	}
	return next(m)
}

func (h *Handler) command(ctx context.Context, m ledger.Member, d commandData) response {
	switch d.Name {
	case "add":
		in := chatops.AddInput{
			Kind: kindOf(d.opt("type")), Amount: d.opt("amount"), Category: d.opt("category"),
			Note: d.opt("note"), Date: d.opt("date"),
		}
		if in.Amount == "" || in.Category == "" {
			return addModal(in) // fill in the rest in a pop-up form
		}
		_, r, err := h.bot.Add(ctx, m, in)
		return h.publicReply(r, err)
	case "today":
		return h.publicReply(h.bot.Today(ctx, m))
	case "month":
		return h.publicReply(h.bot.Month(ctx, m, d.opt("month")))
	case "delete":
		return h.deleteList(ctx, m)
	case "undo":
		id, r, err := h.bot.Undo(ctx, m)
		resp := h.publicReply(r, err)
		if err == nil && id != "" {
			resp.Data.(*message).Components = buttons(button{Type: 2, Style: styleSecondary, Label: "Undo", CustomID: "restore:" + id})
		}
		return resp
	default:
		return h.errorResponse(fmt.Errorf("unknown command %q", d.Name))
	}
}

// deleteList shows the actor's recent entries, each with a Delete button.
func (h *Handler) deleteList(ctx context.Context, m ledger.Member) response {
	items, err := h.bot.Recent(ctx, m, 5)
	if err != nil {
		return h.errorResponse(err)
	}
	if len(items) == 0 {
		return ephemeral(chatops.Reply{Title: "Nothing to delete", Text: "You have no entries yet."})
	}
	rows := make([]actionRow, len(items))
	for i, it := range items {
		rows[i] = actionRow{Type: 1, Components: []any{
			button{Type: 2, Style: styleSecondary, Label: it.Label, CustomID: "del:" + it.ID},
		}}
	}
	who := "your"
	if m.IsAdmin() {
		who = "the household's"
	}
	resp := ephemeral(chatops.Reply{Title: "Delete an entry", Text: "Pick one of " + who + " latest entries."})
	resp.Data.(*message).Components = rows
	return resp
}

// component handles button clicks. custom_id carries the action and entry
// ID; the service re-checks permissions on every click because custom_id
// comes from the client.
func (h *Handler) component(ctx context.Context, m ledger.Member, customID string) response {
	action, id, _ := strings.Cut(customID, ":")
	switch action {
	case "del": // ask to confirm
		l, err := h.bot.Describe(ctx, m, id)
		if err != nil {
			return h.errorResponse(err)
		}
		return update(chatops.Reply{Title: "Delete this entry?", Text: l, Tone: chatops.ToneDanger},
			button{Type: 2, Style: styleDanger, Label: "Yes, delete", CustomID: "delok:" + id},
			button{Type: 2, Style: styleSecondary, Label: "Cancel", CustomID: "delno:"})
	case "delok":
		r, err := h.bot.Delete(ctx, m, id)
		if err != nil {
			return h.errorResponse(err)
		}
		return update(r, button{Type: 2, Style: styleSecondary, Label: "Undo", CustomID: "restore:" + id})
	case "delno":
		return update(chatops.Reply{Title: "Cancelled", Text: "Nothing was deleted."})
	case "restore":
		r, err := h.bot.Restore(ctx, m, id)
		if err != nil {
			return h.errorResponse(err)
		}
		return update(r)
	default:
		return h.errorResponse(fmt.Errorf("unknown button %q", customID))
	}
}

func (h *Handler) modalSubmit(ctx context.Context, m ledger.Member, d modalData) response {
	kind, ok := strings.CutPrefix(d.CustomID, "add:")
	if !ok {
		return h.errorResponse(fmt.Errorf("unknown form %q", d.CustomID))
	}
	v := d.values()
	_, r, err := h.bot.Add(ctx, m, chatops.AddInput{
		Kind: kindOf(kind), Amount: v["amount"], Category: v["category"], Note: v["note"], Date: v["date"],
	})
	return h.publicReply(r, err)
}

// autocomplete suggests categories as the person types.
func (h *Handler) autocomplete(ctx context.Context, in interaction, d commandData) response {
	choices := []choice{}
	if f, ok := d.focused(); ok && f.Name == "category" {
		if m, err := h.bot.Member(ctx, in.userID()); err == nil {
			var typed string
			_ = json.Unmarshal(f.Value, &typed)
			cats, err := h.bot.Categories(ctx, m, kindOf(d.opt("type")), typed)
			if err != nil {
				h.log.ErrorContext(ctx, "discord autocomplete", "err", err)
			}
			for i, c := range cats {
				if i == 25 { // Discord's maximum
					break
				}
				choices = append(choices, choice{Name: c.Name, Value: c.ID})
			}
		}
	}
	return response{Type: respAutocomplete, Data: map[string]any{"choices": choices}}
}

// ---- building responses -----------------------------------------------------

func kindOf(s string) ledger.Kind {
	if s == string(ledger.KindIncome) {
		return ledger.KindIncome
	}
	return ledger.KindExpense
}

func addModal(in chatops.AddInput) response {
	title := "New expense"
	if in.Kind == ledger.KindIncome {
		title = "New income"
	}
	row := func(t textInput) actionRow { t.Type = 4; t.Style = 1; return actionRow{Type: 1, Components: []any{t}} }
	return response{Type: respModal, Data: modal{
		CustomID: "add:" + string(in.Kind),
		Title:    title,
		Components: []actionRow{
			row(textInput{CustomID: "amount", Label: "Amount", Required: true, Value: in.Amount, Placeholder: "12.50", MaxLength: 20}),
			row(textInput{CustomID: "category", Label: "Category", Required: true, Value: in.Category, Placeholder: "Food", MaxLength: 80}),
			row(textInput{CustomID: "note", Label: "Note", Value: in.Note, Placeholder: "Lunch", MaxLength: 200}),
			row(textInput{CustomID: "date", Label: "Date (YYYY-MM-DD, today or yesterday)", Value: in.Date, Placeholder: "today", MaxLength: 10}),
		},
	}}
}

var toneColors = map[chatops.Tone]int{
	chatops.ToneNeutral: 0x5C626B,
	chatops.ToneSuccess: 0x0E7A5A,
	chatops.ToneIncome:  0x1F5FD6,
	chatops.ToneExpense: 0xC2410C,
	chatops.ToneDanger:  0xB42318,
}

func toMessage(r chatops.Reply) *message {
	e := embed{Title: r.Title, Description: r.Text, Color: toneColors[r.Tone]}
	for _, f := range r.Fields {
		e.Fields = append(e.Fields, embedField{Name: f.Name, Value: f.Value, Inline: f.Inline})
	}
	m := &message{Embeds: []embed{e}, Components: []actionRow{}}
	// Notes are user text: never let them ping @everyone or roles.
	m.AllowedMentions = &struct {
		Parse []string `json:"parse"`
	}{Parse: []string{}}
	return m
}

func buttons(bs ...button) []actionRow {
	if len(bs) == 0 {
		return []actionRow{}
	}
	cs := make([]any, len(bs))
	for i, b := range bs {
		cs[i] = b
	}
	return []actionRow{{Type: 1, Components: cs}}
}

func ephemeral(r chatops.Reply) response {
	m := toMessage(r)
	m.Flags = flagEphemeral
	return response{Type: respMessage, Data: m}
}

func update(r chatops.Reply, bs ...button) response {
	m := toMessage(r)
	m.Components = buttons(bs...)
	return response{Type: respUpdate, Data: m}
}

// publicReply posts r for everyone in the channel, or an error only the
// sender sees.
func (h *Handler) publicReply(r chatops.Reply, err error) response {
	if err != nil {
		return h.errorResponse(err)
	}
	return response{Type: respMessage, Data: toMessage(r)}
}

// reply is for /link: always private.
func (h *Handler) reply(r chatops.Reply, err error) response {
	if err != nil {
		return h.errorResponse(err)
	}
	return ephemeral(r)
}

func (h *Handler) errorResponse(err error) response {
	r, ok := chatops.ErrorReply(err)
	if !ok {
		h.log.Error("discord interaction failed", "err", err)
	}
	return ephemeral(r)
}
