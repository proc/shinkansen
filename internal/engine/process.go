package engine

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var ErrEngineDied = errors.New("engine process exited")

// process wraps an engine subprocess. A single reader goroutine consumes
// stdout so a pondering engine never blocks on a full pipe; protocol code
// installs a line handler to route output.
type process struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	log   Logger

	wmu sync.Mutex

	mu      sync.Mutex
	handler func(line string)
	done    chan struct{}
}

func startProcess(path string, args []string, dir string, silenceStderr bool, log Logger) (*process, error) {
	cmd := exec.Command(path, args...)
	cmd.Dir = dir
	ownGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start engine: %w", err)
	}
	p := &process{cmd: cmd, stdin: stdin, log: log, done: make(chan struct{})}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			p.mu.Lock()
			h := p.handler
			p.mu.Unlock()
			if h != nil {
				h(line)
			}
		}
		_ = cmd.Wait()
		close(p.done)
	}()
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if !silenceStderr {
				log("engine stderr: %s", sc.Text())
			}
		}
	}()
	return p, nil
}

func (p *process) setHandler(h func(string)) {
	p.mu.Lock()
	p.handler = h
	p.mu.Unlock()
}

func (p *process) send(cmd string) error {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	select {
	case <-p.done:
		return ErrEngineDied
	default:
	}
	_, err := io.WriteString(p.stdin, cmd+"\n")
	return err
}

func (p *process) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// waitLine waits for a line on ch matching pred, until timeout or ctx end.
func waitLine(ctx context.Context, done <-chan struct{}, ch <-chan string, timeout time.Duration, pred func(string) bool) (string, error) {
	var t <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		t = timer.C
	}
	for {
		select {
		case l := <-ch:
			if pred(l) {
				return l, nil
			}
		case <-done:
			return "", ErrEngineDied
		case <-ctx.Done():
			return "", ctx.Err()
		case <-t:
			return "", errors.New("timed out waiting for engine")
		}
	}
}

func (p *process) kill(grace time.Duration) {
	_ = p.stdin.Close()
	select {
	case <-p.done:
	case <-time.After(grace):
		killGroup(p.cmd)
		// Not forever: a child of the engine (a wrapper script's) can keep
		// the pipe open after the engine itself is gone.
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
		}
	}
}
