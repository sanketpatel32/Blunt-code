import { useMemo, useState } from 'react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import { copyToClipboard } from '../lib/clipboard';
import { buildScanCommand, validateCliCommandValue } from '../lib/cliCommand';
import { PageHeader } from '../components/PageHeader';
import { Button } from '../components/ui/button';
import {
  Copy,
  Check,
  Search,
} from 'lucide-react';

import { COMMANDS } from '../workbench/commands';
type CLICommand = typeof COMMANDS[number];

// String.raw keeps PowerShell paths (.\install.ps1, ...\Programs\BluntCode) and
// the `\` shell line-continuations intact; a plain template literal would eat them.
const CI_WORKFLOW_GITHUB = String.raw`name: Blunt Code Security & Quality Gate

on:
  push:
    branches: [ main ]
  pull_request:
    branches: [ main ]

jobs:
  bluntcode:
    name: Local Static Analysis
    runs-on: windows-latest

    steps:
      - name: Checkout repository
        uses: actions/checkout@v4

      - name: Install Blunt Code
        run: |
          Invoke-WebRequest -Uri "https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install-latest.ps1" -OutFile install.ps1
          .\install.ps1 -SkipBrowser
          echo "$env:LOCALAPPDATA\Programs\BluntCode" >> $env:GITHUB_PATH

      - name: Run Blunt Code Quality & Security Scan
        run: |
          bluntcode scan . \
            --profile standard \
            --fail-on high+ \
            --format sarif \
            --output bluntcode-results.sarif

      - name: Upload SARIF to GitHub Code Scanning
        uses: github/codeql-action/upload-sarif@v3
        if: always()
        with:
          sarif_file: bluntcode-results.sarif
`;

const CI_WORKFLOW_GITLAB = `stages:
  - test

bluntcode_audit:
  stage: test
  tags:
    - windows
  script:
    - bluntcode scan . --profile standard --fail-on high+ --format json --output report.json
  artifacts:
    when: always
    paths:
      - report.json
    reports:
      sast: report.json
`;

const PRE_COMMIT_HOOK = `#!/bin/sh
# .git/hooks/pre-commit
# Prevent committing code with Critical or High severity security vulnerabilities

echo "Running Blunt Code pre-commit quality check..."
bluntcode scan . --profile quick --fail-on high+ --quiet

if [ $? -ne 0 ]; then
  echo ""
  echo "❌ Blunt Code gate failed: Critical or High findings detected."
  echo "Run 'bluntcode scan .' or 'bluntcode' GUI to review and fix issues."
  exit 1
fi

echo "✅ Blunt Code passed."
exit 0
`;

