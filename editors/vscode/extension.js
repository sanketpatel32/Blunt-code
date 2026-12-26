'use strict'
const { execFile } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const os = require('node:os')

const levels = ['info', 'low', 'medium', 'high', 'critical']

// Resolve an absolute binary without searching the workspace or starting a shell.
function executable(configured) {
  if (configured) {
    if (!path.isAbsolute(configured)) throw Error('Set an absolute path in bluntcode.executable.')
    return configured
  }
  const win = process.platform === 'win32'
  const dirs = (process.env.PATH || '').split(path.delimiter)
  if (win && process.env.LOCALAPPDATA) dirs.unshift(path.join(process.env.LOCALAPPDATA, 'Programs', 'BluntCode'))
  for (const dir of dirs) {
    if (!path.isAbsolute(dir)) continue
    const file = path.join(dir, win ? 'bluntcode.exe' : 'bluntcode')
    try { if (fs.statSync(file, { throwIfNoEntry: false })?.isFile()) return file } catch { /* Skip inaccessible PATH entries. */ }
  }
  throw Error('Install Blunt Code or set bluntcode.executable to its absolute path.')
}

function scan(root, configured, done, mode = 'scan', jobs = 1) {
  const saved = mode === 'saved' || Boolean(mode.scanID)
  const args = mode === 'history' ? ['trends', '--json', '--limit', '50', root] :
    saved ? ['findings', 'diagnostics', root, ...(mode.scanID ? ['--scan', mode.scanID] : [])] :
    ['scan', root, '--profile', 'local', '--incremental', '--jobs', String(jobs), '--format', 'diagnostics', '--quiet']
  return execFile(executable(configured), args, {
    cwd: os.homedir(), windowsHide: true, maxBuffer: 32 * 1024 * 1024
  }, (error, stdout) => {
    if (mode === 'history') {
      if (error) return done(Error('Cannot load scan history. Check that the folder has been scanned.'))
      let points
      try { points = JSON.parse(stdout).points } catch { /* handled below */ }
      if (!Array.isArray(points)) return done(Error('Invalid scan history.'))
      return done(null, points.filter(p => p.state === 'completed' && p.scan_id).reverse())
    }
    // Exit 1 is a completed scan that tripped a project gate.
    if (error && saved) return done(Error('No completed full scan available. Check the folder and CLI version (0.65+).'))
    if (error && error.code !== 1) return done(Error('Scan incomplete. Check the Blunt Code CLI version (0.64+) and scan coverage.'))
    let report
    try { report = JSON.parse(stdout) } catch { return done(Error('Invalid diagnostics. Check the Blunt Code CLI version (0.64+).')) }
    if (report?.state !== 'completed' || report.timed_out || (!saved && report.profile !== 'local') ||
        !report.scan_id || (mode.scanID && report.scan_id !== mode.scanID) || !Array.isArray(report.diagnostics)) return done(Error('Scan incomplete.'))
    done(null, report)
  })
}

function visibleRows(report, minimum) {
  return report.diagnostics.filter(row => typeof row.file === 'string' &&
    !/[:\\\x00-\x1f]/.test(row.file) && row.file.split('/').every(p => p && p !== '.' && p !== '..') &&
    levels.indexOf(row.severity) >= Math.max(0, levels.indexOf(minimum)))
}

