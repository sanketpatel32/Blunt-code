import { useEffect, useState } from 'react';
import { FolderOpen, HardDrive, KeyRound, Power, ScanSearch, ShieldCheck, SlidersHorizontal } from 'lucide-react';
import { api, ApiError, type AppSettings } from '../api';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { useLoad } from '../hooks/useLoad';
import { ConfirmationDialog } from '../components/dialogs';
import { FolderIcon } from '../components/icons';
import { IntegrationSettings } from '../components/IntegrationSettings';
import { LOCALES, useT } from '../lib/i18n';
import { PageHeader } from '../components/PageHeader';
import { ErrorPanel } from '../components/ui';
import { Button } from '../components/ui/button';
import { formatBytes } from '../lib/format';

/** Local folders the backend can reveal in the OS file browser, each with the notice for "not created yet". */
const sections = {
  general: SlidersHorizontal, analysis: ScanSearch, integrations: KeyRound, privacy: ShieldCheck,
  dataFolders: FolderOpen, storageCleanup: HardDrive, server: Power,
};
const DATA_FOLDERS = [
  { kind: 'reports', label: 'Reports', missing: 'The reports folder is created after your first scan.' },
  { kind: 'logs', label: 'Logs', missing: 'The logs folder is created when Blunt Code writes its first log.' },
  { kind: 'tools', label: 'Tools', missing: 'The tools folder is created when the first tool is installed.' },
  { kind: 'data', label: 'App data', missing: 'The app data folder is created the first time Blunt Code runs.' },
] as const;

type DataFolder = (typeof DATA_FOLDERS)[number];

/** Local remediation must stay on this machine. The backend enforces the same
 *  boundary; validating here keeps a typo from looking like a saved setting. */
function localEndpointError(value: string, required: boolean): string | undefined {
  const trimmed = value.trim();
  if (!trimmed) return required ? 'Enter the loopback endpoint before enabling local AI.' : undefined;
  let url: URL;
  try { url = new URL(trimmed); } catch { return 'Enter a full URL, for example http://127.0.0.1:11434/v1/chat/completions.'; }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return 'Use an http:// or https:// URL.';
  const host = url.hostname.replace(/^\[|\]$/g, '').toLowerCase();
  const loopbackIp = host === '::1' || /^127(?:\.\d{1,3}){3}$/.test(host);
  const loopbackName = host === 'localhost' || host.endsWith('.localhost');
  if (!loopbackIp && !loopbackName) return 'Local AI only accepts loopback hosts: 127.x.x.x, ::1, or localhost.';
  return undefined;
}


