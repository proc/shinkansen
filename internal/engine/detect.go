package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Detection is what Detect learns about an engine binary.
type Detection struct {
	Path     string `json:"path"`
	Dir      string `json:"dir"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"` // uci|xboard
	ID       string `json:"id"`       // the engine's self-reported name
}

// Detect starts the binary and works out whether it speaks UCI or XBoard.
func Detect(path string) (*Detection, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("that is a directory, not an engine binary")
	}
	if st.Mode()&0o111 == 0 {
		return nil, errors.New("file is not executable (chmod +x it first)")
	}
	d := &Detection{Path: abs, Dir: filepath.Dir(abs), Name: filepath.Base(abs)}
	if id, ok := probeProtocol(abs, d.Dir, []string{"uci"}, func(l string) (string, bool, bool) {
		if strings.HasPrefix(l, "id name ") {
			return strings.TrimSpace(strings.TrimPrefix(l, "id name ")), false, true
		}
		return "", l == "uciok", false
	}); ok {
		d.Protocol, d.ID = "uci", id
		return d, nil
	}
	if id, ok := probeProtocol(abs, d.Dir, []string{"xboard", "protover 2"}, func(l string) (string, bool, bool) {
		if !strings.HasPrefix(l, "feature ") {
			return "", false, false
		}
		var name string
		for _, m := range featureRe.FindAllStringSubmatch(l, -1) {
			if m[1] == "myname" {
				name = strings.Trim(m[2], `"`)
			}
		}
		return name, strings.Contains(l, "done=1"), name != ""
	}); ok {
		d.Protocol, d.ID = "xboard", id
		return d, nil
	}
	return nil, fmt.Errorf("%s did not answer as a UCI or XBoard engine", d.Name)
}

// probeProtocol sends cmds and feeds output to match, which returns a
// possible engine name, whether the handshake finished, and whether the
// name is valid. It reports success once the handshake finishes.
func probeProtocol(path, dir string, cmds []string, match func(string) (string, bool, bool)) (string, bool) {
	p, err := startProcess(path, nil, dir, true, func(string, ...any) {})
	if err != nil {
		return "", false
	}
	defer p.kill(500 * time.Millisecond)
	lines := make(chan string, 256)
	p.setHandler(func(l string) {
		select {
		case lines <- l:
		default:
		}
	})
	for _, c := range cmds {
		if p.send(c) != nil {
			return "", false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	name := ""
	for {
		select {
		case l := <-lines:
			n, done, ok := match(strings.TrimSpace(l))
			if ok {
				name = n
			}
			if done {
				_ = p.send("quit")
				return name, true
			}
		case <-p.done:
			return "", false
		case <-ctx.Done():
			// Old XBoard engines never send done=1; a name is enough.
			return name, name != ""
		}
	}
}
