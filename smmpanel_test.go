package smmpanel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// fakePanel answers the API v2 actions with fixed data, like a real panel would.
type fakePanel struct {
	mu   sync.Mutex
	last url.Values
}

func (f *fakePanel) answer(form url.Values) any {
	if form.Get("key") != "test-key" {
		return map[string]string{"error": "Invalid API key"}
	}
	switch form.Get("action") {
	case "services":
		return []map[string]any{
			{"service": 1, "name": "Instagram Followers", "type": "Default", "category": "Instagram",
				"rate": "0.90", "min": "50", "max": "10000", "refill": true, "cancel": true},
			{"service": "2", "name": "YouTube Views", "type": "Default", "category": "YouTube",
				"rate": 1.2, "min": 100, "max": 1000000, "refill": "0", "cancel": false, "dripfeed": "1"},
		}
	case "balance":
		return map[string]string{"balance": "100.84", "currency": "USD"}
	case "add":
		if s := form.Get("service"); (s != "1" && s != "2") || form.Get("link") == "" {
			return map[string]string{"error": "Incorrect request"}
		}
		if form.Get("runs") != "" {
			return map[string]any{"order": 23502, "type": "dripfeed"}
		}
		return map[string]any{"order": 23501}
	case "status":
		known := map[string]any{"charge": "0.27", "start_count": "3572", "status": "Partial", "remains": "157", "currency": "USD"}
		if ids := form.Get("orders"); ids != "" {
			out := map[string]any{}
			for _, id := range strings.Split(ids, ",") {
				if id == "23501" {
					out[id] = known
				} else {
					out[id] = map[string]string{"error": "Incorrect order ID"}
				}
			}
			return out
		}
		if form.Get("order") == "23501" {
			return known
		}
		return map[string]string{"error": "Incorrect order ID"}
	case "refill":
		if ids := form.Get("orders"); ids != "" {
			var out []map[string]any
			for _, id := range strings.Split(ids, ",") {
				out = append(out, map[string]any{"order": json.Number(id), "refill": 1})
			}
			return out
		}
		return map[string]any{"refill": 1}
	case "refill_status":
		if ids := form.Get("refills"); ids != "" {
			var out []map[string]any
			for _, id := range strings.Split(ids, ",") {
				out = append(out, map[string]any{"refill": json.Number(id), "status": "Completed"})
			}
			return out
		}
		return map[string]string{"status": "Completed"}
	case "cancel":
		var out []map[string]any
		for _, id := range strings.Split(form.Get("orders"), ",") {
			if id == "23502" {
				out = append(out, map[string]any{"order": json.Number(id), "cancel": map[string]string{"error": "Incorrect order ID"}})
			} else {
				out = append(out, map[string]any{"order": json.Number(id), "cancel": 1})
			}
		}
		return out
	}
	return map[string]string{"error": "Incorrect request"}
}

