// Package smmpanel is a client for the standard SMM panel API, often called API v2,
// which most SMM panels share: one URL, an API key and an action, sent as a POST form.
//
// Every method sends one request and returns the panel's answer. The client never
// repeats a request by itself, so it never creates an order twice.
package smmpanel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Version is the version of this client, sent in the User-Agent header.
const Version = "1.0.0"

// Client talks to one panel. Create it with New.
type Client struct {
	// URL is the API address of the panel, such as https://yourpanel.com/api/v2.
	URL string
	// Key is your API key from the panel.
	Key string
	// HTTPClient sends the requests. New sets one with a 30-second timeout.
	HTTPClient *http.Client
}

// New returns a client for the panel at apiURL, with a 30-second timeout.
func New(apiURL, key string) *Client {
	return &Client{URL: apiURL, Key: key, HTTPClient: &http.Client{Timeout: 30 * time.Second}}
}

// Error is what every method returns when a request fails. Its message is one of:
//
//   - the panel's own text, when the panel answers {"error": "..."}, such as "Invalid API key";
//   - "Unexpected answer (HTTP <code>): ..." when the answer is not JSON, such as a maintenance page;
//   - "Connection failed: ..." when the panel cannot be reached or does not answer in time.
type Error struct {
	Message string
	// Panel is true when the message came from the panel itself. The request was
	// refused, so nothing was created: fix the cause and send it again.
	Panel bool
}

func (e *Error) Error() string { return e.Message }

// Temporary reports whether the error is a connection failure or an answer that is
// not JSON. Read-only methods can be repeated after a short pause; Add cannot (see Add).
func (e *Error) Temporary() bool { return !e.Panel }

// Text is a value that panels send either as a JSON string or as a number, such as a
// rate, a balance or an id. It keeps the value as the panel wrote it.
type Text string

// UnmarshalJSON accepts a string, a number, a boolean or null. Anything else is kept
// as the JSON the panel sent.
func (t *Text) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = Text(s)
		return nil
	}
	if string(b) == "null" {
		*t = ""
		return nil
	}
	*t = Text(b)
	return nil
}

// Float returns the value as a number.
func (t Text) Float() (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(string(t)), 64)
}

// Int returns the value as a whole number.
func (t Text) Int() (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(string(t)), 10, 64)
}

// String returns the value as the panel wrote it.
func (t Text) String() string { return string(t) }

// Flag is a yes-or-no field such as refill or cancel. Panels send it as true or
// false, as 1 or 0, or as a string of either.
type Flag bool

// UnmarshalJSON accepts true, false, 1, 0 and the same values as strings.
func (f *Flag) UnmarshalJSON(b []byte) error {
	var t Text
	if err := t.UnmarshalJSON(b); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(string(t))) {
	case "true", "1", "yes", "on":
		*f = true
	default:
		*f = false
	}
	return nil
}

// Service is one service from Services.
type Service struct {
	Service  Text   `json:"service"` // the id you order with
	Name     string `json:"name"`
	Type     string `json:"type"` // Default, Custom Comments, Package and so on
	Category string `json:"category"`
	Rate     Text   `json:"rate"` // the price for 1000
	Min      Text   `json:"min"`
	Max      Text   `json:"max"`
	Refill   Flag   `json:"refill"`
	Cancel   Flag   `json:"cancel"`
	Dripfeed Flag   `json:"dripfeed"` // not sent by every panel
}

// Balance is the answer of Balance.
type Balance struct {
	Balance  Text   `json:"balance"`
	Currency string `json:"currency"`
}

// Order is what Add sends. Fields left at their zero value are not sent.
type Order struct {
	Service  int64
	Link     string
	Quantity int64
	// Runs and Interval (minutes between runs) make a drip-feed order. On most panels
	// Quantity is then the amount of one run.
	Runs     int64
	Interval int64
	// Comments holds custom comments, one per line. The number of lines is the quantity.
	Comments string
	// Extra holds any other field that the API page of the panel lists.
	Extra map[string]string
}

// OrderStatus is the state of one order.
type OrderStatus struct {
	Charge     Text   `json:"charge"`
	StartCount Text   `json:"start_count"`
	Status     string `json:"status"` // Pending, In progress, Processing, Completed, Partial or Canceled
	Remains    Text   `json:"remains"`
	Currency   string `json:"currency"`
	// Error is set, in MultiStatus only, for an order that the panel does not know.
	Error string `json:"error"`
}

// RefillResult is one item of MultiRefill. Refill holds the refill id or, for an
// order that cannot be refilled, the panel's error as it was sent.
type RefillResult struct {
	Order  Text `json:"order"`
	Refill Text `json:"refill"`
}

// RefillState is one item of MultiRefillStatus.
type RefillState struct {
	Refill Text `json:"refill"`
	Status Text `json:"status"`
}

// CancelResult is one item of Cancel. Cancel is 1 when the order was cancelled, or
// holds the panel's error for that order as it was sent.
type CancelResult struct {
	Order  Text `json:"order"`
	Cancel Text `json:"cancel"`
}