export function CLIPage() {
  const meta = useLoad(api.meta, []);
  const [tab, setTab] = useState<'reference' | 'ci' | 'builder' | 'guide'>('reference');
  const [search, setSearch] = useState('');
  const [selectedId, setSelectedId] = useState<string>(COMMANDS[0].id);
  const [copiedText, setCopiedText] = useState<string | null>(null);

  // Command Builder State
  const [builderTarget, setBuilderTarget] = useState('.');
  const [builderProfile, setBuilderProfile] = useState('standard');
  const [builderFailOn, setBuilderFailOn] = useState('high+');
  const [builderFormat, setBuilderFormat] = useState('sarif');
  const [builderOutput, setBuilderOutput] = useState('audit.sarif');
  const [builderQuiet, setBuilderQuiet] = useState(false);
  const [builderIncremental, setBuilderIncremental] = useState(false);

  const filteredCommands = useMemo(() => {
    if (!search.trim()) return COMMANDS;
    const q = search.trim().toLowerCase();
    return COMMANDS.filter((cmd) => (
      cmd.name.toLowerCase().includes(q) ||
      cmd.description.toLowerCase().includes(q) ||
      cmd.synopsis.toLowerCase().includes(q) ||
      cmd.flags?.some((f) => f.flag.toLowerCase().includes(q) || f.desc.toLowerCase().includes(q)) ||
      cmd.examples?.some((e) => e.cmd.toLowerCase().includes(q) || e.title.toLowerCase().includes(q)) ||
      cmd.subcommands?.some((s) => s.name.toLowerCase().includes(q) || s.desc.toLowerCase().includes(q))
    ));
  }, [search]);

  // Selection survives searches: if the current pick is filtered out, the
  // first match takes over rather than leaving a blank pane.
  const activeCmd = filteredCommands.find((c) => c.id === selectedId) ?? filteredCommands[0];

  const copy = async (text: string) => {
    if (await copyToClipboard(text)) {
      setCopiedText(text);
      setTimeout(() => setCopiedText(null), 2000);
    }
  };

  const builderTargetError = validateCliCommandValue(builderTarget, 'Target path', { required: true });
  const builderOutputError = validateCliCommandValue(builderOutput, 'Output file');
  const builderCommandError = builderTargetError ?? builderOutputError;

  const generatedBuilderCommand = useMemo(() => {
    if (builderCommandError) return '';
    return buildScanCommand({
      target: builderTarget,
      profile: builderProfile,
      failOn: builderFailOn,
      format: builderFormat,
      output: builderOutput,
      incremental: builderIncremental,
      quiet: builderQuiet,
    });
  }, [builderCommandError, builderTarget, builderProfile, builderFailOn, builderFormat, builderOutput, builderIncremental, builderQuiet]);

  return (
    <div className="page wide cli-page">
      <div className="cli-heading">
        <PageHeader title={tab === 'reference' && activeCmd ? <span className="cli-cmd-title" title={activeCmd.name}>{activeCmd.name.split(' / ')[0]}</span> : 'CLI Docs'} badge={meta.data?.version && <span>v{meta.data.version}</span>} />
      <nav className="cli-tabs" role="tablist" aria-label="CLI Documentation Tabs" onKeyDown={(event) => {
        const tabs = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'));
        const current = tabs.indexOf(event.target as HTMLButtonElement);
        if (current < 0) return;
        let next;
        switch (event.key) {
          case 'ArrowRight': next = (current + 1) % tabs.length; break;
          case 'ArrowLeft': next = (current + tabs.length - 1) % tabs.length; break;
          case 'Home': next = 0; break;
          case 'End': next = tabs.length - 1; break;
          default: return;
        }
        event.preventDefault();
        tabs[next].focus();
        tabs[next].click();
      }}>
        {([['reference','Reference'], ['ci','CI/CD'], ['builder','Builder'], ['guide','Quick start']] as const).map(([id, label]) =>
          <button key={id} type="button" className="tab cli-tab" role="tab" id={'cli-tab-' + id}
            aria-controls={'cli-panel-' + id} aria-selected={tab === id} tabIndex={tab === id ? 0 : -1}
            onClick={() => setTab(id)}>{label}</button>
        )}
      </nav>
      </div>

      {tab === 'guide' && (
        <section className="cli-start" role="tabpanel" id="cli-panel-guide" aria-labelledby="cli-tab-guide" tabIndex={0}>
          <ol className="cli-start-steps">
            <li>
              <div className="cli-start-cmd-row">
                <code>bluntcode scan .</code>
                <Button
                  variant="ghost"
                  size="sm"
                  className="cli-mini-copy"
                  onClick={() => copy('bluntcode scan .')}
                  title="Copy command"
                >
                  {copiedText === 'bluntcode scan .' ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                </Button>
              </div>
              <span>Scan the current folder</span>
            </li>
            <li>
              <div className="cli-start-cmd-row">
                <code>bluntcode findings list .</code>
                <Button
                  variant="ghost"
                  size="sm"
                  className="cli-mini-copy"
                  onClick={() => copy('bluntcode findings list .')}
                  title="Copy command"
                >
                  {copiedText === 'bluntcode findings list .' ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                </Button>
              </div>
              <span>Review findings by file</span>
            </li>
            <li>
              <div className="cli-start-cmd-row">
                <code>bluntcode report .</code>
                <Button
                  variant="ghost"
                  size="sm"
                  className="cli-mini-copy"
                  onClick={() => copy('bluntcode report .')}
                  title="Copy command"
                >
                  {copiedText === 'bluntcode report .' ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                </Button>
              </div>
              <span>Open the latest report</span>
            </li>
          </ol>
          <details className="cli-profiles"><summary>Compare scan profiles</summary>
          <p className="cli-start-profiles">
            <strong>Pick a depth with <code>--profile</code>:</strong>{' '}
            <code>local</code> checks secrets and risky code without downloads.{' '}
            <code>quick</code> runs lightweight linters.{' '}
            <code>standard</code> adds secrets, license checks and security patterns (default).{' '}
            <code>deep</code> adds duplicate code, complexity, dependency and infrastructure checks.{' '}
            <code>pentest</code> is deep plus a live DAST probe of <code>--target &lt;url&gt;</code>.
          </p></details>
          <details className="cli-hero">
            <summary>Exit codes and command usage</summary>
            <div className="cli-facts">
              <div className="cli-fact-tile">
                <div className="cli-fact-title">Concurrent CLI & GUI</div>
                <div className="cli-fact-desc">
                  Queries run safely without blocking or needing the single-instance mutex. Run CLI commands even while the GUI is open.
                </div>
              </div>
              <div className="cli-fact-tile">
                <div className="cli-fact-title">Standard Exit Codes</div>
                <div className="cli-fact-desc">
                  {/* The full table of meanings lives here, once. The scan command
                      used to repeat all six in its own summary line, so a reader
                      scrolling the page met the same enumeration twice within
                      500px. Per-command text now says only what that command
                      adds. */}
                  <code>0</code> clean, <code>1</code> gate tripped, <code>2</code> usage error, <code>3</code> operational failure, <code>4</code> cancelled, <code>130</code> double Ctrl+C.
                </div>
              </div>
              <div className="cli-fact-tile">
                <div className="cli-fact-title">Built-in Manual</div>
                <div className="cli-fact-desc">
                  Run <code>bluntcode cli &lt;command&gt;</code> in terminal for comprehensive in-terminal command documentation and examples.
                </div>
              </div>
            </div>
          </details>
        </section>
      )}

      {/* TAB 1: Reference Manual */}
      {tab === 'reference' && (
        <div className="cli-reference-view" role="tabpanel" id="cli-panel-reference" aria-labelledby="cli-tab-reference" tabIndex={0}>
          <div className="cli-docs-layout">
            <aside className="cli-nav" aria-label="Command index">
              <div className="cli-search-wrap">
                <Search size={16} className="cli-search-icon" aria-hidden="true" />
                <input
                  type="text"
                  aria-label="Search commands" placeholder="Search commands…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  className="cli-search-input"
                />
                {search && (
                  <button
                    type="button"
                    className="cli-search-clear"
                    onClick={event => {
                      event.currentTarget.parentElement?.querySelector('input')?.focus();
                      setSearch('');
                    }}
                    aria-label="Clear search"
                  >
                    ✕
                  </button>
                )}
              </div>
              <div key={search} className="cli-index">
                {filteredCommands.map(cmd => (
                  <button key={cmd.id} type="button" className="cli-nav-item"
                    aria-current={activeCmd?.id === cmd.id ? 'true' : undefined}
                    onClick={() => setSelectedId(cmd.id)}>
                    <code>{cmd.name.replace(/^bluntcode\s+/, '')}</code>
                  </button>
                ))}
              </div>
              {activeCmd && <select className="cli-picker" aria-label="Command" value={activeCmd.id}
                onChange={event => setSelectedId(event.target.value)}>
                {filteredCommands.map(cmd => <option key={cmd.id} value={cmd.id}>{cmd.name.replace(/^bluntcode\s+/, '').split(' / ')[0]}</option>)}
              </select>}
            </aside>

            {!activeCmd && <div className="cli-nav-empty">
              <p role="status">No matches for “{search}”.</p>
              <button type="button" className="text-button" onClick={() => setSearch('')}>Show all commands</button>
            </div>}
            {activeCmd && (
              <article key={activeCmd.id} tabIndex={0} aria-label={activeCmd.name} id={activeCmd.id} className="cli-command-card cli-detail">
                <CommandDetail cmd={activeCmd} copiedText={copiedText} copy={copy} />
              </article>
            )}
          </div>
        </div>
      )}


      {/* TAB 2: CI/CD & Automation Recipes */}
      {tab === 'ci' && (
        <div className="cli-ci-list" role="tabpanel" id="cli-panel-ci" aria-labelledby="cli-tab-ci" tabIndex={0}>
          {/* GitHub Actions Card */}
          <section className="cli-ci-card">
            <div className="cli-ci-head">
              <div>
                <strong className="cli-ci-title">GitHub Actions with SARIF Code Scanning</strong>
                <p className="cli-ci-desc">
                  Runs on pull requests and pushes, trips the build on high/critical findings, and uploads OASIS SARIF alerts to GitHub Security tab.
                </p>
              </div>
              <Button variant="outline" size="sm" onClick={() => copy(CI_WORKFLOW_GITHUB)}>
                {copiedText === CI_WORKFLOW_GITHUB ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === CI_WORKFLOW_GITHUB ? 'Copied' : 'Copy YAML'}
              </Button>
            </div>
            <pre className="cli-code-pre">
              <code>{CI_WORKFLOW_GITHUB}</code>
            </pre>
          </section>

          {/* Pre-commit Hook Card */}
          <section className="cli-ci-card">
            <div className="cli-ci-head">
              <div>
                <strong className="cli-ci-title">Git Pre-Commit Hook</strong>
                <p className="cli-ci-desc">
                  Save to <code>.git/hooks/pre-commit</code> to prevent committing vulnerable code or hardcoded secrets locally.
                </p>
              </div>
              <Button variant="outline" size="sm" onClick={() => copy(PRE_COMMIT_HOOK)}>
                {copiedText === PRE_COMMIT_HOOK ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === PRE_COMMIT_HOOK ? 'Copied' : 'Copy Script'}
              </Button>
            </div>
            <pre className="cli-code-pre">
              <code>{PRE_COMMIT_HOOK}</code>
            </pre>
          </section>

          {/* GitLab CI Card */}
          <section className="cli-ci-card">
            <div className="cli-ci-head">
              <div>
                <strong className="cli-ci-title">GitLab CI Pipeline (.gitlab-ci.yml)</strong>
                <p className="cli-ci-desc">
                  Executes automated analysis on Windows runners and saves reports as build artifacts.
                </p>
              </div>
              <Button variant="outline" size="sm" onClick={() => copy(CI_WORKFLOW_GITLAB)}>
                {copiedText === CI_WORKFLOW_GITLAB ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === CI_WORKFLOW_GITLAB ? 'Copied' : 'Copy YAML'}
              </Button>
            </div>
            <pre className="cli-code-pre">
              <code>{CI_WORKFLOW_GITLAB}</code>
            </pre>
          </section>
        </div>
      )}

      {/* TAB 3: Interactive Command Builder */}
      {tab === 'builder' && (
        <section className="cli-builder-card" role="tabpanel" id="cli-panel-builder" aria-labelledby="cli-tab-builder" tabIndex={0}>
          <div className="cli-builder-head">
            <div className="cli-builder-presets" role="group" aria-label="Presets">
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('standard');
                  setBuilderFailOn('high+');
                  setBuilderFormat('sarif');
                  setBuilderOutput('audit.sarif');
                  setBuilderQuiet(false);
                  setBuilderIncremental(false);
                }}
              >
                CI gate (high+)
              </button>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('quick');
                  setBuilderFailOn('none');
                  setBuilderFormat('text');
                  setBuilderOutput('');
                  setBuilderQuiet(true);
                  setBuilderIncremental(true);
                }}
              >
                Quick lint
              </button>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('deep');
                  setBuilderFailOn('high+');
                  setBuilderFormat('markdown');
                  setBuilderOutput('audit.md');
                  setBuilderQuiet(false);
                  setBuilderIncremental(false);
                }}
              >
                Deep audit
              </button>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('pentest');
                  setBuilderFailOn('critical');
                  setBuilderFormat('json');
                  setBuilderOutput('pentest.json');
                  setBuilderQuiet(true);
                  setBuilderIncremental(false);
                }}
              >
                Pentest JSON
              </button>
            </div>
          </div>

          <div className="cli-builder-grid">
            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-target">Target path</label>
              <input
                id="builder-target"
                type="text"
                value={builderTarget}
                onChange={(e) => setBuilderTarget(e.target.value)}
                aria-invalid={builderTargetError ? true : undefined}
                aria-describedby={builderTargetError ? 'builder-target-error' : undefined}
                className="cli-builder-input"
              />
              {builderTargetError && <p id="builder-target-error" role="alert" className="cli-builder-error">{builderTargetError}</p>}
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-profile">Profile</label>
              <select
                id="builder-profile"
                value={builderProfile}
                onChange={(e) => setBuilderProfile(e.target.value)}
                className="cli-builder-select"
              >
                <option value="local">Local (built-in checks)</option>
                <option value="quick">Quick (lint)</option>
                <option value="standard">Standard (recommended)</option>
                <option value="deep">Deep (static rules)</option>
                <option value="pentest">Pentest</option>
              </select>
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-fail-on">Fail when (--fail-on)</label>
              <select
                id="builder-fail-on"
                value={builderFailOn}
                onChange={(e) => setBuilderFailOn(e.target.value)}
                className="cli-builder-select"
              >
                <option value="none">Never</option>
                <option value="critical">Critical only</option>
                <option value="high+">High or critical</option>
                <option value="medium+">Medium or above</option>
                <option value="low+">Low or above</option>
              </select>
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-format">Format (--format)</label>
              <select
                id="builder-format"
                value={builderFormat}
                onChange={(e) => setBuilderFormat(e.target.value)}
                className="cli-builder-select"
              >
                <option value="text">text (terminal table)</option>
                <option value="sarif">sarif (OASIS SARIF 2.1.0 log)</option>
                <option value="github">github (GitHub Actions ::warning/::error)</option>
                <option value="json">json (complete report model)</option>
                <option value="csv">csv (spreadsheet)</option>
                <option value="jsonl">JSON Lines</option>
                <option value="markdown">Markdown</option>
              </select>
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-output">Output file (--output)</label>
              <input
                id="builder-output"
                type="text"
                placeholder="leave empty for stdout"
                value={builderOutput}
                onChange={(e) => setBuilderOutput(e.target.value)}
                aria-invalid={builderOutputError ? true : undefined}
                aria-describedby={builderOutputError ? 'builder-output-error' : undefined}
                className="cli-builder-input"
              />
              {builderOutputError && <p id="builder-output-error" role="alert" className="cli-builder-error">{builderOutputError}</p>}
            </div>

            <div className="cli-builder-checkboxes">
              <label className="cli-builder-check-label">
                <input
                  type="checkbox"
                  checked={builderIncremental}
                  onChange={(e) => setBuilderIncremental(e.target.checked)}
                />
                Incremental Scan (--incremental)
              </label>
              <label className="cli-builder-check-label">
                <input
                  type="checkbox"
                  checked={builderQuiet}
                  onChange={(e) => setBuilderQuiet(e.target.checked)}
                />
                Quiet stderr progress (--quiet)
              </label>
            </div>
          </div>

          {/* Generated Command Box */}
          <div className="cli-generated-wrap">
            <div className="cli-generated-box" role="group" aria-label="Generated command">
              <code className="cli-generated-code">{generatedBuilderCommand || 'Fix the highlighted input before copying this command.'}</code>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => copy(generatedBuilderCommand)}
                disabled={!generatedBuilderCommand}
                className="shrink-0"
              >
                {copiedText === generatedBuilderCommand ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === generatedBuilderCommand ? 'Copied' : 'Copy'}
              </Button>
            </div>
            {/* Live Flag Explainer */}
            <div className="cli-builder-explainer">
              <div className="cli-explainer-item">
                <span className="cli-explainer-dot" />
                <span><strong>Target:</strong> <code>{builderTarget || '.'}</code></span>
              </div>
              <div className="cli-explainer-item">
                <span className="cli-explainer-dot" />
                <span>
                  <strong>Profile:</strong> <code>{builderProfile}</code> (
                  {builderProfile === 'local' && 'Built-in secret and static checks'}
                  {builderProfile === 'quick' && 'Lightweight linters'}
                  {builderProfile === 'standard' && 'Linters, secrets, security and licenses'}
                  {builderProfile === 'deep' && 'Duplicates, complexity and dependencies'}
                  {builderProfile === 'pentest' && 'Deep analyzers plus DAST probe of --target'}
                  )
                </span>
              </div>
              {builderFailOn !== 'none' && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Gate:</strong> Fails build (exit 1) on <code>{builderFailOn}</code> findings</span>
                </div>
              )}
              {builderFormat !== 'text' && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Format:</strong> <code>{builderFormat}</code>{builderOutput ? ` saved to ${builderOutput}` : ' to stdout'}</span>
                </div>
              )}
              {builderIncremental && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Incremental:</strong> Only scans changed files since last completed run</span>
                </div>
              )}
              {builderQuiet && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Quiet:</strong> Progress messages on stderr suppressed</span>
                </div>
              )}
            </div>
          </div>
        </section>
      )}
    </div>
  );
}

