// Package lichess is a client for the parts of the Lichess Bot API that
// lichess-bot uses: event and game streams, moves, chat, challenges, and
// the online move sources (cloud eval, opening explorer, tablebase).
package lichess

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const userAgent = "shinkansen-lichess-bot/1.0"

// ErrRateLimited is returned while a 429 back-off is in effect.
var ErrRateLimited = errors.New("lichess: rate limited")

type HTTPError struct {
	Status int
	Body   string
	Path   string
	// RetryAfter is the back-off a 429 asked for (zero otherwise).
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("lichess %s: HTTP %d: %s", e.Path, e.Status, errorText(e.Body))
}

// errorText is an error answer's body as a message: the "error" of a JSON
// answer when it is plain text, never a whole HTML page, and not too long.
func errorText(body string) string {
	body = strings.TrimSpace(body)
	var j struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(body), &j) == nil && j.Error != "" {
		return j.Error
	}
	if low := strings.ToLower(body[:min(len(body), 200)]); strings.HasPrefix(low, "<!doctype") || strings.HasPrefix(low, "<html") {
		return "(lichess answered with a web page, not an API answer)"
	}
	if r := []rune(body); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return body
}

type Client struct {
	base   string
	token  string
	http   *http.Client // for short requests
	stream *http.Client // no timeout, for ndjson streams
	gate   *gate        // the request queue all clients of this server share

	mu           sync.Mutex
	limitedUntil map[string]time.Time
	label        atomic.Pointer[string] // names its requests in the request log
}

func New(baseURL, token string) *Client {
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	c := &Client{
		base:         baseURL,
		token:        token,
		limitedUntil: map[string]time.Time{},
		gate:         gateFor(baseURL),
	}
	tr := &loggingTransport{base: sharedTransport, label: &c.label}
	c.http = &http.Client{Timeout: 15 * time.Second, Transport: tr}
	c.stream = &http.Client{Transport: tr}
	return c
}

func (c *Client) BaseURL() string { return c.base }

// endpointKey groups paths by their first segments so rate limits on one
// game don't block others' unrelated endpoints.
func endpointKey(path string) string {
	path, _, _ = strings.Cut(path, "?")
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	// A game's endpoints are api/bot/game/<id>/<action>: grouped by action,
	// so that a 429 for chat does not stop moves (and lose games on time).
	if len(parts) >= 5 && parts[0] == "api" && parts[1] == "bot" && parts[2] == "game" && parts[3] != "stream" {
		return "api/bot/game/" + parts[4]
	}
	// One limit for every game's export, whichever game it was asked for.
	if len(parts) >= 2 && parts[0] == "game" && parts[1] == "export" {
		return "game/export"
	}
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return strings.Join(parts, "/")
}

func (c *Client) checkLimit(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.limitedUntil[endpointKey(path)]; ok && time.Now().Before(t) {
		return fmt.Errorf("%w for %s", ErrRateLimited, time.Until(t).Round(time.Second))
	}
	return nil
}

func (c *Client) setLimit(path string, d time.Duration) {
	c.mu.Lock()
	c.limitedUntil[endpointKey(path)] = time.Now().Add(d)
	c.mu.Unlock()
}

// retryAfter reads how long a 429 asks us to wait: the Retry-After header,
// else lichess's {"ratelimit":{"seconds":N}} body, else one minute.
func retryAfter(h http.Header, body []byte) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	var b struct {
		RateLimit struct {
			Seconds int `json:"seconds"`
		} `json:"ratelimit"`
	}
	if json.Unmarshal(body, &b) == nil && b.RateLimit.Seconds > 0 {
		return time.Duration(b.RateLimit.Seconds) * time.Second
	}
	return time.Minute
}

// challengeKey is the limit key shared by all challenge creations: lichess
// rate-limits challenges per account, not per opponent.
const challengeKey = "challenge/create"

