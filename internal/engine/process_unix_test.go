//go:build unix

package engine

import (
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// An engine run through a wrapper script is the script's child. Killing the
// engine must end that child too, not leave it running.
func TestKillReachesWrappedEngine(t *testing.T) {
	// The "wrapper" starts a child that ignores its input and never exits,
	// says its pid, and waits for it.
	p, err := startProcess("/bin/sh", []string{"-c", "sleep 300 & echo $!; wait"}, "", true, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	pidCh := make(chan int, 1)
	p.setHandler(func(l string) {
		if n, err := strconv.Atoi(strings.TrimSpace(l)); err == nil {
			select {
			case pidCh <- n:
			default:
			}
		}
	})
	var child int
	select {
	case child = <-pidCh:
	case <-time.After(5 * time.Second):
		p.kill(0)
		t.Fatal("the wrapper did not report its child")
	}
	start := time.Now()
	p.kill(50 * time.Millisecond)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("kill took %v: it waited for the child to close the pipe", d)
	}
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(child, 0) == nil {
		if time.Now().After(deadline) {
			_ = syscall.Kill(child, syscall.SIGKILL)
			t.Fatalf("the wrapper's child (pid %d) outlived the kill", child)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
