package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestInitRefusesOverwriteAndForceOverwrites(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	const custom = "threshold: 99\n"
	if err := os.WriteFile("crap4go.yaml", []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, &out, &errOut); code != 2 {
		t.Fatalf("init code = %d, want 2; stderr=%s", code, errOut.String())
	}
	data, err := os.ReadFile("crap4go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != custom {
		t.Fatalf("init without force changed config: %q", data)
	}

	out.Reset()
	errOut.Reset()
	if code := Run([]string{"init", "--force"}, &out, &errOut); code != 0 {
		t.Fatalf("init --force code = %d, stderr=%s", code, errOut.String())
	}
	data, err = os.ReadFile("crap4go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == custom || !strings.Contains(string(data), "threshold: 30") {
		t.Fatalf("init --force did not overwrite config: %q", data)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "threshold:") {
			t.Fatalf("generated config contains deprecated top-level threshold: %q", line)
		}
	}
}

func TestInitRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	for _, command := range []string{"init", "init --force"} {
		t.Run(command, func(t *testing.T) {
			for _, tt := range []struct {
				name   string
				target string
			}{
				{name: "existing", target: "existing.yaml"},
				{name: "dangling", target: "missing.yaml"},
			} {
				t.Run(tt.name, func(t *testing.T) {
					args := []string{"init"}
					if command == "init --force" {
						args = append(args, "--force")
					}
					testInitRefusesSymlink(t, args, tt.name, tt.target)
				})
			}
		})
	}
}

func testInitRefusesSymlink(t *testing.T, args []string, name, target string) {
	t.Helper()
	if name == "existing" {
		if err := os.WriteFile(target, []byte("keep: true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(target, "crap4go.yaml"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var out, errOut bytes.Buffer
	if code := Run(args, &out, &errOut); code != 2 {
		t.Fatalf("init code = %d, want 2; args=%v stderr=%s", code, args, errOut.String())
	}
	if name == "existing" {
		data, readErr := os.ReadFile(target)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(data) != "keep: true\n" {
			t.Fatalf("symlink target changed: %q", data)
		}
	}
	_ = os.Remove("crap4go.yaml")
}
