package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"bluntcode/internal/auth"
	"bluntcode/internal/config"
	"bluntcode/internal/forge"
	"bluntcode/internal/redact"
)

const authUsage = "usage: bluntcode auth <login|status|logout> [arguments]"
const maxAuthTokenBytes = 4096

type authDeps struct {
	vault auth.Vault
	chain *auth.Chain
}

func printAuthHelp(w io.Writer) {
	fmt.Fprintln(w, "Blunt Code forge authentication")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  bluntcode auth login github")
	fmt.Fprintln(w, "  bluntcode auth login bitbucket [--email <email>]")
	fmt.Fprintln(w, "  bluntcode auth status [github|bitbucket]")
	fmt.Fprintln(w, "  bluntcode auth logout github|bitbucket")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Tokens are read from stdin, never from command-line arguments:")
	fmt.Fprintln(w, "  $env:GH_PAT | bluntcode auth login github")
	fmt.Fprintln(w, "  $env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Credential chain:")
	fmt.Fprintln(w, "  GitHub:    env (GH_TOKEN, GITHUB_TOKEN) -> vault -> gh -> Git Credential Manager -> anonymous")
	fmt.Fprintln(w, "  Bitbucket: env (BITBUCKET_EMAIL+BITBUCKET_API_TOKEN or BITBUCKET_ACCESS_TOKEN) -> vault -> GCM -> anonymous")
	fmt.Fprintln(w, "  The encrypted vault is Windows-only and is skipped on other platforms.")
	fmt.Fprintln(w, "  Bitbucket GCM is used only after validation against the linked repository and a bounded PR read.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Status reports the credential source only. Repository access is validated")
	fmt.Fprintln(w, "against a linked repository; user identity is optional and only enables")
	fmt.Fprintln(w, "Mine/Review filters when the host exposes it. Because status has no linked")
	fmt.Fprintln(w, "repository, it does not claim an unvalidated Bitbucket GCM credential.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Logout removes only Blunt Code's vault entry. It never changes git config,")
	fmt.Fprintln(w, "Git Credential Manager, gh, or environment variables.")
}

func runAuth(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		printAuthHelp(stdout)
		return 0
	}
	paths, err := config.DefaultPaths()
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode auth: %v\n", err)
		return 1
	}
	vault := auth.NewFileVault(paths.DataDir)
	return runAuthWithDeps(args, stdin, stdout, stderr, authDeps{vault: vault})
}

func runAuthWithDeps(args []string, stdin io.Reader, stdout, stderr io.Writer, deps authDeps) int {
	if len(args) == 0 {
		printAuthHelp(stdout)
		return 0
	}
	if deps.chain == nil {
		deps.chain = auth.NewChain(deps.vault)
	}
	switch args[0] {
	case "login":
		return runAuthLogin(args[1:], stdin, stdout, stderr, deps)
	case "status":
		return runAuthStatus(args[1:], stdout, stderr, deps)
	case "logout":
		return runAuthLogout(args[1:], stdout, stderr, deps)
	default:
		fmt.Fprintf(stderr, "bluntcode auth: unknown subcommand %q\n", args[0])
		fmt.Fprintln(stderr, authUsage)
		return 2
	}
}