// ChallengeLimitedUntil reports when a challenge rate limit expires (zero
// if none is in effect).
func (c *Client) ChallengeLimitedUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.limitedUntil[challengeKey]; time.Now().Before(t) {
		return t
	}
	return time.Time{}
}

// RateLimitedUntil returns the latest active back-off, for display.
func (c *Client) RateLimitedUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	var t time.Time
	for _, v := range c.limitedUntil {
		if v.After(t) && v.After(time.Now()) {
			t = v
		}
	}
	return t
}

func (c *Client) newRequest(ctx context.Context, method, rawURL string, body io.Reader, auth bool) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if auth && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

func (c *Client) do(ctx context.Context, method, path string, form url.Values, out any) error {
	return c.doAccept(ctx, method, path, form, out, "")
}

// doAccept is do with an Accept header, for the endpoints outside /api
// that answer a browser with a page and an API client with JSON.
func (c *Client) doAccept(ctx context.Context, method, path string, form url.Values, out any, accept string) error {
	return c.doWith(ctx, c.http, method, path, form, out, accept)
}

// doWith is doAccept through the HTTP client hc.
func (c *Client) doWith(ctx context.Context, hc *http.Client, method, path string, form url.Values, out any, accept string) error {
	if err := c.checkLimit(path); err != nil {
		return err
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := c.newRequest(ctx, method, c.base+strings.TrimPrefix(path, "/"), body, true)
	if err != nil {
		return err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	turn, err := c.turn(ctx, path)
	if err != nil {
		return err
	}
	// Again after the wait in the queue: another request to this endpoint
	// may have been told to back off meanwhile.
	if err := c.checkLimit(path); err != nil {
		turn.Done()
		return err
	}
	if turn != nil {
		turn.cacheable = method == http.MethodGet
	}
	resp, err := hc.Do(req)
	turn.done(err == nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		d := retryAfter(resp.Header, data)
		c.setLimit(path, d)
		return &HTTPError{Status: resp.StatusCode, Body: string(data), Path: path, RetryAfter: d}
	}
	if resp.StatusCode >= 300 {
		return &HTTPError{Status: resp.StatusCode, Body: string(data), Path: path}
	}
	if out != nil {
		if s, ok := out.(*string); ok {
			*s = string(data)
			return nil
		}
		return json.Unmarshal(data, out)
	}
	return nil
}

// Stream opens an NDJSON stream; each non-empty line is passed to fn. Empty
// keep-alive lines call fn with nil so callers can track liveness.
// It returns when the stream ends, ctx is cancelled, or idle elapses with no data.
func (c *Client) Stream(ctx context.Context, path string, idle time.Duration, fn func(line []byte) error) error {
	if err := c.checkLimit(path); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodGet, c.base+strings.TrimPrefix(path, "/"), nil, true)
	if err != nil {
		return err
	}
	turn, err := c.turn(ctx, path)
	if err != nil {
		return err
	}
	if err := c.checkLimit(path); err != nil {
		turn.Done()
		return err
	}
	// Watchdog: cancel the request if nothing (not even a keep-alive) arrives
	// for idle. It runs from before the request is sent: the stream client
	// has no timeout of its own, so a server that never answered would
	// otherwise hold the caller for good.
	var timedOut atomic.Bool
	watchdog := time.AfterFunc(idle, func() {
		timedOut.Store(true)
		cancel()
	})
	defer watchdog.Stop()
	if turn != nil {
		// Lists (api/bot/online) may come from a cache near us. The event and
		// game streams always come from lichess itself.
		turn.cacheable = !strings.HasPrefix(path, "api/stream/") && !strings.HasPrefix(path, "api/bot/game/stream/")
	}
	resp, err := c.stream.Do(req)
	turn.done(err == nil)
	if err != nil {
		if timedOut.Load() {
			return fmt.Errorf("%w: no answer for %s", ErrStreamIdle, idle)
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		he := &HTTPError{Status: resp.StatusCode, Body: string(b), Path: path}
		if resp.StatusCode == http.StatusTooManyRequests {
			he.RetryAfter = retryAfter(resp.Header, b)
			c.setLimit(path, he.RetryAfter)
		}
		return he
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		watchdog.Reset(idle)
		line := bytes.TrimSpace(sc.Bytes())
		var err error
		if len(line) == 0 {
			err = fn(nil)
		} else {
			err = fn(append([]byte(nil), line...))
		}
		if err != nil {
			return err
		}
	}
	if timedOut.Load() {
		return fmt.Errorf("%w: no data for %s", ErrStreamIdle, idle)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return io.EOF
}

// ErrStreamIdle means a stream sent nothing, not even keep-alives, for too long.
var ErrStreamIdle = errors.New("stream idle")

// ---- account ----

func (c *Client) Account(ctx context.Context) (*User, error) {
	var u User
	return &u, c.do(ctx, http.MethodGet, "api/account", nil, &u)
}

func (c *Client) UpgradeToBot(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "api/bot/account/upgrade", url.Values{}, nil)
}

func (c *Client) User(ctx context.Context, username string) (*User, error) {
	var u User
	return &u, c.do(ctx, http.MethodGet, "api/user/"+url.PathEscape(username), nil, &u)
}

func (c *Client) Playing(ctx context.Context) ([]GameEventInfo, error) {
	var r struct {
		NowPlaying []GameEventInfo `json:"nowPlaying"`
	}
	err := c.do(ctx, http.MethodGet, "api/account/playing", nil, &r)
	return r.NowPlaying, err
}

func (c *Client) OnlineBots(ctx context.Context, n int) ([]User, error) {
	var users []User
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := c.Stream(ctx, fmt.Sprintf("api/bot/online?nb=%d", n), 20*time.Second, func(line []byte) error {
		if line == nil {
			return nil
		}
		var u User
		if json.Unmarshal(line, &u) == nil {
			users = append(users, u)
		}
		return nil
	})
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return users, err
}

// ---- game actions ----

// Chat gives way to moves: see Background.
func (c *Client) Chat(ctx context.Context, gameID, room, text string) error {
	return c.do(Background(ctx), http.MethodPost, "api/bot/game/"+gameID+"/chat",
		url.Values{"room": {room}, "text": {text}}, nil)
}

func (c *Client) Abort(ctx context.Context, gameID string) error {
	return c.do(ctx, http.MethodPost, "api/bot/game/"+gameID+"/abort", url.Values{}, nil)
}

func (c *Client) Resign(ctx context.Context, gameID string) error {
	return c.do(ctx, http.MethodPost, "api/bot/game/"+gameID+"/resign", url.Values{}, nil)
}

func (c *Client) HandleDraw(ctx context.Context, gameID string, accept bool) error {
	return c.do(ctx, http.MethodPost, "api/bot/game/"+gameID+"/draw/"+yesNo(accept), url.Values{}, nil)
}

func (c *Client) HandleTakeback(ctx context.Context, gameID string, accept bool) error {
	return c.do(ctx, http.MethodPost, "api/bot/game/"+gameID+"/takeback/"+yesNo(accept), url.Values{}, nil)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// ExportPGN and ExportGameJSON go through doAccept like every other request,
// so a 429 for one export holds back the next ones.
func (c *Client) ExportPGN(ctx context.Context, gameID string) (string, error) {
	var pgn string
	err := c.doAccept(ctx, http.MethodGet, "game/export/"+url.PathEscape(gameID)+"?clocks=true&evals=false&opening=true", nil, &pgn, "application/x-chess-pgn")
	return pgn, err
}

// ExportGameJSON returns lichess's own record of a game as JSON: status,
// winner, moves (SAN), clocks per move (centiseconds), opening, and the
// server analysis when there is one.
func (c *Client) ExportGameJSON(ctx context.Context, gameID string) (json.RawMessage, error) {
	var b string
	err := c.doAccept(ctx, http.MethodGet, "game/export/"+url.PathEscape(gameID)+"?clocks=true&evals=true&opening=true&accuracy=true&division=true&literate=false", nil, &b, "application/json")
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(b)) {
		return nil, fmt.Errorf("game export: not JSON")
	}
	return json.RawMessage(b), nil
}

// ---- challenges ----

func (c *Client) AcceptChallenge(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "api/challenge/"+id+"/accept", url.Values{}, nil)
}

func (c *Client) DeclineChallenge(ctx context.Context, id, reason string) error {
	return c.do(ctx, http.MethodPost, "api/challenge/"+id+"/decline", url.Values{"reason": {reason}}, nil)
}

func (c *Client) CancelChallenge(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "api/challenge/"+id+"/cancel", url.Values{}, nil)
}