func newPanel(t *testing.T) (*fakePanel, *httptest.Server) {
	t.Helper()
	f := &fakePanel{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.last = r.PostForm
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(f.answer(r.PostForm))
	})
	mux.HandleFunc("/broken", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("<html>Maintenance</html>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func client(srv *httptest.Server) *Client { return New(srv.URL+"/api/v2", "test-key") }

var ctx = context.Background()

func TestServices(t *testing.T) {
	_, srv := newPanel(t)
	s, err := client(srv).Services(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != 2 {
		t.Fatalf("got %d services", len(s))
	}
	if rate, _ := s[0].Rate.Float(); rate != 0.9 || s[0].Service != "1" || !s[0].Refill || !s[0].Cancel || s[0].Dripfeed {
		t.Errorf("first service: %+v", s[0])
	}
	if rate, _ := s[1].Rate.Float(); rate != 1.2 || s[1].Service != "2" || s[1].Min != "100" || s[1].Refill || !s[1].Dripfeed {
		t.Errorf("second service: %+v", s[1])
	}
}

func TestBalance(t *testing.T) {
	_, srv := newPanel(t)
	b, err := client(srv).Balance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := b.Balance.Float(); v != 100.84 || b.Currency != "USD" {
		t.Errorf("got %+v", b)
	}
}

func TestAdd(t *testing.T) {
	f, srv := newPanel(t)
	api := client(srv)
	id, err := api.Add(ctx, Order{Service: 1, Link: "https://instagram.com/example", Quantity: 1000})
	if err != nil || id != 23501 {
		t.Fatalf("got %d, %v", id, err)
	}
	if f.last.Get("quantity") != "1000" || f.last.Has("runs") || f.last.Has("comments") {
		t.Errorf("sent %v", f.last)
	}
	id, err = api.Add(ctx, Order{Service: 2, Link: "https://youtu.be/x", Quantity: 100, Runs: 5, Interval: 30})
	if err != nil || id != 23502 {
		t.Fatalf("drip-feed: got %d, %v", id, err)
	}
	if f.last.Get("runs") != "5" || f.last.Get("interval") != "30" {
		t.Errorf("drip-feed sent %v", f.last)
	}
	_, err = api.Add(ctx, Order{Service: 1, Link: "https://x", Comments: "Great\nNice", Extra: map[string]string{"username": "bob"}})
	if err != nil {
		t.Fatal(err)
	}
	if f.last.Has("quantity") || f.last.Get("comments") != "Great\nNice" || f.last.Get("username") != "bob" {
		t.Errorf("comments sent %v", f.last)
	}
}

func TestAddRefused(t *testing.T) {
	_, srv := newPanel(t)
	_, err := client(srv).Add(ctx, Order{Service: 9, Link: "https://x", Quantity: 10})
	var e *Error
	if !errors.As(err, &e) || e.Message != "Incorrect request" || !e.Panel || e.Temporary() {
		t.Fatalf("got %#v", err)
	}
}

func TestStatus(t *testing.T) {
	_, srv := newPanel(t)
	api := client(srv)
	s, err := api.Status(ctx, 23501)
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != "Partial" || s.Remains != "157" || s.StartCount != "3572" {
		t.Errorf("got %+v", s)
	}
	if _, err := api.Status(ctx, 1); err == nil || err.Error() != "Incorrect order ID" {
		t.Errorf("unknown order: %v", err)
	}
}

func TestMultiStatus(t *testing.T) {
	_, srv := newPanel(t)
	m, err := client(srv).MultiStatus(ctx, []int64{23501, 99999})
	if err != nil {
		t.Fatal(err)
	}
	if m["23501"].Status != "Partial" || m["99999"].Error != "Incorrect order ID" {
		t.Errorf("got %+v", m)
	}
}

func TestRefill(t *testing.T) {
	_, srv := newPanel(t)
	api := client(srv)
	if id, err := api.Refill(ctx, 23501); err != nil || id != "1" {
		t.Errorf("Refill: %q, %v", id, err)
	}
	if r, err := api.MultiRefill(ctx, []int64{23501, 23502}); err != nil || len(r) != 2 || r[1].Order != "23502" || r[1].Refill != "1" {
		t.Errorf("MultiRefill: %+v, %v", r, err)
	}
	if s, err := api.RefillStatus(ctx, 1); err != nil || s != "Completed" {
		t.Errorf("RefillStatus: %q, %v", s, err)
	}
	if r, err := api.MultiRefillStatus(ctx, []int64{1, 2}); err != nil || len(r) != 2 || r[0].Status != "Completed" {
		t.Errorf("MultiRefillStatus: %+v, %v", r, err)
	}
}

func TestCancel(t *testing.T) {
	_, srv := newPanel(t)
	r, err := client(srv).Cancel(ctx, []int64{23501, 23502})
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != 2 || r[0].Cancel != "1" || !strings.Contains(string(r[1].Cancel), "Incorrect order ID") {
		t.Errorf("got %+v", r)
	}
}

func TestWrongKey(t *testing.T) {
	_, srv := newPanel(t)
	_, err := New(srv.URL+"/api/v2", "wrong").Balance(ctx)
	var e *Error
	if !errors.As(err, &e) || e.Message != "Invalid API key" || !e.Panel {
		t.Fatalf("got %#v", err)
	}
}

func TestNotJSON(t *testing.T) {
	_, srv := newPanel(t)
	_, err := New(srv.URL+"/broken", "test-key").Balance(ctx)
	var e *Error
	if !errors.As(err, &e) || !strings.HasPrefix(e.Message, "Unexpected answer (HTTP 503): <html>") || !e.Temporary() {
		t.Fatalf("got %#v", err)
	}
}

func TestConnectionFailed(t *testing.T) {
	_, srv := newPanel(t)
	addr := srv.URL
	srv.Close()
	_, err := New(addr+"/api/v2", "test-key").Services(ctx)
	var e *Error
	if !errors.As(err, &e) || !strings.HasPrefix(e.Message, "Connection failed: ") || !e.Temporary() {
		t.Fatalf("got %#v", err)
	}
}

func TestText(t *testing.T) {
	var v struct {
		A, B, C Text
		D       Flag
		E       Flag
	}
	if err := json.Unmarshal([]byte(`{"A":"1.50","B":7,"C":null,"D":"1","E":0}`), &v); err != nil {
		t.Fatal(err)
	}
	if f, _ := v.A.Float(); f != 1.5 {
		t.Errorf("A = %q", v.A)
	}
	if n, _ := v.B.Int(); n != 7 || v.C != "" || !v.D || v.E {
		t.Errorf("got %+v", v)
	}
}