func runAuthLogin(args []string, stdin io.Reader, stdout, stderr io.Writer, deps authDeps) int {
	flags := flag.NewFlagSet("auth login", flag.ContinueOnError)
	flags.SetOutput(stderr)
	emailFlag := flags.String("email", "", "Atlassian account email for a Bitbucket user API token")
	positional, err := parseFlagsInterspersed(flags, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(stderr, "usage: bluntcode auth login github|bitbucket [--email <email>]")
		return 2
	}
	host, err := parseAuthHost(positional[0])
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode auth login: %v\n", err)
		return 2
	}
	email := strings.TrimSpace(*emailFlag)
	if host == forge.HostGitHub && isFlagPassed(flags, "email") {
		fmt.Fprintln(stderr, "bluntcode auth login: --email is only valid for bitbucket")
		return 2
	}
	if host == forge.HostBitbucket && isFlagPassed(flags, "email") && email == "" {
		fmt.Fprintln(stderr, "bluntcode auth login: --email must not be empty")
		return 2
	}
	token, err := readAuthToken(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode auth login: %v\n", err)
		return 2
	}

	credential := auth.Credential{Host: host, Token: token, Source: auth.SourceVault}
	if host == forge.HostGitHub {
		credential.Kind = auth.KindGitHubToken
	} else if email != "" {
		credential.Kind = auth.KindBitbucketUserToken
		credential.Email = email
	} else {
		credential.Kind = auth.KindBitbucketAccessToken
	}
	if err := credential.Validate(); err != nil {
		fmt.Fprintf(stderr, "bluntcode auth login: %v\n", err)
		return 2
	}
	if deps.vault == nil {
		fmt.Fprintln(stderr, "bluntcode auth login: credential vault is unavailable")
		return 1
	}
	if err := deps.vault.Save(host, credential); err != nil {
		message := redact.Credentials(err.Error(), token)
		fmt.Fprintf(stderr, "bluntcode auth login: %s\n", message)
		return 1
	}
	fmt.Fprintf(stdout, "Stored %s credential in the encrypted vault (%s).\n", host, credential.KindLabel())
	return 0
}

func readAuthToken(stdin io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxAuthTokenBytes+1))
	if err != nil {
		return "", fmt.Errorf("read token from stdin: %w", err)
	}
	if len(raw) > maxAuthTokenBytes {
		return "", fmt.Errorf("token exceeds the %d byte limit", maxAuthTokenBytes)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", fmt.Errorf("token is required on stdin")
	}
	return token, nil
}

func runAuthStatus(args []string, stdout, stderr io.Writer, deps authDeps) int {
	positional := args
	if len(positional) > 1 {
		fmt.Fprintln(stderr, "usage: bluntcode auth status [github|bitbucket]")
		return 2
	}
	hosts := []forge.Host{forge.HostGitHub, forge.HostBitbucket}
	if len(positional) == 1 {
		host, err := parseAuthHost(positional[0])
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode auth status: %v\n", err)
			return 2
		}
		hosts = []forge.Host{host}
	}

	rows := make([][]string, 0, len(hosts))
	for _, host := range hosts {
		resolution, err := deps.chain.Resolve(context.Background(), host)
		if err != nil {
			fmt.Fprintf(stderr, "bluntcode auth status: %v\n", err)
			return 1
		}
		rows = append(rows, []string{string(host), string(resolution.Credential.Source), resolution.Credential.KindLabel()})
		for _, attempt := range resolution.Attempts {
			if attempt.Outcome == auth.OutcomeError && attempt.Detail != "" {
				fmt.Fprintf(stderr, "warning: %s %s: %s\n", host, attempt.Source, attempt.Detail)
			}
		}
	}
	writeTable(stdout, []string{"HOST", "SOURCE", "CREDENTIAL"}, rows)
	fmt.Fprintln(stdout, "Repository access is validated separately against a linked repository; identity is optional.")
	if len(positional) == 0 || hosts[0] == forge.HostBitbucket {
		fmt.Fprintln(stdout, "Bitbucket GCM is not claimed here because status has no linked repository to validate it against.")
	}
	return 0
}

func runAuthLogout(args []string, stdout, stderr io.Writer, deps authDeps) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: bluntcode auth logout github|bitbucket")
		return 2
	}
	host, err := parseAuthHost(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "bluntcode auth logout: %v\n", err)
		return 2
	}
	if deps.vault == nil {
		fmt.Fprintln(stderr, "bluntcode auth logout: credential vault is unavailable")
		return 1
	}
	if err := deps.vault.Delete(host); err != nil {
		fmt.Fprintf(stderr, "bluntcode auth logout: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Removed the stored %s credential from Blunt Code's vault.\n", host)
	fmt.Fprintln(stdout, "Environment variables, gh, Git Credential Manager, and git config were not changed.")
	return 0
}

func parseAuthHost(value string) (forge.Host, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "github", "github.com":
		return forge.HostGitHub, nil
	case "bitbucket", "bitbucket.org":
		return forge.HostBitbucket, nil
	default:
		return "", fmt.Errorf("host must be github or bitbucket")
	}
}
