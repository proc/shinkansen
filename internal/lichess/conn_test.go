package lichess

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// deadProxy passes connections on to a server until kill, which silences
// those open then without closing them, as a network fault does.
type deadProxy struct {
	net.Listener
	epoch atomic.Int32
	conns atomic.Int32
}

func (p *deadProxy) kill() { p.epoch.Add(1) }

func (p *deadProxy) serve(to string) {
	for {
		a, err := p.Accept()
		if err != nil {
			return
		}
		b, err := net.Dial("tcp", to)
		if err != nil {
			a.Close()
			continue
		}
		p.conns.Add(1)
		epoch := p.epoch.Load()
		pipe := func(dst, src net.Conn) {
			defer dst.Close()
			buf := make([]byte, 32<<10)
			for {
				n, err := src.Read(buf)
				if err != nil {
					return
				}
				if p.epoch.Load() == epoch {
					_, _ = dst.Write(buf[:n])
				}
			}
		}
		go pipe(a, b)
		go pipe(b, a)
	}
}

// proxied starts an HTTP/2 server behind a deadProxy, and a client for it.
func proxied(t *testing.T, h http.HandlerFunc) (*deadProxy, *Client) {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &deadProxy{Listener: ln}
	go p.serve(srv.Listener.Addr().String())
	oldNew, oldShared := newTransport, sharedTransport
	newTransport = func() *http.Transport {
		tr := oldNew()
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		return tr
	}
	sharedTransport = newTransport()
	t.Cleanup(func() {
		sharedTransport.CloseIdleConnections()
		newTransport, sharedTransport = oldNew, oldShared
		ln.Close()
		srv.CloseClientConnections()
		srv.Close()
	})
	return p, New("https://"+ln.Addr().String(), "tok")
}

func play(c *Client, move string) (resent int, took time.Duration, err error) {
	tk := &Ticket{}
	start := time.Now()
	err = c.MakeMove(tk.With(context.Background()), "g", move, false)
	return tk.Resent, time.Since(start), err
}

// The rwC3hJPM loss: the connection goes dead before a move is sent.
func TestMoveSurvivesDeadConnection(t *testing.T) {
	var got atomic.Int32
	p, c := proxied(t, func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("served over %s, want HTTP/2", r.Proto)
		}
		got.Add(1)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	if n, _, err := play(c, "e2e4"); err != nil || n != 0 {
		t.Fatalf("live connection: resent %d, err %v", n, err)
	}
	p.kill()
	from := time.Now()
	n, took, err := play(c, "d1f1")
	if err != nil || n != 1 || took > resendAfter+time.Second {
		t.Fatalf("dead connection: resent %d in %v, err %v", n, took, err)
	}
	if got.Load() != 2 {
		t.Fatalf("server got %d moves, want 2", got.Load())
	}
	var fresh int
	for _, r := range RequestsBetween(from, time.Now(), 0) {
		if r.NewConn && r.Status == 200 {
			fresh++
		}
	}
	if fresh != 1 {
		t.Fatalf("request log shows %d resent moves, want 1", fresh)
	}
}

// Streams on a dead connection end quickly, so that they reconnect.
func TestDeadStreamEnds(t *testing.T) {
	p, c := proxied(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "{}\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	open := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		ended <- c.Stream(context.Background(), "api/stream/event", 30*time.Second, func([]byte) error {
			close(open)
			return nil
		})
	}()
	<-open
	// A live but silent stream answers the pings and stays.
	select {
	case err := <-ended:
		t.Fatalf("live stream ended: %v", err)
	case <-time.After(connQuiet + connPingWait + time.Second):
	}
	p.kill()
	start := time.Now()
	select {
	case err := <-ended:
		t.Logf("ended after %v: %v", time.Since(start), err)
	case <-time.After(connQuiet + connPingWait + 2*time.Second):
		t.Fatal("stream on a dead connection did not end")
	}
}

// slowThen is a server whose first answer takes d; later ones are status.
func slowThen(t *testing.T, d time.Duration, status int) (*Client, *atomic.Int32) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			select {
			case <-time.After(d):
			case <-r.Context().Done():
			}
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":"Not your turn"}`)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "tok"), &n
}

func TestResentMoveRefused(t *testing.T) {
	// The first copy did arrive and says so just after the second is refused.
	c, _ := slowThen(t, resendAfter+200*time.Millisecond, 400)
	if n, _, err := play(c, "e2e4"); err != nil || n != 1 {
		t.Errorf("first copy taken: resent %d, err %v", n, err)
	}
	// It never answers: the refusal is reported, and no more copies go out.
	c, hits := slowThen(t, time.Minute, 400)
	n, took, err := play(c, "e2e4")
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 400 || n != 1 || hits.Load() != 2 {
		t.Errorf("no answer: resent %d, %d requests, err %v", n, hits.Load(), err)
	}
	if took > resendAfter+resendGrace+500*time.Millisecond {
		t.Errorf("took %v", took)
	}
}

func TestMoveSentOnce(t *testing.T) {
	// A drop could be played twice, so it is never sent again.
	c, hits := slowThen(t, resendAfter+500*time.Millisecond, 200)
	if n, _, err := play(c, "P@e4"); err != nil || n != 0 || hits.Load() != 1 {
		t.Errorf("drop: resent %d, %d requests, err %v", n, hits.Load(), err)
	}
	// While lichess holds requests, a slow answer is normal.
	c, hits = slowThen(t, resendAfter+500*time.Millisecond, 200)
	c.gate.mu.Lock()
	c.gate.throttled, c.gate.credit, c.gate.creditAt = true, 0, time.Now()
	c.gate.mu.Unlock()
	if n, _, err := play(c, "e2e4"); err != nil || n != 0 || hits.Load() != 1 {
		t.Errorf("held: resent %d, %d requests, err %v", n, hits.Load(), err)
	}
	// A refusal without any copy out is final at once.
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { w.WriteHeader(400) })
	}))
	defer srv.Close()
	if n, took, err := play(New(srv.URL, "tok"), "e2e5"); err == nil || n != 0 || took > 300*time.Millisecond {
		t.Errorf("illegal: resent %d in %v, err %v", n, took, err)
	}
}
