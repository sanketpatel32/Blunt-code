package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"bluntcode/internal/workspace"
	"bluntcode/skills"
)

const setupUsage = "bluntcode agent setup --client codex|antigravity [--workspace <project>] [--path] [--dry-run]"

type agentClient struct {
	name, command, skill string
}

func agentClients(home string) []agentClient {
	return []agentClient{
		{"codex", "codex", filepath.Join(home, ".agents", "skills", "bluntcode")},
		{"antigravity", "agy", filepath.Join(home, ".gemini", "antigravity-cli", "skills", "bluntcode")},
	}
}

func skillStatus(dir string) (string, error) {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return "missing", nil
	} else if err != nil {
		return "", err
	}
	for _, name := range []string{"SKILL.md", "agents/openai.yaml"} {
		want, err := skills.Files.ReadFile("bluntcode/" + name)
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return "different", nil
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() || info.Size() > int64(2*len(want)) {
			return "different", nil
		}
		got, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if strings.ReplaceAll(string(got), "\r\n", "\n") != strings.ReplaceAll(string(want), "\r\n", "\n") {
			return "different", nil
		}
	}
	return "current", nil
}

func installAgentSkill(dir string) error {
	files, err := fs.Sub(skills.Files, "bluntcode")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	// Stage both files before exposing the skill to a running client.
	stage, err := os.MkdirTemp(filepath.Dir(dir), ".bluntcode-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.CopyFS(stage, files); err != nil {
		return err
	}
	return os.Rename(stage, dir)
}

// On Windows LookPath can stop at an unrelated executable in the current
// project (ErrDot). Only use explicit, absolute PATH entries for setup.
func agentExecutable(name string) (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s was not found on PATH", name)
}

func setupAgentPath(home, exe string, dry bool, out io.Writer) error {
	if path, err := agentExecutable("bluntcode"); err == nil {
		info, e := os.Stat(path)
		current, e2 := os.Stat(exe)
		if e != nil || e2 != nil || !os.SameFile(info, current) {
			return fmt.Errorf("another bluntcode is already on PATH at %s", path)
		}
		fmt.Fprintln(out, "CLI already on PATH.")
		return nil
	}
	return addAgentPath(home, exe, dry, out)
}

// Use the client's own configuration writer. Never pass project paths through
// cmd.exe, including the npm .cmd shim on Windows.
func mcpCommand(c agentClient, name, exe, root string) (string, []string, error) {
	path, err := agentExecutable(c.command)
	if err != nil {
		return "", nil, err
	}
	args := []string{"mcp", "add", name, "--", exe, "mcp", "--workspace", root, "--profile", "local"}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") {
		script := filepath.Join(filepath.Dir(path), "node_modules", "@openai", "codex", "bin", "codex.js")
		if _, err := os.Stat(script); c.name != "codex" || err != nil {
			return "", nil, fmt.Errorf("need a native %s executable or the official Codex npm installation", c.command)
		}
		path, err = agentExecutable("node.exe")
		if err != nil {
			return "", nil, err
		}
		args = append([]string{script}, args...)
	}
	return path, args, nil
}

func runAgentSetup(args []string, out, stderr io.Writer) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := configureAgent(args, home, exe, out, stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, "bluntcode agent:", err)
		if errors.Is(err, errSetupUsage) {
			return 2
		}
		return 1
	}
	return 0
}

var errSetupUsage = errors.New(setupUsage)

func configureAgent(args []string, home, exe string, out, stderr io.Writer) error {
	clients := agentClients(home)
	if args[0] == "status" {
		if len(args) != 1 {
			return errSetupUsage
		}
		path, err := agentExecutable("bluntcode")
		if err != nil {
			path = "missing"
		}
		fmt.Fprintf(out, "CLI on PATH: %s\n", path)
		for _, c := range clients {
			status, err := skillStatus(c.skill)
			if err != nil {
				return err
			}
			_, err = agentExecutable(c.command)
			fmt.Fprintf(out, "%s: client found=%t, skill %s (%s)\n", c.name, err == nil, status, c.skill)
		}
		return nil
	}
	flags := flag.NewFlagSet("agent setup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, setupUsage); flags.PrintDefaults() }
	client := flags.String("client", "", "install the included skill for codex or antigravity")
	project := flags.String("workspace", "", "also register a local MCP server in this client's user settings for one project")
	addPath := flags.Bool("path", false, "make bluntcode available in future terminals")
	dry := flags.Bool("dry-run", false, "preview changes without writing files or running the client")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errSetupUsage
	}
	var c agentClient
	for _, candidate := range clients {
		if candidate.name == *client {
			c = candidate
		}
	}
	if c.name == "" || flags.NArg() != 0 {
		return errSetupUsage
	}
	status, err := skillStatus(c.skill)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Skill: %s (%s)\n", c.skill, status)
	if status == "different" {
		return errors.New("existing skill differs. Back it up and move it aside before installing")
	}
	var command string
	var argv []string
	if *project != "" {
		root, err := workspace.NormalizeRoot(*project)
		if err != nil || filepath.Dir(root) == root || strings.ContainsAny(root, "\r\n") {
			return errSetupUsage
		}
		digest := sha256.Sum256([]byte(workspace.CanonicalKey(root)))
		name := fmt.Sprintf("bluntcode-%x", digest[:6])
		command, argv, err = mcpCommand(c, name, exe, root)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "MCP (user settings): %s for %s via %s\n", name, root, exe)
	}
	if *addPath {
		if err := setupAgentPath(home, exe, *dry, out); err != nil {
			return err
		}
	}
	if *dry {
		fmt.Fprintln(out, "Preview only. No changes made.")
		return nil
	}
	if status == "missing" {
		if err := installAgentSkill(c.skill); err != nil {
			return err
		}
	}
	if command != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, command, argv...)
		cmd.Dir = home
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("skill installed, but %s MCP setup failed (%w). Check %s mcp list", c.name, err, c.command)
		}
	}
	fmt.Fprintln(out, "Skill ready. Start a fresh session and ask $bluntcode to review your project.")
	return nil
}
