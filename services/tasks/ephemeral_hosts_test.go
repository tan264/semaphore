package tasks

import (
	"os"
	"strings"
	"testing"

	"github.com/semaphoreui/semaphore/db"
	"gopkg.in/yaml.v3"
)

func TestEphemeralHostStorePutTakeDelete(t *testing.T) {
	var store ephemeralHostStore

	hosts := []db.EphemeralHost{
		{Host: "10.0.0.1", Username: "ubuntu", Password: "secret-password-1"},
	}
	store.Put(42, hosts)

	taken := store.Take(42)
	if len(taken) != 1 || string(taken[0].Password) != "secret-password-1" {
		t.Fatalf("unexpected taken entries: %+v", taken)
	}
	if string(taken[0].BecomePassword) != "secret-password-1" {
		t.Fatalf("expected become password fallback, got %q", string(taken[0].BecomePassword))
	}

	// Second take must return nil (already removed).
	if second := store.Take(42); second != nil {
		t.Fatalf("expected nil on second Take, got %+v", second)
	}

	// Zeroing must wipe password bytes in-place.
	pwSlice := taken[0].Password
	zeroEphemeralHostEntries(taken)
	for i, b := range pwSlice {
		if b != 0 {
			t.Fatalf("expected byte %d to be zeroed, got %d", i, b)
		}
	}

	// Delete removes entry cleanly.
	store.Put(99, hosts)
	store.Delete(99)
	if remaining := store.Take(99); remaining != nil {
		t.Fatalf("expected nil after Delete, got %+v", remaining)
	}
}

func TestBuildSecretReplacerAndTaskRunnerRedact(t *testing.T) {
	hosts := []db.EphemeralHost{
		{Host: "10.0.0.1", Username: "u1", Password: "abc", BecomePassword: "abcdef"},
		{Host: "10.0.0.2", Username: "u2", Password: "p@ss#123!"},
	}

	replacer := buildSecretReplacer(hosts)
	if replacer == nil {
		t.Fatalf("expected non-nil replacer")
	}

	runner := &TaskRunner{}
	runner.SetSecretReplacer(replacer)

	raw := `msg: "ssh=abc become=abcdef other=p@ss#123!"`
	redacted := runner.redactLog(raw)

	if strings.Contains(redacted, "abc") || strings.Contains(redacted, "def") || strings.Contains(redacted, "p@ss#123!") {
		t.Fatalf("redacted log still contains secret material: %q", redacted)
	}
	if redacted != `msg: "ssh=*** become=*** other=***"` {
		t.Fatalf("unexpected redacted output: %q", redacted)
	}

	runner.SetSecretReplacer(nil)
	if runner.redactLog(raw) != raw {
		t.Fatalf("expected unredacted output after clearing replacer")
	}
}

func TestWriteAndSecureRemoveEphemeralInventoryFile(t *testing.T) {
	port := 2222
	entries := toEphemeralHostEntries([]db.EphemeralHost{
		{
			Host:     "10.1.2.3",
			Username: "admin",
			Password: `p"a's$s# with spaces`,
			Port:     &port,
		},
		{
			Host:           "10.1.2.4",
			Username:       "root",
			Password:       "sshPass",
			BecomePassword: "sudoPass",
		},
	})
	defer zeroEphemeralHostEntries(entries)

	path, err := writeEphemeralInventoryFile(t.TempDir(), 101, entries)
	if err != nil {
		t.Fatalf("writeEphemeralInventoryFile failed: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read generated inventory: %v", err)
	}

	var parsed struct {
		All struct {
			Hosts map[string]map[string]any `yaml:"hosts"`
		} `yaml:"all"`
	}
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("generated inventory is not valid YAML: %v\n%s", err, string(raw))
	}

	h1 := parsed.All.Hosts["10.1.2.3"]
	if h1["ansible_password"] != `p"a's$s# with spaces` {
		t.Fatalf("special characters in password corrupted: %q", h1["ansible_password"])
	}
	if h1["ansible_become_password"] != `p"a's$s# with spaces` {
		t.Fatalf("become_password fallback mismatch: %q", h1["ansible_become_password"])
	}
	if h1["ansible_port"] != 2222 {
		t.Fatalf("expected port 2222, got %v", h1["ansible_port"])
	}

	h2 := parsed.All.Hosts["10.1.2.4"]
	if h2["ansible_become_password"] != "sudoPass" {
		t.Fatalf("expected explicit become_password 'sudoPass', got %v", h2["ansible_become_password"])
	}
	if _, hasPort := h2["ansible_port"]; hasPort {
		t.Fatalf("expected no ansible_port for host without port")
	}

	if err := secureRemoveFile(path); err != nil {
		t.Fatalf("secureRemoveFile failed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected inventory file to be removed, stat err=%v", err)
	}
}
