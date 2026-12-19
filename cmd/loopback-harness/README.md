# Loopback UI harness (Linux / CI)

Run the built web app with an isolated SQLite database and a local API. The harness binds to 127.0.0.1 and skips managed analyzers. Use it for UI checks with synthetic data.

## Start the server

From the repository root on Linux, build the web app and start the harness. The server stays in the foreground. Keep its sign-in token private.

```bash
(cd web && npm ci && npm run build) &&
go run ./cmd/loopback-harness -i-understand-dev-only -demo-seed \
  -static-dir web/dist -port 9876 -data "$(mktemp -d)"
```

## Capture the UI

Open a second Bash terminal at the repository root. If Playwright's Chromium browser is missing, run `(cd web && npx playwright install --with-deps chromium)` once. Installing system dependencies may require administrator privileges.

Use the token printed by the first terminal. The capture script loads the large demo dataset and takes screenshots at three widths.

```bash
read -rsp 'Harness sign-in token: ' BLUNTCODE_TOKEN
echo
BLUNTCODE_TOKEN="$BLUNTCODE_TOKEN" BASE=http://127.0.0.1:9876 \
  OUT="$(mktemp -d)" node web/e2e/visual-scale.mjs
unset BLUNTCODE_TOKEN
```

The script prints each screenshot path. To compare builds, stop the first server with Ctrl+C and repeat with the other build and a fresh data directory.
