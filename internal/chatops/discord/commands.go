package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Option types from the Discord API.
const optString = 3

// Commands are the slash commands this app registers.
var Commands = []map[string]any{
	{
		"name":        "add",
		"description": "Record an expense or income (leave options empty to fill a form)",
		"options": []map[string]any{
			{"name": "amount", "description": "Amount, e.g. 12.50", "type": optString, "max_length": 20},
			{"name": "category", "description": "Category", "type": optString, "autocomplete": true},
			{"name": "note", "description": "What it was for", "type": optString, "max_length": 200},
			{"name": "date", "description": "YYYY-MM-DD, today or yesterday (default today)", "type": optString, "max_length": 10},
			{"name": "type", "description": "Expense (default) or income", "type": optString, "choices": []map[string]string{
				{"name": "Expense", "value": "expense"}, {"name": "Income", "value": "income"},
			}},
		},
	},
	{"name": "today", "description": "Today's entries and totals"},
	{
		"name":        "month",
		"description": "Income, expense and balance for a month",
		"options": []map[string]any{
			{"name": "month", "description": "YYYY-MM (default this month)", "type": optString, "max_length": 7},
		},
	},
	{"name": "delete", "description": "Delete one of your recent entries"},
	{"name": "undo", "description": "Delete your most recent entry"},
	{
		"name":        "link",
		"description": "Link your Discord account to the household ledger",
		"options": []map[string]any{
			{"name": "code", "description": "The code from the web app (Account → Link Discord)", "type": optString, "required": true, "max_length": 12},
		},
	},
}

// RegisterCommands replaces the app's slash commands. With a guildID they
// apply to that server instantly (handy while testing); without, they apply
// everywhere the app is installed.
func RegisterCommands(ctx context.Context, appID, botToken, guildID string) error {
	url := fmt.Sprintf("https://discord.com/api/v10/applications/%s/commands", appID)
	if guildID != "" {
		url = fmt.Sprintf("https://discord.com/api/v10/applications/%s/guilds/%s/commands", appID, guildID)
	}
	body, err := json.Marshal(Commands)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+botToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return fmt.Errorf("discord: HTTP %d: %s", resp.StatusCode, msg)
	}
	return nil
}