function CommandDetail({
  cmd,
  copiedText,
  copy,
}: {
  cmd: CLICommand;
  copiedText: string | null;
  copy: (text: string) => void;
}) {
  return (
    <>
      <div className="cli-terminal-box">
        <code className="cli-terminal-code">
          {cmd.synopsis}
        </code>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => copy(cmd.synopsis)}
          title="Copy synopsis" aria-label={copiedText === cmd.synopsis ? 'Copied' : 'Copy synopsis'}
        >
          {copiedText === cmd.synopsis ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
        </Button>
      </div>

      <p className="cli-cmd-desc">{cmd.description}</p>
      {cmd.subcommands && cmd.subcommands.length > 0 && (
        <div className="cli-subcommands" role="group" aria-label="Subcommands">
          <div className="cli-subcmd-grid">
            {cmd.subcommands.map((sub) => (
              <div key={sub.name} className="cli-subcmd-item">
                <div>
                  <strong>{sub.name}</strong>
                  <span className="cli-subcmd-desc">{sub.desc}</span>
                  <div className="cli-subcmd-syntax">
                    <code>{sub.syntax}</code>
                  </div>
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => copy(sub.syntax)}
                  title="Copy command"
                >
                  {copiedText === sub.syntax ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                </Button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Flag Options Table */}
      {cmd.flags && cmd.flags.length > 0 && (
        <div className="cli-flags-wrap">
          <div className="cli-table-container">
            <table className="cli-table">
              <thead>
                <tr>
                  <th>Flag</th>
                  <th>Description</th>
                  <th>Default</th>
                </tr>
              </thead>
              <tbody>
                {cmd.flags.map((f) => (
                  <tr key={f.flag}>
                    <td className="cli-flag-name"><code>{f.flag}</code><span>{f.type}</span></td>
                    <td className="cli-flag-desc">{f.desc}</td>
                    <td className="cli-flag-def"><code>{f.def || '—'}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Examples */}
      {cmd.examples && cmd.examples.length > 0 && (
        <div className="cli-examples-wrap" role="group" aria-label="Examples">
          <div className="cli-examples-grid">
            {cmd.examples.map((ex, i) => (
              <div key={i} className="cli-example-item">
                <div>
                  <div className="cli-example-title">{ex.title}</div>
                  <code className="cli-example-cmd">{ex.cmd}</code>
                </div>
                <Button variant="ghost" size="sm" onClick={() => copy(ex.cmd)} title="Copy example">
                  {copiedText === ex.cmd ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                </Button>
              </div>
            ))}
          </div>
        </div>
      )}
    </>
  );
}
