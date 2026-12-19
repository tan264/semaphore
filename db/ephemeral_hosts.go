package db

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/semaphoreui/semaphore/pkg/common_errors"
)

const MaxEphemeralHosts = 500

// EphemeralHost represents a single target host with per-run credentials
// supplied at task launch time. It is never persisted to the database.
type EphemeralHost struct {
	Host           string `json:"host"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	Port           *int   `json:"port,omitempty"`
	BecomePassword string `json:"become_password,omitempty"`
}

// UnmarshalJSON supports both canonical field names ("username", "password")
// and aliases ("user", "pass") inherited from the Bulk Hosts CSV/API spec.
func (h *EphemeralHost) UnmarshalJSON(data []byte) error {
	var raw struct {
		Host           string `json:"host"`
		Username       string `json:"username"`
		User           string `json:"user"`
		Password       string `json:"password"`
		Pass           string `json:"pass"`
		Port           *int   `json:"port"`
		BecomePassword string `json:"become_password"`
	}

	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	h.Host = strings.TrimSpace(raw.Host)
	h.Username = strings.TrimSpace(raw.Username)
	if h.Username == "" {
		h.Username = strings.TrimSpace(raw.User)
	}
	h.Password = raw.Password
	if h.Password == "" {
		h.Password = raw.Pass
	}
	h.Port = raw.Port
	h.BecomePassword = raw.BecomePassword
	return nil
}

// EffectiveBecomePassword returns BecomePassword if set, otherwise falls back
// to the SSH/WinRM login Password.
func (h EphemeralHost) EffectiveBecomePassword() string {
	if h.BecomePassword != "" {
		return h.BecomePassword
	}
	return h.Password
}

// ValidateEphemeralHosts validates and normalizes a batch of ephemeral hosts.
// Rules:
//   - At least 1 host and at most MaxEphemeralHosts (500).
//   - host: required, no whitespace or control characters, no duplicates (case-insensitive).
//   - username: required, no control characters.
//   - password: required.
//   - port: optional, if provided must be in 1..65535.
func ValidateEphemeralHosts(hosts []EphemeralHost) error {
	if len(hosts) == 0 {
		return common_errors.NewValidationError("ephemeral_hosts must contain at least one host")
	}

	if len(hosts) > MaxEphemeralHosts {
		return common_errors.NewValidationError(
			fmt.Sprintf("ephemeral_hosts cannot exceed %d hosts per run", MaxEphemeralHosts))
	}

	seen := make(map[string]struct{}, len(hosts))
	for i := range hosts {
		row := i + 1
		h := &hosts[i]
		h.Host = strings.TrimSpace(h.Host)
		h.Username = strings.TrimSpace(h.Username)

		if h.Host == "" {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d]: host is required", row))
		}
		if hasWhitespaceOrControl(h.Host) {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d]: host must not contain whitespace or control characters", row))
		}

		hostKey := strings.ToLower(h.Host)
		if _, exists := seen[hostKey]; exists {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d]: duplicate host %q", row, h.Host))
		}
		seen[hostKey] = struct{}{}

		if h.Username == "" {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d] (%s): username is required", row, h.Host))
		}
		if hasControlChar(h.Username) {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d] (%s): username must not contain control characters", row, h.Host))
		}

		if h.Password == "" {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d] (%s): password is required", row, h.Host))
		}

		if h.Port != nil && (*h.Port < 1 || *h.Port > 65535) {
			return common_errors.NewValidationError(fmt.Sprintf("ephemeral_hosts[%d] (%s): port must be between 1 and 65535", row, h.Host))
		}
	}

	return nil
}

func hasWhitespaceOrControl(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
