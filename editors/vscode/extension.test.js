'use strict'
const test = require('node:test')
const assert = require('node:assert/strict')
const { setTimeout: wait } = require('node:timers/promises')
const { setup, visibleRows } = require('./extension')
const row = { file:'lib/a b.yaml', line:3, column:2, severity:'medium', analyzer:'correctness',
  rule:'duplicate-yaml-key', title:'Duplicate YAML key', fingerprint:'abc' }
const report = { scan_id:'one', diagnostics:[row], total_findings:1, duration_ms:8 }

test('limits editor paths and filters by severity', () => {
  const diagnostics = ['../outside', 'lib/../oops', 'C:/oops', '/root', 'lib\\bad', 'bad\nname', row.file]
    .map(file => ({ ...row, file }))
  assert.deepEqual(visibleRows({diagnostics}, 'medium'), [row])
  assert.deepEqual(visibleRows(report, 'high'), [])
})

function harness() {
  const folder = { name:'demo', uri:{ scheme:'file', fsPath:'/demo' } }
  const commands = {}, events = {}, runs = [], status = { show(){}, hide(){} }
  const settings = { minimumSeverity:'info', saveDelay:1 }
  const h = { commands, events, runs, status, folder, settings, modes:[] }
  const workspace = {
    isTrusted:true, workspaceFolders:[folder], getWorkspaceFolder:uri => uri.folder,
    getConfiguration:() => ({get:key => settings[key]})
  }
  h.workspace = workspace
  for (const key of ['SaveTextDocument','CreateFiles','DeleteFiles','RenameFiles','ChangeWorkspaceFolders','ChangeConfiguration']) {
    workspace['onDid' + key] = fn => { events[key] = fn }
  }
  setup({
    workspace,
    window:{createStatusBarItem:() => status, showInformationMessage:m => { h.info = m },
      showQuickPick:items => items[0], showTextDocument:(uri, options) => { h.opened = [uri, options.selection.coords] }},
    languages:{createDiagnosticCollection:() => ({
      clear:() => { h.entries = [] }, set:entries => { h.entries = entries }
    })},
    env:{clipboard:{writeText:text => { h.clip = text }}},
    commands:{registerCommand:(key, fn) => { commands[key.split('.')[1]] = fn }},
    StatusBarAlignment:{Left:1}, DiagnosticSeverity:{Warning:1},
    Range:class { constructor(...args) { this.coords = args } },
    Diagnostic:class { constructor(range, message, severity) { Object.assign(this,{range,message,severity}) } },
    Uri:{joinPath:(base,file) => base.fsPath + '/' + file}
  }, {subscriptions:[]}, (root, exe, done, mode) => { h.modes.push(mode); runs.push(done) })
  return h
}

test('maps coordinates, copies references only and clears resolved findings', async () => {
  const h = harness()
  await h.commands.scan()
  h.runs[0](null, report)
  assert.equal(h.entries[0][0], '/demo/lib/a b.yaml')
  assert.deepEqual(h.entries[0][1][0].range.coords, [2,1,2,2])
  assert.equal(h.entries[0][1][0].severity, 1)
  h.commands.copy()
  assert.match(h.clip, /one .*1\/1\nlib\/a b.yaml:3:2 medium correctness\/duplicate-yaml-key abc/)
  assert.ok(!h.clip.includes(row.title))
  h.settings.minimumSeverity = 'high'
  h.events.ChangeConfiguration({affectsConfiguration:() => true})
  assert.deepEqual(h.entries, [])
  assert.match(h.status.text, /0\/1/)
  await h.commands.scan()
  h.runs[1](null, {...report, diagnostics:[], total_findings:0})
  assert.match(h.status.text, /0\/0/)
})

test('coalesces edits, keeps last good results on failure and ignores late completions', async () => {
  const h = harness()
  h.workspace.isTrusted = false
  await h.commands.start()
  assert.equal(h.runs.length, 0)
  h.workspace.isTrusted = true
  await h.commands.start()
  const uri = {folder:h.folder}
  h.events.SaveTextDocument({uri})
  h.events.RenameFiles({files:[{oldUri:uri,newUri:uri}]})
  await wait(12)
  assert.equal(h.runs.length, 1)
  h.runs[0](null, report)
  assert.equal(h.runs.length, 2)
  h.runs[1](null, report)
  h.events.DeleteFiles({files:[uri]})
  await wait(12)
  h.runs[2](Error('failed'))
  assert.equal(h.entries.length, 1)
  assert.match(h.status.tooltip, /previous/)
  h.commands.copy()
  assert.equal(h.clip, undefined)
  await h.commands.scan()
  h.commands.stop()
  h.runs[3](null, report)
  h.events.SaveTextDocument({uri})
  await wait(12)
  assert.equal(h.runs.length, 4)
  assert.deepEqual(h.entries, [])
})

test('saved results stop the watcher, identify historical data and never start a fresh scan', async () => {
  const h = harness()
  await h.commands.start()
  await h.commands.saved()
  h.runs[0](null, report)
  assert.deepEqual(h.modes, ['start', 'saved'])
  h.runs[1](null, { ...report, profile:'deep', finished_at:'2026-12-27T10:00:00Z' })
  assert.match(h.status.text, /saved/)
  h.commands.copy()
  assert.match(h.clip, /saved 2026-12-27/)
  h.events.SaveTextDocument({uri:{folder:h.folder}})
  await wait(12)
  assert.equal(h.runs.length, 2)
})

test('baseline survives line moves and severity changes, picker opens most severe result', async () => {
  const h = harness()
  await h.commands.scan()
  h.settings.minimumSeverity = 'high'
  h.runs[0](null, report)
  h.commands.baseline()
  h.settings.minimumSeverity = 'info'
  await h.commands.scan()
  h.runs[1](null, { ...report, scan_id:'two', total_findings:3, diagnostics:[
    {...row, line:17}, {...row, fingerprint:'def'}, {...row, file:'z.yaml', fingerprint:'xyz', severity:'high'}
  ] })
  assert.match(h.status.text, /new 2\/3/)
  h.commands.copy()
  assert.match(h.clip, /since one/)
  assert.ok(!h.clip.includes('abc'))
  await h.commands.browse()
  assert.deepEqual(h.opened, ['/demo/z.yaml',[2,1,2,2]])
  h.commands.baseline()
  assert.match(h.status.text, /3\/3/)
  h.commands.baseline()
  await h.commands.saved()
  h.runs[2](null, { ...report, profile:'standard' })
  assert.match(h.status.text, /1\/1/)
})

test('pause cancels queued auto scans and retains markers', async () => {
  const h = harness()
  await h.commands.start()
  h.events.SaveTextDocument({uri:{folder:h.folder}})
  await wait(12)
  h.commands.pause()
  h.runs[0](null,report)
  assert.equal(h.runs.length,1)
  assert.equal(h.entries.length,1)
  assert.match(h.status.tooltip,/Manual/)
})
