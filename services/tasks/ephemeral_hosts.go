package tasks

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/semaphoreui/semaphore/db"
	"gopkg.in/yaml.v3"
)

// ephemeralHostEntry stores per-host credentials as byte slices in RAM so
// sensitive material can be explicitly zeroed on take/delete/cleanup.
type ephemeralHostEntry struct {
	Host           string
	Username       string
	Password       []byte
	Port           *int
	BecomePassword []byte
}

func (e *ephemeralHostEntry) zero() {
	for i := range e.Password {
		e.Password[i] = 0
	}
	e.Password = nil
	for i := range e.BecomePassword {
		e.BecomePassword[i] = 0
	}
	e.BecomePassword = nil
}

func toEphemeralHostEntries(hosts []db.EphemeralHost) []ephemeralHostEntry {
	entries := make([]ephemeralHostEntry, len(hosts))
	for i, h := range hosts {
		var portCopy *int
		if h.Port != nil {
			p := *h.Port
			portCopy = &p
		}
		entries[i] = ephemeralHostEntry{
			Host:           h.Host,
			Username:       h.Username,
			Password:       []byte(h.Password),
			Port:           portCopy,
			BecomePassword: []byte(h.EffectiveBecomePassword()),
		}
	}
	return entries
}

func zeroEphemeralHostEntries(entries []ephemeralHostEntry) {
	for i := range entries {
		entries[i].zero()
	}
}

// ephemeralHostStore is a pure in-memory store keyed by task ID.
// Credentials never touch the database and are wiped from memory once taken
// or deleted.
type ephemeralHostStore struct {
	m sync.Map // map[int][]ephemeralHostEntry
}

func (s *ephemeralHostStore) Put(taskID int, hosts []db.EphemeralHost) {
	if len(hosts) == 0 {
		return
	}
	s.m.Store(taskID, toEphemeralHostEntries(hosts))
}

// Take retrieves and removes the credentials for taskID from the store.
// Caller is responsible for calling zeroEphemeralHostEntries once done.
func (s *ephemeralHostStore) Take(taskID int) []ephemeralHostEntry {
	val, ok := s.m.LoadAndDelete(taskID)
	if !ok {
		return nil
	}
	entries, _ := val.([]ephemeralHostEntry)
	return entries
}

// Delete removes and zeroes any remaining credentials for taskID.
func (s *ephemeralHostStore) Delete(taskID int) {
	val, ok := s.m.LoadAndDelete(taskID)
	if !ok {
		return
	}
	if entries, ok := val.([]ephemeralHostEntry); ok {
		zeroEphemeralHostEntries(entries)
	}
}

// buildSecretReplacer builds a strings.Replacer that masks all non-empty
// password and become_password values with "***". Longer secrets are ordered
// first so a shorter password that is a substring of a longer one does not
// leave unmasked remnants.
func buildSecretReplacer(hosts []db.EphemeralHost) *strings.Replacer {
	uniq := make(map[string]struct{}, len(hosts)*2)
	for _, h := range hosts {
		if h.Password != "" {
			uniq[h.Password] = struct{}{}
		}
		if h.BecomePassword != "" {
			uniq[h.BecomePassword] = struct{}{}
		}
	}
	if len(uniq) == 0 {
		return nil
	}

	secrets := make([]string, 0, len(uniq))
	for s := range uniq {
		secrets = append(secrets, s)
	}
	sort.Slice(secrets, func(i, j int) bool {
		if len(secrets[i]) != len(secrets[j]) {
			return len(secrets[i]) > len(secrets[j])
		}
		return secrets[i] < secrets[j]
	})

	pairs := make([]string, 0, len(secrets)*2)
	for _, s := range secrets {
		pairs = append(pairs, s, "***")
	}
	return strings.NewReplacer(pairs...)
}

// ephemeralInventoryDir returns /dev/shm when available (Linux/Docker tmpfs RAM disk)
// and falls back to os.TempDir() on platforms without /dev/shm (e.g. Windows dev).
func ephemeralInventoryDir() (dir string, isTmpfs bool) {
	if info, err := os.Stat("/dev/shm"); err == nil && info.IsDir() {
		return "/dev/shm", true
	}
	return os.TempDir(), false
}

// writeEphemeralInventoryFile writes an Ansible YAML inventory file with mode 0600
// into baseDir (typically /dev/shm). Using YAML ensures arbitrary password
// characters (quotes, spaces, #, $, etc.) are safely escaped.
func writeEphemeralInventoryFile(baseDir string, taskID int, entries []ephemeralHostEntry) (string, error) {
	hostsMap := make(map[string]map[string]any, len(entries))
	for _, e := range entries {
		vars := map[string]any{
			"ansible_host":            e.Host,
			"ansible_user":            e.Username,
			"ansible_password":        string(e.Password),
			"ansible_become_password": string(e.BecomePassword),
		}
		if e.Port != nil {
			vars["ansible_port"] = *e.Port
		}
		hostsMap[e.Host] = vars
	}

	doc := map[string]any{
		"all": map[string]any{
			"hosts": hostsMap,
		},
	}

	content, err := yaml.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("failed to marshal ephemeral inventory: %w", err)
	}
	defer func() {
		for i := range content {
			content[i] = 0
		}
	}()

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", fmt.Errorf("failed to generate random suffix: %w", err)
	}

	filename := fmt.Sprintf("semaphore_ephemeral_%d_%s.yml", taskID, hex.EncodeToString(rnd[:]))
	fullPath := filepath.Join(baseDir, filename)

	f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("failed to create ephemeral inventory file: %w", err)
	}

	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = secureRemoveFile(fullPath)
		return "", fmt.Errorf("failed to write ephemeral inventory file: %w", err)
	}

	if err := f.Close(); err != nil {
		_ = secureRemoveFile(fullPath)
		return "", fmt.Errorf("failed to close ephemeral inventory file: %w", err)
	}

	return fullPath, nil
}

// secureRemoveFile overwrites a file's contents with zero bytes and syncs it
// before removing it from the filesystem.
func secureRemoveFile(path string) error {
	if path == "" {
		return nil
	}

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return os.Remove(path)
	}

	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
		zeros := make([]byte, info.Size())
		_, _ = f.Seek(0, 0)
		_, _ = f.Write(zeros)
		_ = f.Sync()
	}
	_ = f.Close()

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
