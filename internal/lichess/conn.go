package lichess

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// All bots' requests and streams share a few HTTP/2 connections. One that
// goes silent without closing holds everything on it: game rwC3hJPM was lost
// on time with 30 s left because a move waited 15 s for an answer and its
// retry then went out on the same dead connection. So quiet connections are
// checked, and a move that gets no answer is sent again on a new one.
const (
	// connQuiet is how long a connection may bring nothing before it is
	// pinged, and connPingWait how long the answer may take before it is
	// closed, which fails its requests and makes its streams reconnect.
	connQuiet    = 3 * time.Second
	connPingWait = 3 * time.Second

	// resendAfter is how long a move may go unanswered before it is sent
	// again, resendAfterHeld the same while lichess holds requests, when a
	// slow answer is normal and a second copy uses up the allowance. The wait
	// doubles each time, up to resendMax copies.
	resendAfter     = time.Second
	resendAfterHeld = 2500 * time.Millisecond
	resendMax       = 3
	// resendGrace is how long, after a copy is refused, another may still
	// report that lichess took the move.
	resendGrace = 500 * time.Millisecond
)

// newTransport makes a transport with connections of its own.
var newTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: connQuiet, PingTimeout: connPingWait}
	return t
}

// sharedTransport carries every client's requests, except resent moves.
var sharedTransport = newTransport()

// MakeMove plays a move. If no answer comes it sends the move again, each
// time on a new connection, and takes the first copy lichess accepts. The
// context's ticket counts the copies in Resent: when there are any, a refusal
// may only mean that an earlier copy arrived.
//
// A second copy cannot be played as another move: the piece has left its
// square. Drops ("P@e4") could be, so they are sent once.
func (c *Client) MakeMove(ctx context.Context, gameID, move string, offerDraw bool) error {
	p := "api/bot/game/" + gameID + "/move/" + move
	if offerDraw {
		p += "?offeringDraw=true"
	}
	ticket, _ := ctx.Value(ctxTicket).(*Ticket)
	ctx, cancel := context.WithCancel(ctx) // ends the copies still waiting
	defer cancel()

	answers := make(chan error, 1+resendMax)
	waiting := 0
	send := func(hc *http.Client, after func()) {
		waiting++
		go func() {
			answers <- c.doWith(ctx, hc, http.MethodPost, p, url.Values{}, nil, "")
			after()
		}()
	}
	send(c.http, func() {})

	wait := resendAfter
	if c.Throttled() {
		wait = resendAfterHeld
	}
	resend := time.NewTimer(wait)
	defer resend.Stop()
	left := resendMax
	if strings.Contains(move, "@") {
		left = 0
	}
	var grace <-chan time.Time
	var refused, failed error
	for {
		select {
		case err := <-answers:
			waiting--
			var he *HTTPError
			switch {
			case err == nil:
				return nil
			case errors.As(err, &he) && he.Status >= 400 && he.Status < 500 && he.Status != http.StatusTooManyRequests:
				refused = err
				left = 0
				if grace == nil {
					grace = time.After(resendGrace)
				}
			default:
				failed = err
			}
			if waiting == 0 {
				if refused != nil {
					return refused
				}
				return failed
			}
		case <-grace:
			return refused
		case <-resend.C:
			if left == 0 {
				continue
			}
			left--
			if ticket != nil {
				ticket.Resent++
			}
			tr := newTransport()
			send(&http.Client{
				Timeout:   c.http.Timeout,
				Transport: &loggingTransport{base: tr, label: &c.label, newConn: true},
			}, tr.CloseIdleConnections)
			wait *= 2
			resend.Reset(wait)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
