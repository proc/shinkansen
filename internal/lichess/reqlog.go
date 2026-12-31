package lichess

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Every HTTP request shinkansen makes, from every bot in the process, goes
// into one ring buffer. Lichess holds a bot's move POSTs to a fixed 300 ms
// grid once moves come fast, and other requests sent from the same account
// or address may take a slot on that grid: loss reports list the requests
// around the game so a 600 ms hold can be matched to what took the slot.

// APIRequest is one HTTP request as shinkansen sent it.
type APIRequest struct {
	Bot    string    `json:"bot,omitempty"` // the client's label: bot id, scheduler, web
	Method string    `json:"method"`
	URL    string    `json:"url"` // host and path, with the query (no credentials go there)
	Start  time.Time `json:"start"`
	// Ms is the time to the response headers: the whole round trip for
	// ordinary requests, only the opening for streams.
	Ms     int64  `json:"ms"`
	Status int    `json:"status,omitempty"`
	Err    string `json:"error,omitempty"`
	// NewConn: a move sent again on a connection of its own (MakeMove).
	NewConn bool `json:"new_conn,omitempty"`
}

const reqLogSize = 8192

var reqLog struct {
	mu   sync.Mutex
	buf  [reqLogSize]APIRequest
	next int
	n    int
}

func logRequest(r APIRequest) {
	reqLog.mu.Lock()
	reqLog.buf[reqLog.next] = r
	reqLog.next = (reqLog.next + 1) % reqLogSize
	if reqLog.n < reqLogSize {
		reqLog.n++
	}
	reqLog.mu.Unlock()
}

// RequestsBetween returns the logged requests that started in [from, to],
// oldest first, at most max of them (the latest are kept).
func RequestsBetween(from, to time.Time, max int) []APIRequest {
	reqLog.mu.Lock()
	defer reqLog.mu.Unlock()
	var out []APIRequest
	start := (reqLog.next - reqLog.n + reqLogSize) % reqLogSize
	for i := 0; i < reqLog.n; i++ {
		r := reqLog.buf[(start+i)%reqLogSize]
		if r.Start.Before(from) || r.Start.After(to) {
			continue
		}
		out = append(out, r)
	}
	if max > 0 && len(out) > max {
		out = out[len(out)-max:]
	}
	return out
}

// loggingTransport records each request a client sends.
type loggingTransport struct {
	base  http.RoundTripper
	label *atomic.Pointer[string]

	newConn bool // see APIRequest.NewConn
}

func (t *loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.base.RoundTrip(req)
	r := APIRequest{
		Method: req.Method,
		URL:    req.URL.Host + req.URL.Path,
		Start:  start,
		Ms:     time.Since(start).Milliseconds(),

		NewConn: t.newConn,
	}
	if l := t.label.Load(); l != nil {
		r.Bot = *l
	}
	if q := req.URL.RawQuery; q != "" && !strings.Contains(strings.ToLower(q), "token") {
		r.URL += "?" + q
	}
	if err != nil {
		r.Err = err.Error()
	} else {
		r.Status = resp.StatusCode
	}
	logRequest(r)
	return resp, err
}

// SetLabel names the client's requests in the request log.
func (c *Client) SetLabel(label string) {
	c.label.Store(&label)
}
