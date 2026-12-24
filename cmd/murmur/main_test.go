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
)

func lookup(string) (string, bool) { return "", false }

func TestVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"version"}, &out, lookup); err != nil || strings.TrimSpace(out.String()) == "" {
		t.Fatalf("version: %q, %v", out.String(), err)
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	path, words := filepath.Join(dir, "murmur.toml"), filepath.Join(dir, "words.txt")
	config := `
apps = [{ id = "shop", keys = ["murmur_sk_0123456789abcdef0123456789abcdef"], filter = { mode = "reject", words = ["` + words + `"] } }]
auth = { issuer = "https://ward.test" }
database = { url = "postgres://murmur@localhost/murmur" }
`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"check", "-config", path}, &out, lookup); err == nil || !strings.Contains(err.Error(), "app shop: filter") {
		t.Fatalf("check without the word list: %v", err)
	}
	if err := os.WriteFile(words, []byte("badword\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"check", "-config", path}, &out, lookup); err != nil || !strings.Contains(out.String(), "configuration ok: 1 apps") {
		t.Fatalf("check: %q, %v", out.String(), err)
	}
	if err := run(context.Background(), []string{"check", "-h"}, &out, lookup); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help: %v", err)
	}
	for _, args := range [][]string{{"check", "-config", filepath.Join(dir, "none.toml")}, {"-config", filepath.Join(dir, "none.toml")}} {
		if err := run(context.Background(), args, &out, lookup); err == nil {
			t.Fatalf("%v: a missing file accepted", args)
		}
	}
}

func TestSample(t *testing.T) {
	// The sample needs its app filled in, and nothing else.
	raw, err := os.ReadFile("../../deploy/murmur.toml")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = run(context.Background(), []string{"check", "-config", "../../deploy/murmur.toml"}, &out, lookup)
	if err == nil || !strings.Contains(err.Error(), "apps[0].id") {
		t.Fatalf("sample: %v", err)
	}
	filled := strings.Replace(string(raw), `id = ""`, `id = "shop"`, 1)
	filled = strings.Replace(filled, "keys = []", `keys = ["murmur_sk_0123456789abcdef0123456789abcdef"]`, 1)
	path := filepath.Join(t.TempDir(), "murmur.toml")
	if err := os.WriteFile(path, []byte(filled), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"check", "-config", path}, &out, lookup); err != nil {
		t.Fatalf("filled in: %v", err)
	}
}
