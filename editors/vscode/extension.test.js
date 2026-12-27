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

function harness(preview) {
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
  const window = h.window = {createStatusBarItem:() => status, showInformationMessage:m => { h.info = m },
    showWarningMessage:m => { h.warning = m },
      showQuickPick:(items, options) => h.pick ? h.pick(items, options) : items[0], showTextDocument:(uri, options) => { h.opened = [uri, options.selection.coords] }}
  setup({
    workspace, window,
    Location:class { constructor(uri, range) { Object.assign(this,{uri,range}) } },
    DiagnosticRelatedInformation:class { constructor(location, message) { Object.assign(this,{location,message}) } },
    languages:{createDiagnosticCollection:() => ({
      clear:() => { h.entries = [] }, set:entries => { h.entries = entries }
    })},
    env:{clipboard:{writeText:text => { h.clip = text }}},
    commands:{registerCommand:(key, fn) => { commands[key.split('.')[1]] = fn }},
    StatusBarAlignment:{Left:1}, DiagnosticSeverity:{Warning:1},
    Range:class { constructor(...args) { this.coords = args } },
    Diagnostic:class { constructor(range, message, severity) { Object.assign(this,{range,message,severity}) } },
    Uri:{joinPath:(base,file) => base.fsPath + '/' + file}
  }, {subscriptions:[]}, (root, exe, done, mode) => { h.modes.push(mode); runs.push(done) }, preview)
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

test('history opens the chosen scan ID, labels it saved and pauses automatic scans', async () => {
  const h = harness()
  await h.commands.start()
  h.runs[0](null, report)
  h.pick = items => items[1]
  const choice = h.commands.history()
  h.runs[1](null, ['one','older'].map(scan_id => ({scan_id, profile:'local', total:2, finished_at:'2026-12-27T10:00:00Z'})))
  await choice
  assert.deepEqual(h.modes, ['start','history',{scanID:'older'}])
  h.runs[2](null, {...report, scan_id:'older', finished_at:'2026-12-27T10:00:00Z'})
  assert.match(h.status.text,/saved/)
  assert.match(h.status.tooltip,/Manual/)
  h.commands.copy()
  assert.match(h.clip,/scan older/)
})

test('cancelled and superseded history choices cannot replace the current view', async () => {
  const h = harness()
  await h.commands.scan()
  h.runs[0](null,report)
  h.pick = () => undefined
  const cancelled = h.commands.history()
  h.runs[1](null,[{scan_id:'a'}])
  await cancelled
  assert.equal(h.entries.length,1)
  h.pick = items => items[0]
  const late = h.commands.history()
  h.commands.stop()
  h.runs[2](null,[{scan_id:'b'}])
  await late
  assert.equal(h.runs.length,3)
  assert.deepEqual(h.entries,[])
})

test('file filter ranks by count and applies to Problems, browse and both copy commands', async () => {
  const h = harness()
  await h.commands.scan()
  h.runs[0](null,{...report,total_findings:3,diagnostics:[
    {...row,file:'other.yaml',fingerprint:'other'},row,{...row,line:7,fingerprint:'xyz'}
  ]})
  h.pick = items => items[1]
  await h.commands.focus()
  assert.equal(h.entries.length,1)
  assert.equal(h.entries[0][1].length,2)
  h.commands.copy()
  assert.match(h.clip,/2\/3/)
  assert.ok(!h.clip.includes('other.yaml'))
  await h.commands.browse()
  assert.deepEqual(h.opened,['/demo/lib/a b.yaml',[6,1,6,2]])
  h.pick = (items,options) => {
    assert.ok(options.canPickMany)
    return [items[1]]
  }
  await h.commands.copySelected()
  assert.match(h.clip,/1\/3 · selected/)
  assert.match(h.clip,/xyz/)
  assert.ok(!h.clip.includes('abc') && !h.clip.includes(row.title))
  h.pick = items => items[0]
  await h.commands.focus()
  assert.equal(h.entries.length,2)
})

test('do not copy stale or cancelled selections', async () => {
  const h = harness()
  await h.commands.scan()
  h.runs[0](null,report)
  h.pick = () => []
  await h.commands.copySelected()
  assert.equal(h.clip, undefined)
  let choose
  h.pick = items => new Promise(resolve => { choose = () => resolve(items) })
  const old = h.commands.copySelected()
  await h.commands.scan()
  h.runs[1](null,{...report,scan_id:'two'})
  choose()
  await old
  assert.equal(h.clip, undefined)
})

test('editor shows guidance and a safe clickable original location', async () => {
  const h = harness()
  await h.commands.scan()
  h.runs[0](null, {...report,diagnostics:[
    {...row,hint:'Keep one entry.',first_file:'lib/other.yaml',first_line:2},
    {...row,first_file:'../outside',first_line:1}
  ]})
  const [a,b] = h.entries[0][1]
  assert.match(a.message,/Keep one entry/)
  assert.equal(a.relatedInformation[0].location.uri,'/demo/lib/other.yaml')
  assert.deepEqual(a.relatedInformation[0].location.range.coords,[1,0,1,1])
  assert.equal(b.relatedInformation,undefined)
})

test('buffer preview uses unsaved text and drops stale replies without scheduling scans', async () => {
  const h = harness(async (_,file,text) => {
    assert.equal(file,row.file)
    assert.equal(text,'unsaved')
    return [row]
  })
  const doc = {
    uri:{scheme:'file',folder:h.folder,fsPath:'/demo/'+row.file},
    lineCount:1, lineAt:()=>({range:{end:8}}), offsetAt:()=>8,
    version:1, getText:()=>'unsaved'
  }
  h.window.activeTextEditor = {document:doc}
  const old = h.commands.checkCurrent()
  doc.version++
  await old
  assert.equal(h.opened,undefined)
  await h.commands.checkCurrent()
  assert.deepEqual(h.opened[1],[2,1,2,2])
  assert.equal(h.runs.length,0)
  assert.equal(h.clip,undefined)
})

function activeBuffer(h, file, text) {
  const lines = text.split('\n')
  const doc = {
    uri:{scheme:'file',folder:h.folder,fsPath:'/demo/'+file}, version:1, lineCount:lines.length,
    getText:() => text, offsetAt:pos => pos,
    lineAt:i => {
      const start = lines.slice(0,i).reduce((n,line) => n+line.length+1,0)
      const end = start+lines[i].length
      return {text:lines[i].replace(/\r$/, ''), range:{end}, rangeIncludingLineBreak:{start,end:end+1}}
    }
  }
  h.window.activeTextEditor = {document:doc,edit:async fn => {
    fn({delete:range => {h.edited=text.slice(0,range.start)+text.slice(range.end)}})
    return true
  }}
  return doc
}

test('secret preview jumps to a Unicode location without exposing source or scanning', async () => {
  const h = harness(async (_,file,text,mode) => {
    assert.equal(mode,'--secrets')
    assert.equal(text,'🔑 demo')
    return {diagnostics:[{line:1,column:3,title:'Possible secret'}],masked_lines:[1]}
  })
  activeBuffer(h,'draft.js','🔑 demo')
  h.pick = items => {
    assert.ok(!JSON.stringify(items).includes('demo'))
    return items[0]
  }
  await h.commands.checkSecrets()
  assert.deepEqual(h.opened[1],[0,3,0,4])
  assert.equal(h.runs.length,0)
  assert.equal(h.clip,undefined)
})

function selectSnippet(h, text, snippet, startLine) {
  const doc = activeBuffer(h,'draft.js',text)
  const editor = h.window.activeTextEditor
  const range = {start:{line:startLine},isEqual:other => other === range}
  editor.selection = range
  editor.selections = [range]
  doc.getText = selection => selection === range ? snippet : text
  return editor
}

test('masked copy checks the entire file and only copies the selection, including partial sensitive lines', async () => {
  const text = 'outside\r\nkey start\r\nbody\r\nend\r\nsafe\r\noutside'
  const h = harness(async (_,file,input,mode) => {
    assert.equal(input,text)
    assert.equal(mode,'--secrets')
    return {diagnostics:[{line:2}],masked_lines:[2,3,4]}
  })
  selectSnippet(h,text,'ody\r\nend\r\nsafe\r\n',2)
  await h.commands.copyMasked()
  assert.equal(h.clip,'***\r\n***\r\nsafe\r\n')
  assert.equal(h.edited,undefined)
  assert.equal(h.runs.length,0)
})

test('masked copy fails closed on changes, errors, invalid results and cancelled plain copies', async () => {
  for (const mode of ['edited','moved','untrusted','failed','invalid','missing','cancelled','confirmed']) {
    const h = harness(async () => {
      if (mode === 'edited') editor.document.version++
      if (mode === 'moved') editor.selection = {}
      if (mode === 'untrusted') h.workspace.isTrusted = false
      if (mode === 'failed') throw Error('incomplete')
      if (mode === 'invalid') return {diagnostics:[],masked_lines:[2]}
      if (mode === 'missing') return {diagnostics:[{line:1}],masked_lines:[]}
      if (mode === 'cancelled' || mode === 'confirmed') return {diagnostics:[],masked_lines:[]}
      return {diagnostics:[{line:1}],masked_lines:[1]}
    })
    const editor = selectSnippet(h,'plain','plain',0)
    if (mode === 'confirmed') h.window.showWarningMessage = () => 'Copy unchanged'
    await h.commands.copyMasked()
    assert.equal(h.clip,mode === 'confirmed' ? 'plain' : undefined,mode)
  }
})

test('cleanup verifies an adjacent duplicate before a single editor edit', async () => {
  for (const [file,rule,text,want] of [
    ['a.yaml','duplicate-yaml-key','port: 8\nport: 8\n','port: 8\n'],
    ['.env.local','duplicate-env-key','PORT=8\r\nPORT=8','PORT=8'],
    ['a.jsonc','duplicate-json-key','{\n "port": 8,\n "port": 8\n}','{\n "port": 8\n}']
  ]) {
    const line = file.endsWith('jsonc') ? 3 : 2
    const calls = []
    const h=harness(async (_,name,content) => {
      calls.push(content)
      return content===text ? [{...row,rule,line,first_line:line-1}] : []
    })
    activeBuffer(h,file,text)
    await h.commands.cleanDuplicate()
    assert.deepEqual(calls,[text,want])
    assert.equal(h.edited,want)
    assert.equal(h.runs.length,0)
  }
})

test('cleanup refuses differing, commented, interpolated and compound entries', async () => {
  for (const [rule,text] of [
    ['duplicate-yaml-key','port: 1\nport: 2'],
    ['duplicate-yaml-key','a: &x value\na: &x value'],
    ['duplicate-yaml-key','port: 8 # note\nport: 8 # note'],
    ['duplicate-env-key','PATH=$PATH\nPATH=$PATH'],
    ['duplicate-json-key','"x": 1,"y": 2,\n"x": 1,"y": 2'],
    ['duplicate-json-key','"a": {"b": 1},\n"a": {"b": 1}']
  ]) {
    const h=harness(async () => [{...row,rule,line:2,first_line:1}])
    activeBuffer(h,'test.yaml',text)
    await h.commands.cleanDuplicate()
    assert.equal(h.edited,undefined)
    assert.match(h.info,/No identical/)
  }
})

test('cancelled, stale, failed or regressing cleanup does not modify text', async () => {
  for (const mode of ['cancel','stale','error','new','same']) {
    const duplicate={...row,line:2,first_line:1}
    const h=harness(async (_,file,text) => {
      if (text.includes('\n')) return [duplicate]
      if (mode==='error') throw Error('invalid config')
      if (mode==='stale') doc.version++
      return mode==='new' ? [{rule:'new'}] : mode==='same' ? [duplicate] : []
    })
    const doc=activeBuffer(h,'test.yaml','port: 8\nport: 8')
    if (mode==='cancel') h.pick=()=>undefined
    await h.commands.cleanDuplicate()
    assert.equal(h.edited,undefined,mode)
  }
})

test('job order chooses a job in the current buffer without scanning', async () => {
  const h=harness(async (_,file,text,plan) => {
    assert.equal(plan,'--workflow-plan')
    return [{id:'test',line:2,stage:1,needs:[]},{id:'build',line:3,stage:2,needs:['test']}]
  })
  activeBuffer(h,'.github/workflows/test.yaml','jobs:\n  test: {}\n  build: {needs: test}')
  h.pick=items => {
    assert.match(items[1].label,/Stage 2/)
    assert.match(items[1].detail,/Needs test/)
    return items[1]
  }
  await h.commands.workflowPlan()
  assert.deepEqual(h.opened[1],[2,0,2,0])
  assert.equal(h.runs.length,0)
})
