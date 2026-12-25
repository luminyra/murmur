package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luminyra/seal/safe"
)

func lookup(string) (string, bool) { return "", false }

func TestVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"version"}, &out, lookup); err != nil || strings.TrimSpace(out.String()) == "" {
		t.Fatalf("version: %q, %v", out.String(), err)
	}
}

func TestKeygen(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"keygen"}, &out, lookup); err != nil {
		t.Fatal(err)
	}
	if _, err := (safe.Config{Key: out.String()}).Keyring(); err != nil {
		t.Errorf("not a key of [secrets]: %v", err)
	}
}

func TestCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "murmur.toml")
	config := `
secrets = { key = "` + safe.GenerateKey() + `" }
auth = { issuer = "https://ward.test" }
database = { url = "postgres://murmur@localhost/murmur" }
`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"check", "-config", path}, &out, lookup); err != nil || !strings.Contains(out.String(), "configuration ok") {
		t.Fatalf("check: %q, %v", out.String(), err)
	}
	if err := run(context.Background(), []string{"check", "-h"}, &out, lookup); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help: %v", err)
	}
	none := filepath.Join(t.TempDir(), "none.toml")
	for _, args := range [][]string{
		{"check", "-config", none}, {"-config", none}, {"import"}, {"import", none}, {"import", path}, {"user"}, {"user", "delete"},
	} {
		if err := run(context.Background(), args, &out, lookup); err == nil {
			t.Fatalf("%v: accepted", args)
		}
	}
}

func TestSample(t *testing.T) {
	// The sample needs a key, which dev.sh makes, and nothing else.
	raw, err := os.ReadFile("../../deploy/murmur.toml")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = run(context.Background(), []string{"check", "-config", "../../deploy/murmur.toml"}, &out, lookup)
	if err == nil || !strings.Contains(err.Error(), "secrets.key") {
		t.Fatalf("sample: %v", err)
	}
	filled := strings.Replace(string(raw), `key = ""`, `key = "`+safe.GenerateKey()+`"`, 1)
	path := filepath.Join(t.TempDir(), "murmur.toml")
	if err := os.WriteFile(path, []byte(filled), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"check", "-config", path}, &out, lookup); err != nil {
		t.Fatalf("filled in: %v", err)
	}
}
