package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentSetup(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	run := func(args ...string) error {
		out.Reset()
		return configureAgent(args, home, "bluntcode", &out, io.Discard)
	}
	for _, c := range agentClients(home) {
		if err := run("setup", "--client", c.name, "--dry-run"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(c.skill); !os.IsNotExist(err) {
			t.Fatal("preview created a skill")
		}
		for range 2 {
			if err := run("setup", "--client", c.name); err != nil {
				t.Fatal(err)
			}
		}
		if err := run("status"); err != nil || !strings.Contains(out.String(), "skill current ("+c.skill+")") {
			t.Fatal(err, out.String())
		}
		skill := filepath.Join(c.skill, "SKILL.md")
		if err := os.WriteFile(skill, []byte("personal copy"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := run("setup", "--client", c.name); err == nil {
			t.Fatal("accepted modified skill")
		}
		if b, err := os.ReadFile(skill); err != nil || string(b) != "personal copy" {
			t.Fatal("overwrote modified skill")
		}
	}
}

func TestAgentSetupPreflight(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", "")
	for _, args := range [][]string{{"setup"}, {"setup", "--client", "other"}, {"setup", "--client", "codex", "--workspace", filepath.Join(home, "absent")}, {"status", "--path"}} {
		if err := configureAgent(args, home, "bluntcode", io.Discard, io.Discard); !errors.Is(err, errSetupUsage) {
			t.Fatal(args, err)
		}
	}
	if err := configureAgent([]string{"setup", "--client", "codex", "--workspace", home}, home, "bluntcode", io.Discard, io.Discard); err == nil {
		t.Fatal("missing client accepted")
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal("failed setup wrote files")
	}
}

func TestMCPSetupArguments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, c := range agentClients(dir) {
		if err := os.WriteFile(filepath.Join(dir, c.command+".exe"), nil, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, c.command), nil, 0700); err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(dir, "a & b")
		_, args, err := mcpCommand(c, "bluntcode-test", "path with spaces", root)
		if err != nil || strings.Join(args, "|") != "mcp|add|bluntcode-test|--|path with spaces|mcp|--workspace|"+root+"|--profile|local" {
			t.Fatal(args, err)
		}
	}
}