type ChallengeRequest struct {
	Username string `json:"username"`
	Rated    bool   `json:"rated"`
	Base     int    `json:"base"`      // seconds; 0 with Days>0 = correspondence
	Inc      int    `json:"increment"` // seconds
	Days     int    `json:"days"`
	Color    string `json:"color"`   // random|white|black
	Variant  string `json:"variant"` // standard, chess960, ...
}

func (c *Client) CreateChallenge(ctx context.Context, r ChallengeRequest) (*Challenge, error) {
	f := url.Values{
		"rated":   {fmt.Sprint(r.Rated)},
		"variant": {orDefault(r.Variant, "standard")},
		"color":   {orDefault(r.Color, "random")},
	}
	if r.Days > 0 {
		f.Set("days", fmt.Sprint(r.Days))
	} else {
		f.Set("clock.limit", fmt.Sprint(r.Base))
		f.Set("clock.increment", fmt.Sprint(r.Inc))
	}
	var resp struct {
		Challenge
		Inner *Challenge `json:"challenge"`
	}
	if err := c.checkLimit(challengeKey); err != nil {
		return nil, err
	}
	if err := c.do(ctx, http.MethodPost, "api/challenge/"+url.PathEscape(r.Username), f, &resp); err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusTooManyRequests {
			c.setLimit(challengeKey, he.RetryAfter)
		}
		return nil, err
	}
	if resp.Inner != nil {
		return resp.Inner, nil
	}
	return &resp.Challenge, nil
}