function setup(v, context, run = scan) {
  const { workspace, window } = v
  const problems = v.languages.createDiagnosticCollection('bluntcode')
  const status = window.createStatusBarItem(v.StatusBarAlignment.Left, 10)
  status.name = 'Blunt Code'
  status.command = 'workbench.actions.view.problems'
  let folder, timer, running, report, failure, baseline
  let focus, selection = 0
  let saved = false
  let watching = false
  let pending = false
  const settings = () => workspace.getConfiguration('bluntcode', folder?.uri)
  const candidates = () => visibleRows(report, settings().get('minimumSeverity'))
    .filter(row => !baseline || !row.fingerprint || !baseline.fingerprints.has(row.fingerprint))
  const rows = () => candidates().filter(row => !focus || row.file === focus)
  function render() {
    const groups = new Map()
    const visible = rows()
    const { Error, Warning, Information, Hint } = v.DiagnosticSeverity
    const severity = [Hint, Information, Warning, Error, Error]
    for (const row of visible) {
      const line = Math.max(0, row.line - 1)
      const col = Math.max(0, row.column - 1)
      const item = new v.Diagnostic(new v.Range(line, col, line, col + 1),
        row.title || row.rule || row.analyzer, severity[levels.indexOf(row.severity)])
      item.source = 'Blunt Code'
      item.code = row.analyzer + '/' + row.rule
      if (!groups.has(row.file)) groups.set(row.file, [])
      groups.get(row.file).push(item)
    }
    problems.clear()
    problems.set([...groups].map(([file, items]) => [v.Uri.joinPath(folder.uri, file), items]))
    status.text = (watching ? '$(eye) ' : '') + 'Blunt Code ' + (saved ? 'saved ' : '') +
      (baseline ? 'new ' : '') + (focus ? 'file ' : '') + visible.length + '/' + report.total_findings
    const delta = report.comparison
    status.tooltip = folder.name + ' · ' + report.profile +
      (saved ? ' · Saved ' + report.finished_at : '') + (focus ? ' · File ' + focus : '') +
      (baseline ? ' · Since scan ' + baseline.id : '') + ' · ' + report.duration_ms + ' ms · ' + (watching ? 'Scanning on save' : 'Manual') +
      (!baseline && delta?.available ? ' · ' + delta.new + ' new, ' + delta.fixed + ' fixed' : '') +
      '\nShowing ' + visible.length + ' of ' + report.total_findings + ' findings. Click for Problems.'
  }

  function stop() {
    selection++
    clearTimeout(timer)
    watching = pending = false
    folder = report = failure = baseline = focus = undefined
    problems.clear()
    status.hide()
  }
  function pause() {
    clearTimeout(timer)
    if (pending === 'auto') pending = false
    watching = false
    if (report && !running && !failure) render()
  }
  function request(mode = 'scan') {
    clearTimeout(timer)
    if (running) { pending = mode; return }
    const target = folder
    running = true
    status.text = mode === 'saved' || mode.scanID ? '$(history) Blunt Code loading' : '$(search) Blunt Code scanning'
    status.tooltip = target.name
    status.show()
    function finish(error, result) {
      running = false
      if (pending) {
        const next = pending
        pending = false
        request(next)
        return
      }
      if (folder !== target) return
      failure = error
      if (error) {
        status.text = '$(warning) Blunt Code incomplete'
        status.tooltip = error.message + (report ? ' Showing the previous scan.' : '')
        if (!watching) window.showWarningMessage(status.tooltip)
        return
      }
      saved = mode === 'saved' || Boolean(mode.scanID)
      if (baseline && result.profile !== baseline.profile) baseline = undefined
      report = result
      render()
    }
    try { run(target.uri.fsPath, settings().get('executable'), finish, mode, settings().get('maxJobs')) }
    catch (error) { finish(error) }
  }
  async function select(mode) {
    if (!workspace.isTrusted) return
    const ticket = ++selection
    const folders = workspace.workspaceFolders || []
    if (!folders.length) return window.showInformationMessage('Open a local folder to scan.')
    const next = folders.length === 1 ? folders[0] : await window.showWorkspaceFolderPick()
    if (!next || ticket !== selection) return
    if (next.uri.scheme !== 'file') return window.showWarningMessage('Blunt Code needs a local folder.')
    if (mode === 'history') {
      try {
        const points = await new Promise((resolve, reject) => {
          run(next.uri.fsPath, workspace.getConfiguration('bluntcode', next.uri).get('executable'),
            (err, value) => err ? reject(err) : resolve(value), 'history')
        })
        if (ticket !== selection) return
        if (!points.length) return window.showInformationMessage('No completed full scans in recent history.')
        const pick = await window.showQuickPick(points.map(p => ({
          label: new Date(p.finished_at).toLocaleString() + ' · ' + p.profile,
          description: p.total + ' findings', detail: p.scan_id, scanID: p.scan_id
        })), { placeHolder: 'Open a saved scan without rescanning', matchOnDetail: true })
        if (!pick || ticket !== selection || !workspace.workspaceFolders?.includes(next)) return
        mode = { scanID: pick.scanID }
      } catch (error) {
        if (ticket === selection) window.showWarningMessage(error.message)
        return
      }
    }
    if (folder !== next) stop()
    folder = next
    if (mode === 'saved' || mode.scanID) pause()
    if (mode === 'start') watching = true
    request(mode)
  }
  function change(uri) {
    if (!watching || workspace.getWorkspaceFolder(uri) !== folder) return
    clearTimeout(timer)
    timer = setTimeout(() => request('auto'), settings().get('saveDelay'))
  }
  function toggleBaseline() {
    if (!report || running || failure) return window.showInformationMessage('Load a successful scan first.')
    // Include all severities so lowering the filter cannot turn old issues into new ones.
    baseline = baseline ? undefined : {
      id: report.scan_id, profile: report.profile,
      fingerprints: new Set(report.diagnostics.map(row => row.fingerprint))
    }
    render()
  }
  async function focusFile() {
    if (!report || running || failure) return window.showInformationMessage('Load a successful scan first.')
    const current = report
    const counts = new Map()
    for (const row of candidates()) counts.set(row.file, (counts.get(row.file) || 0) + 1)
    const items = [...counts].sort((a, b) => b[1] - a[1]).map(([file, count]) => ({
      label: file, description: String(count), file
    }))
    const pick = await window.showQuickPick([{ label: 'All files' }, ...items], {
      placeHolder: 'Show findings for one file or restore all files'
    })
    if (!pick || current !== report || running || failure) return
    focus = pick.file
    render()
  }
  async function browse(multiple = false) {
    if (!report || running || failure) return window.showInformationMessage('Load a successful scan first.')
    const current = report
    const list = rows().sort((a, b) => levels.indexOf(b.severity) - levels.indexOf(a.severity))
    if (!list.length) return window.showInformationMessage('No findings match the current filters.')
    const pick = await window.showQuickPick(list.map(row => ({
      label: row.severity + ' · ' + (row.title || row.rule),
      description: row.file + ':' + row.line, detail: row.analyzer + '/' + row.rule, row
    })), {
      canPickMany: multiple, matchOnDescription: true, matchOnDetail: true,
      placeHolder: multiple ? 'Select findings to copy for an agent' : 'Search by file, title, analyzer or rule'
    })
    if (!pick || current !== report || failure || running) return
    const visible = new Set(rows())
    if (multiple) {
      if (!pick.length || pick.some(item => !visible.has(item.row))) return
      return copy(pick.map(item => item.row))
    }
    if (!visible.has(pick.row)) return
    const { file, line, column } = pick.row
    try {
      await window.showTextDocument(v.Uri.joinPath(folder.uri, file), {
        selection: new v.Range(line - 1, column - 1, line - 1, column)
      })
    } catch { window.showWarningMessage('Could not open this file. Scan the folder again to refresh locations.') }
  }
  function copy(selected) {
    if (!report || running || failure) return window.showInformationMessage('Wait for a successful Blunt Code scan before copying findings.')
    const lines = (selected || rows()).map(r => [r.file + ':' + r.line + ':' + r.column, r.severity, r.analyzer + '/' + r.rule, r.fingerprint].join(' '))
    const scope = (selected ? ' · selected' : '') + (focus ? ' · file ' + focus : '') +
      (saved ? ' · saved ' + report.finished_at : '') + (baseline ? ' · since ' + baseline.id : '')
    return v.env.clipboard.writeText(['Blunt Code scan ' + report.scan_id + ' · ' + lines.length + '/' + report.total_findings + scope, ...lines].join('\n'))
  }
  const command = (id, fn) => v.commands.registerCommand('bluntcode.' + id, fn)
  context.subscriptions.push({dispose: stop}, status, problems,
    command('scan', () => select('scan')), command('start', () => select('start')),
    command('saved', () => select('saved')), command('pause', pause),
    command('history', () => select('history')), command('focus', focusFile),
    command('baseline', toggleBaseline), command('browse', () => browse()),
    command('copySelected', () => browse(true)),
    command('stop', stop), command('copy', () => copy()),
    workspace.onDidSaveTextDocument(doc => change(doc.uri)),
    workspace.onDidCreateFiles(e => e.files.forEach(change)),
    workspace.onDidDeleteFiles(e => e.files.forEach(change)),
    workspace.onDidRenameFiles(e => e.files.forEach(f => { change(f.oldUri); change(f.newUri) })),
    workspace.onDidChangeWorkspaceFolders(e => { selection++; if (e.removed.includes(folder)) stop() }),
    workspace.onDidChangeConfiguration(e => { if (report && !failure && !running && e.affectsConfiguration('bluntcode.minimumSeverity')) render() }))
}

module.exports = { activate: context => setup(require('vscode'), context), setup, scan, visibleRows }
