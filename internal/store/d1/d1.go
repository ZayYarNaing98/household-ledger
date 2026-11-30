// Package d1 is a store.DB that talks to Cloudflare D1 over its REST API:
//
//	POST https://api.cloudflare.com/client/v4/accounts/{account}/d1/database/{db}/query
//	{"sql": "SELECT ... WHERE id = ?", "params": ["..."]}
//
// This lets a normal Go server (on any host) use D1. The API is rate-limited
// per Cloudflare account, which is plenty for a household app.
package d1

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/store"
)

// DefaultBaseURL is Cloudflare's API root.
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// Client is a store.DB for one D1 database.
type Client struct {
	baseURL    string
	accountID  string
	databaseID string
	token      string
	http       *http.Client
}

var _ store.DB = (*Client)(nil)

// Option customises a Client.
type Option func(*Client)

// WithBaseURL points the client at another API root (used by tests).
func WithBaseURL(base string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(base, "/") }
}

// WithHTTPClient replaces the HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// New returns a client for the given account and database. token needs the
// "D1 Edit" permission and nothing else.
func New(accountID, databaseID, token string, opts ...Option) *Client {
	c := &Client{
		baseURL:    DefaultBaseURL,
		accountID:  accountID,
		databaseID: databaseID,
		token:      token,
		http:       &http.Client{Timeout: 15 * time.Second},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Exec runs a statement and returns the number of changed rows.
func (c *Client) Exec(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := c.do(ctx, query, args)
	if err != nil {
		return 0, err
	}
	return res.Meta.Changes, nil
}

// Query runs a statement and returns its rows.
func (c *Client) Query(ctx context.Context, query string, args ...any) ([]store.Row, error) {
	res, err := c.do(ctx, query, args)
	if err != nil {
		return nil, err
	}
	rows := make([]store.Row, len(res.Results))
	for i, r := range res.Results {
		rows[i] = store.Row(r)
	}
	return rows, nil
}

type request struct {
	SQL    string   `json:"sql"`
	Params []string `json:"params"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type result struct {
	Results []map[string]any `json:"results"`
	Success bool             `json:"success"`
	Meta    struct {
		Changes int64 `json:"changes"`
	} `json:"meta"`
}

type response struct {
	Success bool       `json:"success"`
	Errors  []apiError `json:"errors"`
	Result  []result   `json:"result"`
}

func (c *Client) endpoint() string {
	return fmt.Sprintf("%s/accounts/%s/d1/database/%s/query", c.baseURL, c.accountID, c.databaseID)
}

func (c *Client) do(ctx context.Context, query string, args []any) (result, error) {
	params := make([]string, len(args))
	for i, a := range args {
		p, err := toParam(a)
		if err != nil {
			return result{}, fmt.Errorf("d1: param %d: %w", i+1, err)
		}
		params[i] = p
	}
	body, err := json.Marshal(request{SQL: query, Params: params})
	if err != nil {
		return result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(), bytes.NewReader(body))
	if err != nil {
		return result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return result{}, fmt.Errorf("d1: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return result{}, fmt.Errorf("d1: read response: %w", err)
	}

	var out response
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // keep integers exact instead of float64
	if err := dec.Decode(&out); err != nil {
		return result{}, fmt.Errorf("d1: HTTP %d: unexpected body: %.200s", resp.StatusCode, raw)
	}
	if resp.StatusCode != http.StatusOK || !out.Success {
		return result{}, fmt.Errorf("d1: HTTP %d: %s", resp.StatusCode, joinErrors(out.Errors))
	}
	if len(out.Result) == 0 {
		return result{}, nil
	}
	return out.Result[0], nil
}

// toParam converts an argument to the string form the D1 API binds.
// SQLite's column affinity turns "4500" back into an integer for INTEGER columns.
func toParam(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case int:
		return strconv.Itoa(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case bool:
		if x {
			return "1", nil
		}
		return "0", nil
	default:
		return "", fmt.Errorf("unsupported type %T (use string or int64)", v)
	}
}

func joinErrors(errs []apiError) string {
	if len(errs) == 0 {
		return "unknown error"
	}
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = fmt.Sprintf("%s (code %d)", e.Message, e.Code)
	}
	return strings.Join(msgs, "; ")
}