// Services returns the services the panel sells.
func (c *Client) Services(ctx context.Context) ([]Service, error) {
	var out []Service
	err := c.Call(ctx, "services", nil, &out)
	return out, err
}

// Balance returns the balance of your account on the panel.
func (c *Client) Balance(ctx context.Context) (Balance, error) {
	var out Balance
	err := c.Call(ctx, "balance", nil, &out)
	return out, err
}

// Add creates an order and returns its id.
//
// If Add fails with a connection error or an answer that is not JSON, the panel may
// still have created the order. Look for it on the orders page of the panel before
// you send it again, or you may pay twice.
func (c *Client) Add(ctx context.Context, o Order) (int64, error) {
	p := url.Values{}
	setInt(p, "service", o.Service)
	if o.Link != "" {
		p.Set("link", o.Link)
	}
	setInt(p, "quantity", o.Quantity)
	setInt(p, "runs", o.Runs)
	setInt(p, "interval", o.Interval)
	if o.Comments != "" {
		p.Set("comments", o.Comments)
	}
	for k, v := range o.Extra {
		p.Set(k, v)
	}
	var out struct {
		Order Text `json:"order"`
	}
	if err := c.Call(ctx, "add", p, &out); err != nil {
		return 0, err
	}
	id, err := out.Order.Int()
	if err != nil {
		return 0, &Error{Message: "Unexpected answer: no order id in " + strconv.Quote(string(out.Order))}
	}
	return id, nil
}

// Status returns the state of one order.
func (c *Client) Status(ctx context.Context, order int64) (OrderStatus, error) {
	var out OrderStatus
	err := c.Call(ctx, "status", url.Values{"order": {itoa(order)}}, &out)
	return out, err
}

// MultiStatus returns the state of up to 100 orders, keyed by order id. An order
// that the panel does not know gets its Error field set, and no error is returned.
func (c *Client) MultiStatus(ctx context.Context, orders []int64) (map[string]OrderStatus, error) {
	out := map[string]OrderStatus{}
	err := c.Call(ctx, "status", url.Values{"orders": {join(orders)}}, &out)
	return out, err
}

// Refill asks for a refill of an order and returns the refill id. It works only for
// services with Refill set.
func (c *Client) Refill(ctx context.Context, order int64) (Text, error) {
	var out struct {
		Refill Text `json:"refill"`
	}
	err := c.Call(ctx, "refill", url.Values{"order": {itoa(order)}}, &out)
	return out.Refill, err
}

// MultiRefill asks for refills of several orders.
func (c *Client) MultiRefill(ctx context.Context, orders []int64) ([]RefillResult, error) {
	var out []RefillResult
	err := c.Call(ctx, "refill", url.Values{"orders": {join(orders)}}, &out)
	return out, err
}

// RefillStatus returns the status of a refill, such as Pending or Completed.
func (c *Client) RefillStatus(ctx context.Context, refill int64) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	err := c.Call(ctx, "refill_status", url.Values{"refill": {itoa(refill)}}, &out)
	return out.Status, err
}

// MultiRefillStatus returns the status of several refills.
func (c *Client) MultiRefillStatus(ctx context.Context, refills []int64) ([]RefillState, error) {
	var out []RefillState
	err := c.Call(ctx, "refill_status", url.Values{"refills": {join(refills)}}, &out)
	return out, err
}

// Cancel cancels orders that have not started yet. It works only for services with
// Cancel set. An order that cannot be cancelled gets the panel's error in its item.
func (c *Client) Cancel(ctx context.Context, orders []int64) ([]CancelResult, error) {
	var out []CancelResult
	err := c.Call(ctx, "cancel", url.Values{"orders": {join(orders)}}, &out)
	return out, err
}

// Call sends any action with the given fields and decodes the answer into out, which
// may be nil. Use it for actions and fields that have no method here.
func (c *Client) Call(ctx context.Context, action string, params url.Values, out any) error {
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	form.Set("key", c.Key)
	form.Set("action", action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return &Error{Message: "Connection failed: " + err.Error()}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "smm-panel-api-go/"+Version)
	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return &Error{Message: "Connection failed: " + err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return &Error{Message: "Connection failed: " + err.Error()}
	}
	body := bytes.TrimSpace(raw)
	if len(body) == 0 || !json.Valid(body) {
		return unexpected(resp.StatusCode, body)
	}
	if body[0] == '{' {
		var e struct {
			Error *string `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error != nil {
			return &Error{Message: *e.Error, Panel: true}
		}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return unexpected(resp.StatusCode, body)
	}
	return nil
}

func unexpected(code int, body []byte) error {
	s := []rune(string(body))
	if len(s) > 200 {
		s = s[:200]
	}
	return &Error{Message: fmt.Sprintf("Unexpected answer (HTTP %d): %s", code, string(s))}
}

func setInt(p url.Values, key string, v int64) {
	if v != 0 {
		p.Set(key, itoa(v))
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func join(ids []int64) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = itoa(id)
	}
	return strings.Join(s, ",")
}