func (c *Client) ListChallenges(ctx context.Context) (in, out []Challenge, err error) {
	var r struct {
		In  []Challenge `json:"in"`
		Out []Challenge `json:"out"`
	}
	err = c.do(ctx, http.MethodGet, "api/challenge", nil, &r)
	return r.In, r.Out, err
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// ---- external move sources (absolute URLs) ----

// GetJSON fetches an absolute URL (explorer, tablebase, chessdb) with retries.
// The lichess token is attached only to lichess-owned hosts.
func (c *Client) GetJSON(ctx context.Context, rawURL string, retries int, out any) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	auth := strings.HasSuffix(u.Host, "lichess.org") || strings.HasSuffix(u.Host, "lichess.ovh")
	var last error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			}
		}
		req, err := c.newRequest(ctx, http.MethodGet, rawURL, nil, auth)
		if err != nil {
			return err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			last = err
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return &HTTPError{Status: 404, Body: string(b), Path: u.Path}
		}
		if resp.StatusCode >= 300 {
			last = &HTTPError{Status: resp.StatusCode, Body: string(b), Path: u.Path}
			if resp.StatusCode == http.StatusTooManyRequests {
				return last
			}
			continue
		}
		return json.Unmarshal(b, out)
	}
	return last
}

func (c *Client) ClaimVictory(ctx context.Context, gameID string) error {
	return c.do(ctx, http.MethodPost, "api/bot/game/"+gameID+"/claim-victory", url.Values{}, nil)
}
