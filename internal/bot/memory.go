package bot

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// availableMemory returns the memory the system could hand out now without
// swapping, in bytes; ok is false when it cannot tell.
func availableMemory() (n uint64, ok bool) {
	switch runtime.GOOS {
	case "linux":
		f, err := os.Open("/proc/meminfo")
		if err != nil {
			return 0, false
		}
		defer f.Close()
		return parseMeminfo(f)
	case "darwin":
		out, err := exec.Command("vm_stat").Output()
		if err != nil {
			return 0, false
		}
		return parseVMStat(out)
	}
	return 0, false
}

// parseMeminfo reads MemAvailable from /proc/meminfo.
func parseMeminfo(r io.Reader) (uint64, bool) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "MemAvailable:" {
			kb, err := strconv.ParseUint(f[1], 10, 64)
			return kb * 1024, err == nil
		}
	}
	return 0, false
}

var (
	vmPageSize = regexp.MustCompile(`page size of (\d+) bytes`)
	vmPages    = regexp.MustCompile(`(?m)^Pages (free|inactive|speculative):\s+(\d+)\.`)
)

// parseVMStat adds up macOS's free, inactive and speculative pages: memory
// that can be handed out without swapping.
func parseVMStat(out []byte) (uint64, bool) {
	m := vmPageSize.FindSubmatch(out)
	if m == nil {
		return 0, false
	}
	page, _ := strconv.ParseUint(string(m[1]), 10, 64)
	var pages uint64
	found := false
	for _, p := range vmPages.FindAllSubmatch(out, -1) {
		n, _ := strconv.ParseUint(string(bytes.TrimSpace(p[2])), 10, 64)
		pages += n
		found = true
	}
	return pages * page, found && page > 0
}

// soloHashMB picks the hash size, in MB, for a bot playing solo: the
// biggest of 3072, 2048 and 1024 that leaves at least half the available
// memory free with every one of its games (concurrency) holding a table.
// Unknown memory gives 1024.
func soloHashMB(available uint64, known bool, concurrency int) int {
	if !known {
		return 1024
	}
	concurrency = max(concurrency, 1)
	const mb = 1 << 20
	for _, h := range []int{3072, 2048} {
		if uint64(h)*mb*2*uint64(concurrency) <= available {
			return h
		}
	}
	return 1024
}
