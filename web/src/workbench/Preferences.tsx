import { Blocks, Terminal, HardDrive, Info, ShieldCheck, Monitor, RefreshCw, Search } from 'lucide-react';
import { useTask } from './useTask';
import { useState } from 'react';
import { api, type AppSettings } from '../api';
import { useLoad } from '../hooks/useLoad';
import { Pending, Row, Sheet, Toggle, CopyText, type Open, type Panel } from './ui';
import { COMMANDS } from './commands';

export function Preferences({ panel, close, open }: { panel: Panel; close: () => void; open: Open }) {
  const prefs = useLoad(api.settings, []);
  const { busy, run, feedback } = useTask();
  const back = () => open('settings');
  const save = (change: Partial<AppSettings>) =>
    run(async () => {
      await api.saveSettings(change);
      await prefs.reload();
    });
  const s = prefs.data;
  if (panel === 'cli') return <Commands close={close} back={back} />;
  if (panel === 'tools')
    return (
      <Sheet title="Tools" back={back} close={close}>
        <Tools />
      </Sheet>
    );
  if (panel === 'about')
    return (
      <Sheet title="Blunt Code" back={back} close={close}>
        <About />
      </Sheet>
    );
  if (panel === 'storage')
    return (
      <Sheet title="Storage" back={back} close={close}>
        {(['data', 'reports', 'tools', 'logs'] as const).map((k) => (
          <Row key={k} disabled={busy} onClick={() => run(() => api.openFolder(k))} value="Open folder">
            {k.charAt(0).toUpperCase() + k.slice(1)}
          </Row>
        ))}
        {feedback}
      </Sheet>
    );
  if (panel === 'privacy')
    return (
      <Sheet title="AI and privacy" close={close} back={back}>
        {s ? (
          <>
            <Toggle disabled={busy} value={s.offline} change={(offline) => save({ offline })}>
              Offline mode
            </Toggle>
            <p className="muted">Offline mode blocks downloads, cloud AI and update checks.</p>
            <AI settings={s} reload={prefs.reload} />
          </>
        ) : (
          <Pending resource={prefs} />
        )}
        {feedback}
      </Sheet>
    );
  return (
    <Sheet title="Settings" close={close}>
      <div className="settings-group">
        {s ? (
          <>
            <Toggle disabled={busy} value={s.open_browser} change={(open_browser) => save({ open_browser })}>
              <Monitor />
              Open window at startup
            </Toggle>
            <Toggle
              disabled={busy || s.offline}
              value={!!s.update_check && !s.offline}
              change={(update_check) => save({ update_check })}
            >
              <RefreshCw />
              Check for updates
            </Toggle>
          </>
        ) : (
          <Pending resource={prefs} />
        )}
      </div>
      <div className="settings-group">
        <Row onClick={() => open('privacy')} value={s?.offline ? 'Offline' : ''}>
          <ShieldCheck />
          AI and privacy
        </Row>
        <Row onClick={() => open('storage')}>
          <HardDrive />
          Storage
        </Row>
        <Row onClick={() => open('tools')}>
          <Blocks />
          Tools
        </Row>
        <Row onClick={() => open('cli')}>
          <Terminal />
          Commands
        </Row>
        <Row onClick={() => open('about')}>
          <Info />
          About
        </Row>
      </div>
      {feedback}
    </Sheet>
  );
}
function AI({ settings: s, reload }: { settings: AppSettings; reload: () => Promise<void> }) {
  const { busy, run, feedback } = useTask();
  const [cloud, set] = useState(false);
  return (
    <>
      <div className="inline">
        <button className="small" aria-pressed={!cloud} onClick={() => set(false)}>
          Local
        </button>
        <button className="small" aria-pressed={cloud} onClick={() => set(true)}>
          Cloud
        </button>
      </div>
      <form
        key={String(cloud)}
        onSubmit={(e) => {
          e.preventDefault();
          const data = new FormData(e.currentTarget);
          const value = (k: string) => String(data.get(k) ?? '').trim();
          const enabled = data.has('active'),
            endpoint = value('endpoint'),
            model = value('model');
          const provider = s.cloud_ai_provider || 'openai-compatible';
          const form = e.currentTarget;
          void run(async () => {
            await api.saveSettings(
              cloud
                ? {
                    cloud_ai_provider: provider,
                    cloud_ai_enabled: enabled,
                    cloud_ai_endpoint: endpoint,
                    cloud_ai_model: model,
                  }
                : { local_ai_enabled: enabled, local_ai_endpoint: endpoint, local_ai_model: model },
            );
            if (cloud && value('key')) {
              await api.saveCloudAICredential(provider, value('key'));
              (form.elements.namedItem('key') as HTMLInputElement).value = '';
            }
            await reload();
          }, 'Saved');
        }}
      >
        <label className="row">
          Enable explanations
          <input name="active" type="checkbox" defaultChecked={cloud ? s.cloud_ai_enabled : s.local_ai_enabled} />
        </label>
        <label>
          Endpoint
          <input name="endpoint" type="url" defaultValue={cloud ? s.cloud_ai_endpoint : s.local_ai_endpoint} />
        </label>
        <label>
          Model
          <input name="model" defaultValue={cloud ? s.cloud_ai_model : s.local_ai_model} />
        </label>
        {cloud && (
          <>
            <p className="muted">You review each request before any code is sent.</p>
            <label>
              {s.cloud_ai_key_configured ? 'Replace API key' : 'API key'}
              <input
                name="key"
                type="password"
                autoComplete="off"
                disabled={s.cloud_ai_vault_available === false}
              />
            </label>
            {s.cloud_ai_key_configured && (
              <button
                type="button"
                className="text"
                disabled={busy}
                onClick={() => {
                  if (confirm('Remove the stored key?'))
                    void run(async () => {
                      await api.deleteCloudAICredential(s.cloud_ai_provider || 'openai-compatible');
                      await reload();
                    });
                }}
              >
                Remove key…
              </button>
            )}
          </>
        )}
        <button className="small" disabled={busy}>
          Save
        </button>
      </form>
      {feedback}
    </>
  );
}
function About() {
  const meta = useLoad(api.meta, []);
  const [update, set] = useState<Awaited<ReturnType<typeof api.checkUpdate>>>();
  const { busy, run, feedback } = useTask();
  return (
    <>
      {meta.data ? (
        <p>
          Version {meta.data.version} · {meta.data.os}
        </p>
      ) : (
        <Pending resource={meta} />
      )}
      <button className="small" disabled={busy} onClick={() => run(async () => set(await api.checkUpdate()))}>
        Check for updates
      </button>
      {update &&
        (update.available ? (
          <Row disabled={busy} onClick={() => run(api.applyUpdate, 'Restarting…')}>
            Install {update.latest} and restart
          </Row>
        ) : (
          <p>Up to date</p>
        ))}
      {feedback}
    </>
  );
}
function Tools() {
  const tools = useLoad(api.tools, []);
  const [q, set] = useState('');
  const { busy, run, feedback } = useTask();
  if (!tools.data) return <Pending resource={tools} />;
  return (
    <>
      <input
        type="search"
        value={q}
        aria-label="Find a tool"
        placeholder="Find a tool"
        onChange={(e) => set(e.target.value)}
      />
      {feedback}
      {tools.data
        .filter((t) => (t.name || t.id).toLowerCase().includes(q.toLowerCase()))
        .map((t) => (
          <Row
            key={t.id}
            disabled={busy}
            value={t.ready ? t.version || 'Installed' : t.can_install ? 'Install…' : 'Unavailable'}
            onClick={
              t.can_install && !t.ready
                ? () => {
                    if (confirm('Download and install ' + (t.name || t.id) + '?'))
                      void run(async () => {
                        await api.toolAction(t.id, 'install');
                        await tools.reload();
                      });
                  }
                : undefined
            }
          >
            {t.name || t.id}
          </Row>
        ))}
    </>
  );
}
function Commands({ close, back }: { close: () => void; back: () => void }) {
  const [q, setQ] = useState(''),
    [id, choose] = useState('');
  const matches = COMMANDS.filter((c) => (c.name + ' ' + c.description).toLowerCase().includes(q.toLowerCase()));
  const cmd = matches.find((c) => c.id === id) ?? matches[0];
  return (
    <Sheet title="Commands" close={close} back={back} wide>
      <div className="finder docs-search">
        <Search />
        <input
          type="search"
          aria-label="Search commands"
          placeholder="Find a command"
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
      </div>
      {cmd ? (
        <>
          <select
            aria-label="Command"
            className="command-picker"
            value={cmd.id}
            onChange={(e) => choose(e.target.value)}
          >
            {matches.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
          <div className="manual" key={cmd.id}>
            <p>{cmd.description}</p>
            {cmd.examples?.map((x) => (
              <div className="example" key={x.cmd}>
                <div className="pair">
                  {x.title}
                  <CopyText value={x.cmd} />
                </div>
                <pre>{x.cmd}</pre>
              </div>
            ))}
            <details open={!cmd.examples?.length}>
              <summary>Usage</summary>
              <pre>{cmd.synopsis}</pre>
              <CopyText value={cmd.synopsis} />
              {cmd.subcommands?.map((c) => (
                <p key={c.name}>
                  <code>{c.syntax}</code>
                  <span className="desc">{c.desc}</span>
                </p>
              ))}
            </details>
            {!!cmd.flags?.length && (
              <details>
                <summary>Options ({cmd.flags.length})</summary>
                {cmd.flags.map((f) => (
                  <Row key={f.flag} value={f.def}>
                    <span>
                      <code>{f.flag}</code>
                      <span className="desc">{f.desc}</span>
                    </span>
                  </Row>
                ))}
              </details>
            )}
          </div>
        </>
      ) : (
        <p>No matching commands.</p>
      )}
    </Sheet>
  );
}