export function SettingsPage({ notify }: { notify: (n: Notice) => void }) {
  const { t, locale, setLocale } = useT();
  const meta = useLoad(api.meta, []);
  const settings = useLoad(api.settings, []);
  const [saving, setSaving] = useState(false);
  const [activeSection, setActiveSection] = useState<keyof typeof sections>('general');
  const [stopOpen, setStopOpen] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [cleanOpen, setCleanOpen] = useState(false);
  const [cleaning, setCleaning] = useState(false);
  const [opening, setOpening] = useState<DataFolder['kind'] | null>(null);
  const [localAIEnabled, setLocalAIEnabled] = useState(false);
  const [localAIEndpoint, setLocalAIEndpoint] = useState('');
  const [localAIModel, setLocalAIModel] = useState('');
  const [cloudAIEnabled, setCloudAIEnabled] = useState(false);
  const [cloudAIProvider, setCloudAIProvider] = useState('openai-compatible');
  const [cloudAIEndpoint, setCloudAIEndpoint] = useState('');
  const [cloudAIModel, setCloudAIModel] = useState('');
  const [cloudAIKey, setCloudAIKey] = useState('');
  const [cloudKeyBusy, setCloudKeyBusy] = useState(false);
  const localEndpointProblem = localEndpointError(localAIEndpoint, localAIEnabled);

  useEffect(() => {
    if (!settings.data) return;
    setLocalAIEnabled(settings.data.local_ai_enabled === true);
    setLocalAIEndpoint(settings.data.local_ai_endpoint ?? '');
    setLocalAIModel(settings.data.local_ai_model ?? '');
    setCloudAIEnabled(settings.data.cloud_ai_enabled === true);
    setCloudAIProvider(settings.data.cloud_ai_provider || 'openai-compatible');
    setCloudAIEndpoint(settings.data.cloud_ai_endpoint ?? '');
    setCloudAIModel(settings.data.cloud_ai_model ?? '');
  }, [settings.data]);

  async function cleanStorage() {
    setCleaning(true);
    try {
      const res = await api.cleanSystem({ all: true });
      setCleanOpen(false);
      const reclaimed = formatBytes(res.reclaimed_bytes);
      notify({
        kind: 'success',
        text: res.reclaimed_bytes > 0
          ? `Storage cleaned: reclaimed ${reclaimed} of disk space.`
          : 'Storage cleaned: caches and logs were already lean.',
      });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
    } finally {
      setCleaning(false);
    }
  }

  async function save(input: Partial<AppSettings>) {
    setSaving(true);
    try {
      await api.saveSettings(input);
      await settings.reload();
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
    } finally {
      setSaving(false);
    }
  }

  async function saveCloudAI() {
    setSaving(true);
    try {
      const provider = cloudAIProvider;
      const key = cloudAIKey.trim();
      if (key) await api.saveCloudAICredential(provider, key);
      await api.saveSettings({ cloud_ai_enabled: cloudAIEnabled, cloud_ai_provider: provider, cloud_ai_endpoint: cloudAIEndpoint.trim(), cloud_ai_model: cloudAIModel.trim() });
      setCloudAIKey('');
      await settings.reload();
      notify({ kind: 'success', text: key ? 'Cloud AI settings and encrypted key saved.' : 'Cloud AI settings saved.' });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
    } finally {
      setSaving(false);
    }
  }

  async function removeCloudAIKey() {
    setCloudKeyBusy(true);
    try {
      await api.deleteCloudAICredential(cloudAIProvider);
      await settings.reload();
      notify({ kind: 'success', text: 'Cloud AI key removed from encrypted storage.' });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
    } finally {
      setCloudKeyBusy(false);
    }
  }

  async function stop() {
    setStopping(true);
    try {
      await api.stopServer();
      setStopOpen(false);
      notify({ kind: 'info', text: 'Blunt Code is stopping. You can close this tab.' });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
      setStopping(false);
    }
  }

  async function openFolder(folder: DataFolder) {
    setOpening(folder.kind);
    try {
      await api.openFolder(folder.kind);
      notify({ kind: 'success', text: `Opened the ${folder.label.toLowerCase()} folder.` });
    } catch (e) {
      if (e instanceof ApiError && e.code === 'FOLDER_NOT_FOUND') {
        notify({ kind: 'info', text: folder.missing });
      } else {
        notify({ kind: 'error', text: message(e) });
      }
    } finally {
      setOpening(null);
    }
  }

  return (
    <div className="page preferences">
      <PageHeader
        title={t('settings.title')}
        meta={saving && <span className="settings-saving" role="status">{t('settings.saving')}</span>}
      />
      {/* A failed GET must not pass hardcoded defaults off as the stored config. */}
      {settings.error && <ErrorPanel error={settings.error} retry={settings.reload} />}
      {meta.error && <ErrorPanel error={meta.error} retry={meta.reload} />}
      <div className="preferences-layout">
        <nav aria-label="Settings sections" className="preferences-nav">
          {(Object.keys(sections) as Array<keyof typeof sections>).map(key => {
            const Icon = sections[key];
            return (
            <button key={key} id={'choose-' + key} type="button" aria-current={activeSection === key ? 'true' : undefined}
              aria-controls={'pref-' + key} onClick={() => setActiveSection(key)}>
              <Icon size={17} aria-hidden="true"/>{key === 'integrations' ? 'Integrations' : t(`settings.${key}`)}
            </button>
          );})}
        </nav>
      <div className="settings-list">
        <section id="pref-general" aria-labelledby="choose-general" hidden={activeSection !== 'general'}>

          <div className="setting">
            <div>
              <div className="setting-label">Open desktop window automatically</div>
              <p>Turn off to run just the local server.</p>
            </div>
            {settings.data ? (
              <Toggle
                on={Boolean(settings.data.open_browser)}
                disabled={saving}
                label="Open desktop window automatically"
                onToggle={() => void save({ open_browser: !(settings.data?.open_browser ?? false) })}
              />
            ) : (
              <span className="muted" role="status">{settings.loading ? 'Loading…' : 'Unavailable'}</span>
            )}
          </div>
          <div className="setting">
            <div>
              <div className="setting-label">Offline mode</div>
              <p>Use installed tools only. Blocks downloads, cloud AI and update checks.</p>
            </div>
            {settings.data ? (
              <Toggle
                on={Boolean(settings.data.offline)}
                disabled={saving}
                label="Offline mode"
                onToggle={() => void save({ offline: !(settings.data?.offline ?? false) })}
              />
            ) : (
              <span className="muted" role="status">{settings.loading ? 'Loading…' : 'Unavailable'}</span>
            )}
          </div>
          <div className="setting">
            <div>
              <div className="setting-label">Check for updates automatically</div>
              <p>Checking api.github.com at startup shares your IP address and app version with GitHub.</p>
            </div>
            {settings.data ? (
              <Toggle
                on={settings.data.update_check === true}
                disabled={saving}
                label="Check for updates automatically"
                onToggle={() => void save({ update_check: !(settings.data?.update_check ?? false) })}
              />
            ) : (
              <span className="muted" role="status">{settings.loading ? 'Loading…' : 'Unavailable'}</span>
            )}
          </div>
          <div className="setting">
            <div>
              <div className="setting-label">{t('common.language')}</div>
              <p>{t('settings.translationScope')}</p>
            </div>
            <div className="setting-control">
              <select aria-label={t('common.language')} value={locale} onChange={event => {
                const choice = LOCALES.find(option => option.value === event.target.value);
                if (choice) setLocale(choice.value);
              }}>
                {LOCALES.map(option => <option key={option.value} value={option.value}>{option.name}</option>)}
              </select>
            </div>
          </div>
        </section>

        <section id="pref-analysis" aria-labelledby="choose-analysis" hidden={activeSection !== 'analysis'}>
          <Setting
            label="Default scan profile"
            description="Workspace scans use the saved profile unless you choose another profile."
            value="Workspace managed"
          />
          <Setting
            label="Include style findings"
            description="Style and formatting findings can be configured with workspace rules."
            value="Workspace managed"
          />
        </section>

        <div hidden={activeSection !== 'integrations'}>
          <IntegrationSettings notify={notify} />
        </div>

        <section id="pref-privacy" aria-labelledby="choose-privacy" hidden={activeSection !== 'privacy'}>
          <details className="ai-preferences">
            <summary>Local AI remediation <span>{settings.data?.local_ai_enabled ? 'On' : 'Off'}</span></summary>
            <div className="setting local-ai-setting">
            <div>
              <p>Off by default. When enabled and explicitly requested on one finding, Blunt Code sends only the rule, title, and a redacted excerpt of up to 20 lines before and after the finding to this loopback OpenAI-compatible endpoint. Secret findings are never sent; responses are read-only.</p>
            </div>
            {settings.data ? (
              <form className="local-ai-form" aria-busy={saving || undefined} onSubmit={(event) => { event.preventDefault(); if (!localEndpointProblem) void save({ local_ai_enabled: localAIEnabled, local_ai_endpoint: localAIEndpoint.trim(), local_ai_model: localAIModel.trim() }); }}>
                <label>
                  <span>Loopback endpoint</span>
                  <input type="url" value={localAIEndpoint} onChange={(event) => setLocalAIEndpoint(event.target.value)} placeholder="http://127.0.0.1:11434/v1/chat/completions" disabled={saving} aria-invalid={Boolean(localEndpointProblem)} aria-describedby="local-ai-endpoint-help" />
                </label>
                <p id="local-ai-endpoint-help" className={localEndpointProblem ? 'field-error' : 'muted'} role={localEndpointProblem ? 'alert' : undefined}>
                  {localEndpointProblem ?? 'Loopback only: 127.x.x.x, ::1, or localhost. Example: http://127.0.0.1:11434/v1/chat/completions'}
                </p>
                <label>
                  <span>Model</span>
                  <input type="text" value={localAIModel} onChange={(event) => setLocalAIModel(event.target.value)} placeholder="local-model" disabled={saving} />
                </label>
                <label className="local-ai-enable">
                  <input type="checkbox" checked={localAIEnabled} onChange={(event) => setLocalAIEnabled(event.target.checked)} disabled={saving} />
                  <span>Enable local AI requests</span>
                </label>
                <Button type="submit" variant="outline" size="sm" disabled={saving || Boolean(localEndpointProblem)}>{saving ? 'Saving…' : 'Save local AI settings'}</Button>
              </form>
            ) : (
              <span className="muted" role="status">{settings.loading ? 'Loading…' : 'Unavailable'}</span>
            )}
            </div>
          </details>
          <details className="ai-preferences">
            <summary>Cloud AI remediation (bring your own key) <span>{settings.data?.cloud_ai_enabled ? 'On' : 'Off'}</span></summary>
            <div className="setting local-ai-setting">
            <div>
              <p>Off by default. Before anything is sent, Blunt Code shows the exact redacted provider payload and its SHA256 values. You must explicitly confirm that preview for each finding; secret findings are never sent, offline mode refuses all cloud requests, and the response is read-only. The key is stored only in the encrypted Windows vault and never in settings.</p>
            </div>
            {settings.data ? (
              <form className="local-ai-form" aria-busy={saving || cloudKeyBusy || undefined} onSubmit={(event) => { event.preventDefault(); void saveCloudAI(); }}>
                <label htmlFor="cloud-ai-provider"><span>Provider</span></label>
                <select id="cloud-ai-provider" value={cloudAIProvider} onChange={(event) => setCloudAIProvider(event.target.value)} disabled={saving || cloudKeyBusy}>
                  <option value="openai-compatible">OpenAI-compatible</option>
                  <option value="anthropic">Anthropic Messages</option>
                </select>
                <label htmlFor="cloud-ai-endpoint"><span>HTTPS endpoint</span></label>
                <input id="cloud-ai-endpoint" type="url" value={cloudAIEndpoint} onChange={(event) => setCloudAIEndpoint(event.target.value)} placeholder={cloudAIProvider === 'anthropic' ? 'https://api.anthropic.com/v1/messages' : 'https://api.openai.com/v1/chat/completions'} disabled={saving || cloudKeyBusy} />
                <label htmlFor="cloud-ai-model"><span>Model</span></label>
                <input id="cloud-ai-model" type="text" value={cloudAIModel} onChange={(event) => setCloudAIModel(event.target.value)} placeholder={cloudAIProvider === 'anthropic' ? 'claude-opus-5-5' : 'gpt-5.2'} disabled={saving || cloudKeyBusy} />
                <label htmlFor="cloud-ai-key"><span>{settings.data.cloud_ai_key_configured ? 'Replace provider key (leave blank to keep it)' : 'Provider key'}</span></label>
                <input id="cloud-ai-key" type="password" value={cloudAIKey} onChange={(event) => setCloudAIKey(event.target.value)} autoComplete="off" disabled={saving || cloudKeyBusy || settings.data.cloud_ai_vault_available === false} />
                {settings.data.cloud_ai_vault_available === false && <p className="muted" role="note">Encrypted cloud AI keys are unavailable on this operating system.</p>}
                <div className="local-ai-enable">
                  <input id="cloud-ai-enable" type="checkbox" checked={cloudAIEnabled} onChange={(event) => setCloudAIEnabled(event.target.checked)} disabled={saving || cloudKeyBusy} />
                  <label htmlFor="cloud-ai-enable"><span>Enable cloud AI after payload confirmation</span></label>
                </div>
                <div className="cloud-ai-actions">
                  <Button type="submit" variant="outline" size="sm" disabled={saving || cloudKeyBusy}>{saving ? 'Saving…' : 'Save cloud AI settings'}</Button>
                  {settings.data.cloud_ai_key_configured && <Button type="button" variant="ghost" size="sm" disabled={saving || cloudKeyBusy} onClick={() => void removeCloudAIKey()}>{cloudKeyBusy ? 'Removing key…' : 'Remove key'}</Button>}
                </div>
              </form>
            ) : (
              <span className="muted" role="status">{settings.loading ? 'Loading…' : 'Unavailable'}</span>
            )}
            </div>
          </details>
          <Setting
            label="Telemetry"
            description="Blunt Code does not send usage analytics or repository data to a cloud service. Bundled analyzers run with their own telemetry and version checks disabled."
            value="Disabled"
          />
        </section>

        {/* Loop 148 · the path is stated once.
            It used to print here AND 40px below in "Data folders", so the page
            opened with the same 34-character string twice and made the reader
            wonder whether they were two different directories. It is one
            directory, and the section that *acts* on it is the right place to
            name it — a settings row that only reports a value is not worth its
            own heading. */}
        <section id="pref-dataFolders" aria-labelledby="choose-dataFolders" hidden={activeSection !== 'dataFolders'}>
          <div className="data-folders">
            <div>
              <div className="setting-label">Open local folders</div>
              <p>Everything Blunt Code keeps (scan history, tool installs, reports) lives in one folder on this computer.</p>
              <code>{meta.data?.data_directory ?? (meta.loading ? 'Loading…' : 'Available from local metadata')}</code>
            </div>
            <div className="folder-buttons">
              {DATA_FOLDERS.map((folder) => (
                <button
                  type="button"
                  key={folder.kind}
                  className="button secondary folder-button"
                  disabled={opening === folder.kind}
                  onClick={() => void openFolder(folder)}
                >
                  <FolderIcon />
                  {opening === folder.kind ? 'Opening…' : folder.label}
                </button>
              ))}
            </div>
          </div>
        </section>

        <section id="pref-storageCleanup" aria-labelledby="choose-storageCleanup" hidden={activeSection !== 'storageCleanup'}>
          <div className="setting">
            <div>
              <div className="setting-label">Clean caches and compact database</div>
              <p>Clear cached vulnerability databases (Trivy), prune logs older than 7 days, and compact the local SQLite database.</p>
            </div>
            <Button type="button" variant="outline" size="sm" disabled={cleaning} onClick={() => setCleanOpen(true)}>
              {cleaning ? 'Cleaning…' : 'Clean & reclaim space'}
            </Button>
          </div>
        </section>

        <section id="pref-server" aria-labelledby="choose-server" hidden={activeSection !== 'server'}>
          <div className="setting danger-setting">
            <div>
              <div className="setting-label">Stop local server</div>
              <p>End this Blunt Code session. Any active scan will be cancelled; your saved workspaces and reports stay on this computer.</p>
            </div>
            <Button type="button" variant="destructive" size="sm" onClick={() => setStopOpen(true)}>
              Stop server
            </Button>
          </div>
        </section>
      </div>

      </div>

      {cleanOpen && (
        <ConfirmationDialog
          tone="primary"
          title="Clean storage and caches?"
          description="This will clear the Trivy vulnerability database cache (which re-downloads only if you run a deep scan), prune scan logs older than 7 days, and defragment the SQLite database. Your saved workspaces, findings, and scan history are completely safe."
          confirmLabel="Clean storage"
          busy={cleaning}
          onCancel={() => setCleanOpen(false)}
          onConfirm={() => void cleanStorage()}
        />
      )}

      {stopOpen && (
        <ConfirmationDialog
          title="Stop Blunt Code?"
          description="The local server will stop and this page will disconnect. You can start Blunt Code again whenever you need it."
          confirmLabel="Stop server"
          busy={stopping}
          onCancel={() => setStopOpen(false)}
          onConfirm={stop}
        />
      )}
    </div>
  );
}

function Setting({ label, description, value, mono }: { label: string; description: string; value: string; /** Paths and ids read better in mono; prose values do not. */ mono?: boolean }) {
  return (
    <div className="setting">
      <div>
        <div className="setting-label">{label}</div>
        <p>{description}</p>
      </div>
      <span className={mono ? 'setting-value-mono' : undefined}>{value}</span>
    </div>
  );
}

/** Accessible switch control for boolean settings. */
function Toggle({ on, onToggle, label, disabled }: { on: boolean; onToggle: () => void; label: string; disabled?: boolean }) {
  return (
    <span className="toggle-cell">
      <button
        type="button"
        role="switch"
        aria-checked={on}
        aria-label={label}
        className={`switch${on ? ' on' : ''}`}
        disabled={disabled}
        onClick={onToggle}
      >
        <span className="knob" aria-hidden="true" />
      </button>
      <span className="switch-state" aria-hidden="true">
        {on ? 'On' : 'Off'}
      </span>
    </span>
  );
}
