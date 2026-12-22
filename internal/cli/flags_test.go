package cli

import (
	"bytes"
	"os"
	"testing"
)

func TestDashPrefixedPatternRejected(t *testing.T) {
	writeCLITestProject(t)
	var out, errOut bytes.Buffer
	code := Run([]string{"analyze", "--", "-exec=./pwn.sh"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, want 2; stderr=%s", code, errOut.String())
	}
	if got, want := errOut.String(), "pattern must not start with '-'\n"; got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
}

func TestDashPrefixedConfigSourceRejectedWithExitTwo(t *testing.T) {
	writeCLITestProject(t)
	if err := os.WriteFile("crap4go.yaml", []byte(`version: 1
sources: ["-exec=./pwn.sh"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "analyze"} {
		t.Run(command, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run([]string{command, "--format", "json"}, &out, &errOut)
			if code != 2 {
				t.Fatalf("code = %d, want 2; stderr=%s", code, errOut.String())
			}
		})
	}
}
