import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../', import.meta.url));

async function signInAddress(app) {
  const lines = createInterface({ input: app.stdout });
  const timeout = setTimeout(() => app.kill(), 30000);
  try {
    for await (const line of lines) {
      if (line.startsWith('Sign in: http://127.0.0.1:')) return new URL(line.slice(9));
    }
    throw Error('Isolated app did not start on loopback');
  } finally {
    clearTimeout(timeout);
  }
}

// Keep generated repositories, credentials, settings and reports under one disposable root.
export async function withApp(prepare, run) {
  const temp = mkdtempSync(join(tmpdir(), 'blunt-smoke-'));
  const project = join(temp, 'sample-project');
  // Linux creates a "bluntcode" directory under XDG_DATA_HOME, just like the binary name.
  const data = join(temp, 'data');
  const exe = join(temp, process.platform === 'win32' ? 'bluntcode.exe' : 'bluntcode');
  const env = { ...process.env, LOCALAPPDATA: data, XDG_DATA_HOME: data };
  try {
    mkdirSync(data);
    mkdirSync(project);
    execFileSync('go', ['build', '-ldflags=-s -w', '-o', exe, './cmd/bluntcode'], { cwd: root });
    const fixture = prepare(project, () => {
      const out = execFileSync(exe, ['scan', project, '--profile', 'local', '--format', 'json'], {
        env, cwd: temp, maxBuffer: 16 * 1024 * 1024, stdio: ['ignore', 'pipe', 'inherit'],
      });
      return JSON.parse(out).scan.id;
    });
    const app = spawn(exe, ['--port', '0', '--no-browser'], {
      cwd: temp, env, stdio: ['ignore', 'pipe', 'inherit'],
    });
    try {
      await run(await signInAddress(app), project, fixture);
    } finally {
      if (app.exitCode === null && !app.signalCode) {
        const closed = once(app, 'exit');
        app.kill();
        await closed;
      }
    }
  } finally {
    rmSync(temp, { recursive: true, force: true, maxRetries: 4 });
  }
}
