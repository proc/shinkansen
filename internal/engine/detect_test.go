package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	xb := filepath.Join(dir, "fakexb")
	script := "#!/bin/sh\nwhile read l; do case \"$l\" in \"protover 2\") echo 'feature myname=\"Fake XB 1.0\" setboard=1 done=1';; quit) exit 0;; esac; done\n"
	if err := os.WriteFile(xb, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := Detect(xb)
	if err != nil || d.Protocol != "xboard" || d.ID != "Fake XB 1.0" || d.Dir != dir || d.Name != "fakexb" {
		t.Fatalf("xboard: %+v %v", d, err)
	}

	if _, err := Detect("/usr/bin/true"); err == nil {
		t.Error("true detected as an engine")
	}
	if _, err := Detect(dir); err == nil {
		t.Error("directory accepted")
	}
	plain := filepath.Join(dir, "notexec")
	_ = os.WriteFile(plain, []byte("x"), 0o644)
	if _, err := Detect(plain); err == nil {
		t.Error("non-executable accepted")
	}

	if sf, err := exec.LookPath("stockfish"); err == nil {
		d, err := Detect(sf)
		if err != nil || d.Protocol != "uci" || d.ID == "" {
			t.Fatalf("stockfish: %+v %v", d, err)
		}
		t.Logf("stockfish detected as %q in %s", d.ID, d.Dir)
	}
}
