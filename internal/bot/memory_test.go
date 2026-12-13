package bot

import (
	"strings"
	"testing"
)

func TestParseVMStat(t *testing.T) {
	out := `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               10000.
Pages active:                            500000.
Pages inactive:                           20000.
Pages speculative:                         1000.
Pages throttled:                              0.
`
	n, ok := parseVMStat([]byte(out))
	if !ok || n != 31000*16384 {
		t.Fatalf("got %d %v", n, ok)
	}
	if _, ok := parseVMStat([]byte("nonsense")); ok {
		t.Fatal("parsed nonsense")
	}
}

func TestParseMeminfo(t *testing.T) {
	n, ok := parseMeminfo(strings.NewReader("MemTotal: 16000000 kB\nMemFree: 1000 kB\nMemAvailable: 8000000 kB\n"))
	if !ok || n != 8000000*1024 {
		t.Fatalf("got %d %v", n, ok)
	}
}

func TestSoloHashMB(t *testing.T) {
	const gb = 1 << 30
	cases := []struct {
		avail uint64
		known bool
		conc  int
		want  int
	}{
		{32 * gb, true, 1, 3072},
		{6 * gb, true, 1, 3072},
		{5 * gb, true, 1, 2048},
		{4 * gb, true, 1, 2048},
		{3 * gb, true, 1, 1024},
		{12 * gb, true, 2, 3072},
		{10 * gb, true, 2, 2048},
		{64 * gb, false, 1, 1024},
		{1 * gb, true, 0, 1024},
	}
	for _, c := range cases {
		if got := soloHashMB(c.avail, c.known, c.conc); got != c.want {
			t.Errorf("soloHashMB(%d GB, %v, %d) = %d, want %d", c.avail/gb, c.known, c.conc, got, c.want)
		}
	}
}
