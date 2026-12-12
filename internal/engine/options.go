package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/config"
)

// OptionList is what an engine advertises, for the options editor.
type OptionList struct {
	Name     string   `json:"name"`
	Protocol string   `json:"protocol"`
	Path     string   `json:"path"`
	Options  []Option `json:"options"`
}

var (
	optCacheMu sync.Mutex
	optCache   = map[string]*OptionList{}
)

// ListOptions starts the engine just long enough to read its options. The
// configured option values are not applied, so defaults are the engine's
// own. Results are cached per binary (path, size, mtime) and arguments.
func ListOptions(cfg config.EngineConfig) (*OptionList, error) {
	if cfg.Protocol == "homemade" {
		return &OptionList{Name: cfg.Name, Protocol: "homemade", Options: []Option{}}, nil
	}
	path, err := filepath.Abs(ResolvePath(cfg))
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("engine binary: %w", err)
	}
	key := strings.Join([]string{cfg.Protocol, path, fmt.Sprint(st.Size()), st.ModTime().Format(time.RFC3339Nano),
		strings.Join(commandLineArgs(cfg.EngineOptions), " ")}, "|")
	optCacheMu.Lock()
	if l, ok := optCache[key]; ok {
		optCacheMu.Unlock()
		return l, nil
	}
	optCacheMu.Unlock()

	bare := cfg
	bare.UCIOptions, bare.XBoardOptions, bare.Ponder = nil, nil, false
	e, err := New(bare, nil)
	if err != nil {
		return nil, err
	}
	defer e.Quit()
	l := &OptionList{Name: e.Name(), Protocol: e.Protocol(), Path: path, Options: e.Options()}
	if l.Options == nil {
		l.Options = []Option{}
	}
	optCacheMu.Lock()
	optCache[key] = l
	optCacheMu.Unlock()
	return l, nil
}

// ManagedOptions are set by the bot itself per game, so the editor shows
// them as read-only. Ponder is driven by engine.ponder.
var ManagedOptions = []string{"UCI_Chess960", "UCI_Variant", "UCI_AnalyseMode", "UCI_Opponent", "UCI_RatingAdv", "UCI_EngineAbout"}

func init() { sort.Strings(ManagedOptions) }
