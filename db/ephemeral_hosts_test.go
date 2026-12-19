package db

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/semaphoreui/semaphore/util"
)

func TestEphemeralHostUnmarshalAliases(t *testing.T) {
	raw := `[
		{"host":" 10.0.0.1 ","user":"ubuntu","pass":"s3cr3t!","port":2222},
		{"host":"10.0.0.2","username":"root","password":"p1","become_password":"p2"}
	]`

	var hosts []EphemeralHost
	if err := json.Unmarshal([]byte(raw), &hosts); err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}
	if len(hosts) != 2 {
		t.Fatalf("expected 2 hosts, got %d", len(hosts))
	}

	if hosts[0].Host != "10.0.0.1" || hosts[0].Username != "ubuntu" || hosts[0].Password != "s3cr3t!" {
		t.Fatalf("unexpected host[0]: %+v", hosts[0])
	}
	if hosts[0].EffectiveBecomePassword() != "s3cr3t!" {
		t.Fatalf("expected become_password fallback to ssh password, got %q", hosts[0].EffectiveBecomePassword())
	}
	if hosts[0].Port == nil || *hosts[0].Port != 2222 {
		t.Fatalf("expected port 2222, got %v", hosts[0].Port)
	}

	if hosts[1].EffectiveBecomePassword() != "p2" {
		t.Fatalf("expected explicit become_password 'p2', got %q", hosts[1].EffectiveBecomePassword())
	}
}

func TestValidateEphemeralHosts(t *testing.T) {
	validPort := 22
	badPortLow := 0
	badPortHigh := 70000

	tests := []struct {
		name    string
		hosts   []EphemeralHost
		wantErr bool
	}{
		{
			name:    "empty list",
			hosts:   nil,
			wantErr: true,
		},
		{
			name: "valid single host",
			hosts: []EphemeralHost{
				{Host: "10.0.0.1", Username: "ubuntu", Password: "pw", Port: &validPort},
			},
			wantErr: false,
		},
		{
			name: "duplicate host case-insensitive",
			hosts: []EphemeralHost{
				{Host: "web-01.local", Username: "u1", Password: "p1"},
				{Host: "WEB-01.local", Username: "u2", Password: "p2"},
			},
			wantErr: true,
		},
		{
			name: "whitespace in host",
			hosts: []EphemeralHost{
				{Host: "10.0.0.1 extra", Username: "u1", Password: "p1"},
			},
			wantErr: true,
		},
		{
			name: "missing username",
			hosts: []EphemeralHost{
				{Host: "10.0.0.1", Username: "", Password: "p1"},
			},
			wantErr: true,
		},
		{
			name: "missing password",
			hosts: []EphemeralHost{
				{Host: "10.0.0.1", Username: "u1", Password: ""},
			},
			wantErr: true,
		},
		{
			name: "port too low",
			hosts: []EphemeralHost{
				{Host: "10.0.0.1", Username: "u1", Password: "p1", Port: &badPortLow},
			},
			wantErr: true,
		},
		{
			name: "port too high",
			hosts: []EphemeralHost{
				{Host: "10.0.0.1", Username: "u1", Password: "p1", Port: &badPortHigh},
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateEphemeralHosts(tc.hosts)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
		})
	}

	// Exceeding MaxEphemeralHosts (500) must fail.
	tooMany := make([]EphemeralHost, MaxEphemeralHosts+1)
	for i := range tooMany {
		tooMany[i] = EphemeralHost{
			Host:     fmt.Sprintf("10.0.%d.%d", i/250, (i%250)+1),
			Username: "u",
			Password: "p",
		}
	}
	if err := ValidateEphemeralHosts(tooMany); err == nil {
		t.Fatalf("expected error for >%d hosts, got nil", MaxEphemeralHosts)
	}
}

func TestTemplateValidateAllowEphemeralHostsOptionalInventory(t *testing.T) {
	orig := util.Config
	defer func() { util.Config = orig }()
	util.Config = &util.ConfigType{
		Apps: map[string]util.App{string(AppAnsible): {Active: true}},
	}

	tplWithoutFlag := Template{
		Name:     "No Inventory",
		App:      AppAnsible,
		Playbook: "site.yml",
	}
	if err := tplWithoutFlag.Validate(); err == nil {
		t.Fatalf("expected validation error when inventory is nil and allow_ephemeral_hosts is false")
	}

	tplWithFlag := Template{
		Name:     "Ephemeral Only",
		App:      AppAnsible,
		Playbook: "site.yml",
		TaskParams: MapStringAnyField{
			"allow_ephemeral_hosts": true,
		},
	}
	if err := tplWithFlag.Validate(); err != nil {
		t.Fatalf("expected validation to succeed when allow_ephemeral_hosts is true, got: %v", err)
	}
}
