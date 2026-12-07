import { useState, type FormEvent } from 'react';
import { KeyRound } from 'lucide-react';
import { api, ApiError } from '../api';
import type { IntegrationHost, IntegrationStatus } from '../types';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { useLoad } from '../hooks/useLoad';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from './ui/card';
import { Input } from './ui/input';
import { ErrorPanel } from './ui';

const HOSTS: Array<{ host: IntegrationHost; label: string; tokenHint: string }> = [
  { host: 'github.com', label: 'GitHub', tokenHint: 'Use a GitHub token that can read the repositories you want Blunt Code to inspect.' },
  { host: 'bitbucket.org', label: 'Bitbucket', tokenHint: 'Enter an access token, or enter an Atlassian email with a Bitbucket user API token.' },
];

export function IntegrationSettings({ notify }: { notify: (notice: Notice) => void }) {
  const workspaces = useLoad(api.workspaces, []);
  const [workspaceID, setWorkspaceID] = useState('');
  const integrations = useLoad((signal) => api.integrations(workspaceID || undefined, { signal }), [workspaceID]);

  return (
    <section aria-labelledby="integrations-heading">
      <h2 id="integrations-heading"><KeyRound className="settings-h2-icon" aria-hidden="true" />Integrations</h2>
      <div className="integration-scope">
        <div>
          <h3>Repository validation scope</h3>
          <p id="integration-scope-hint">Choose a workspace to validate tokens against its origin repository. Validation is separate from account identity, and credentials are sent only to the matching GitHub or Bitbucket API host. Effective credentials resolve in order: environment, encrypted vault, GitHub CLI, Git Credential Manager, then anonymous access.</p>
        </div>
        <div className="integration-scope-control">
          <label htmlFor="integration-workspace-scope">Workspace</label>
          <select
            id="integration-workspace-scope"
            aria-describedby="integration-scope-hint"
            value={workspaceID}
            disabled={workspaces.loading && !workspaces.data}
            onChange={(event) => setWorkspaceID(event.target.value)}
          >
            <option value="">Identity validation only</option>
            {(workspaces.data ?? []).map((workspace) => (
              <option key={workspace.id} value={workspace.id}>{workspace.name || workspace.root_path}</option>
            ))}
          </select>
          {workspaces.error && <p className="integration-error" role="alert">Workspaces could not be loaded: {workspaces.error}</p>}
        </div>
      </div>
      {integrations.error && <ErrorPanel error={integrations.error} retry={integrations.reload} />}
      <div className="integration-grid">
        {integrations.loading && !integrations.data ? (
          <p className="muted" role="status">Loading integration state…</p>
        ) : (
          HOSTS.map((meta) => {
            const view = integrations.data?.find((item) => item.host === meta.host);
            return view ? (
              <IntegrationCard
                key={meta.host}
                meta={meta}
                view={view}
                workspaceID={workspaceID}
                notify={notify}
                onChanged={() => void integrations.reload()}
              />
            ) : null;
          })
        )}
      </div>
    </section>
  );
}

function IntegrationCard({ meta, view, workspaceID, notify, onChanged }: {
  meta: (typeof HOSTS)[number];
  view: IntegrationStatus;
  workspaceID: string;
  notify: (notice: Notice) => void;
  onChanged: () => void;
}) {
  const [editing, setEditing] = useState(false);
  const [token, setToken] = useState('');
  const [email, setEmail] = useState('');
  const [busy, setBusy] = useState<'add' | 'test' | 'remove' | null>(null);
  const [formError, setFormError] = useState('');
  const [formErrorField, setFormErrorField] = useState('');
  const [actionMessage, setActionMessage] = useState('');
  const tokenID = `${meta.host}-token`;
  const emailID = `${meta.host}-email`;
  const tokenHintID = `${meta.host}-token-hint`;
  const errorID = `${meta.host}-error`;

  async function addToken(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy('add');
    setFormError('');
    setFormErrorField('');
    setActionMessage('');
    try {
      await api.saveIntegrationToken(meta.host, {
        token,
        ...(meta.host === 'bitbucket.org' && email.trim() ? { email: email.trim() } : {}),
        ...(workspaceID ? { workspace_id: workspaceID } : {}),
      });
      // Successful secrets leave memory immediately; they are never mirrored to
      // web storage or written back into the DOM by the server response.
      setToken('');
      setEmail('');
      setEditing(false);
      setActionMessage('Token saved. The secret is not shown again.');
      notify({ kind: 'success', text: `${meta.label} token saved.` });
      onChanged();
    } catch (error) {
      setFormError(message(error));
      setFormErrorField(error instanceof ApiError ? error.field ?? (error.code.includes('CREDENTIAL') ? 'token' : '') : '');
    } finally {
      setBusy(null);
    }
  }

  async function testConnection() {
    setBusy('test');
    setFormError('');
    setActionMessage('');
    try {
      const result = await api.testIntegrationToken(meta.host, workspaceID || undefined);
      setActionMessage(testResultMessage(result));
      onChanged();
    } catch (error) {
      const text = message(error);
      setActionMessage(`Test failed: ${text}`);
      notify({ kind: 'error', text });
    } finally {
      setBusy(null);
    }
  }

  async function removeToken() {
    setBusy('remove');
    setFormError('');
    setActionMessage('');
    try {
      await api.deleteIntegrationToken(meta.host);
      setActionMessage('Any stored token was removed. Environment or credential-helper credentials can still apply.');
      notify({ kind: 'success', text: `${meta.label} stored token removal finished.` });
      onChanged();
    } catch (error) {
      const text = message(error);
      setActionMessage(`Remove failed: ${text}`);
      notify({ kind: 'error', text });
    } finally {
      setBusy(null);
    }
  }

  return (
    <Card className="integration-card">
      <CardHeader className="integration-card-header">
        <div>
          <CardTitle>{meta.label}</CardTitle>
          <CardDescription>{meta.host}</CardDescription>
        </div>
        <Badge variant={badgeVariant(view)}>{headline(view)}</Badge>
      </CardHeader>
      <CardContent>
        <dl className="integration-state">
          <div>
            <dt>Source</dt>
            <dd>{sourceLabel(view)}</dd>
          </div>
          <div>
            <dt>Identity</dt>
            <dd>{identityLabel(view)}</dd>
          </div>
          <div>
            <dt>Repository access</dt>
            <dd>{repoAccessLabel(view)}</dd>
          </div>
        </dl>
        {view.message && <p className="integration-message">{view.message}</p>}
        <div className="integration-actions">
          <Button type="button" variant="outline" size="sm" aria-label={editing ? `Close ${meta.label} token form` : `Add ${meta.label} token`} aria-expanded={editing} aria-controls={`${meta.host}-form`} disabled={busy !== null} onClick={() => { setEditing((open) => !open); setFormError(''); setFormErrorField(''); }}>
            {editing ? 'Close' : 'Add'}
          </Button>
          <Button type="button" variant="outline" size="sm" aria-label={`Test ${meta.label} connection`} disabled={busy !== null || !view.connected} onClick={() => void testConnection()}>
            {busy === 'test' ? 'Testing…' : 'Test'}
          </Button>
          <Button type="button" variant="outline" size="sm" aria-label={`Remove ${meta.label} token`} disabled={busy !== null} onClick={() => void removeToken()}>
            {busy === 'remove' ? 'Removing…' : 'Remove'}
          </Button>
        </div>
        <div className="integration-live" role="status" aria-live="polite">{actionMessage}</div>
        {editing && (
          <form className="integration-form" id={`${meta.host}-form`} onSubmit={(event) => void addToken(event)}>
            <div className="integration-field">
              <label htmlFor={tokenID}>{meta.label} token</label>
              <p className="integration-hint" id={tokenHintID}>{meta.tokenHint}</p>
              <Input
                id={tokenID}
                type="password"
                required
                autoComplete="off"
                value={token}
                aria-describedby={formError ? `${tokenHintID} ${errorID}` : tokenHintID}
                aria-invalid={formErrorField === 'token' ? true : undefined}
                onChange={(event) => setToken(event.target.value)}
              />
            </div>
            {meta.host === 'bitbucket.org' && (
              <div className="integration-field">
                <label htmlFor={emailID}>Atlassian email <span className="muted">(optional)</span></label>
                <p className="integration-hint" id={`${emailID}-hint`}>With an email, Blunt Code validates this as a user API token. Without one, it stores a repository access token as unverified until repository use.</p>
                <Input
                  id={emailID}
                  type="email"
                  autoComplete="email"
                  value={email}
                  aria-describedby={formErrorField === 'email' ? `${emailID}-hint ${errorID}` : `${emailID}-hint`}
                  aria-invalid={formErrorField === 'email' ? true : undefined}
                  onChange={(event) => setEmail(event.target.value)}
                />
              </div>
            )}
            {formError && <p className="integration-error" id={errorID} role="alert">{formError}</p>}
            <div className="integration-form-actions">
              <Button type="submit" size="sm" disabled={busy !== null}>{busy === 'add' ? 'Validating…' : 'Save token'}</Button>
              <Button type="button" variant="ghost" size="sm" disabled={busy !== null} onClick={() => { setEditing(false); setFormError(''); setFormErrorField(''); setToken(''); setEmail(''); }}>
                Cancel
              </Button>
            </div>
          </form>
        )}
      </CardContent>
    </Card>
  );
}

function headline(view: IntegrationStatus) {
  if (!view.connected) return 'Anonymous';
  if (view.identity_state === 'error' || view.repo_access === 'error') return 'Error';
  if (view.repo_access === 'unverified' && view.credential_kind === 'bitbucket_access_token') return 'Unverified';
  if (view.identity_state === 'identity_less') return 'Identity-less';
  if (view.repo_access === 'validated' || view.identity_state === 'available') return 'Connected';
  return 'Unverified';
}

function badgeVariant(view: IntegrationStatus): 'default' | 'success' | 'warning' | 'danger' | 'accent' | 'outline' | 'secondary' {
  if (!view.connected) return 'secondary';
  if (view.identity_state === 'error' || view.repo_access === 'error') return 'danger';
  if (view.repo_access === 'validated' || view.identity_state === 'available') return 'success';
  if (view.identity_state === 'identity_less') return view.credential_kind === 'bitbucket_access_token' ? 'warning' : 'accent';
  return 'warning';
}

function sourceLabel(view: IntegrationStatus) {
  switch (view.source) {
    case 'env': return 'Environment variable';
    case 'vault': return 'Encrypted local vault';
    case 'gh': return 'GitHub CLI';
    case 'gcm': return 'Git Credential Manager';
    default: return 'No credential configured';
  }
}

function identityLabel(view: IntegrationStatus) {
  if (view.identity_state === 'anonymous') return 'Anonymous access';
  if (view.identity_state === 'available' && view.identity) return `Signed in as ${view.identity.username}`;
  if (view.identity_state === 'identity_less') return 'Identity-less credential';
  if (view.identity_state === 'error') return 'Identity check failed';
  return 'Identity not checked';
}

function repoAccessLabel(view: IntegrationStatus) {
  if (view.repo_access === 'anonymous') return 'No credential configured';
  if (view.repo_access === 'validated') return view.repository ? `Validated for ${view.repository}` : 'Validated';
  if (view.repo_access === 'error') return 'Repository access check failed';
  return 'Unverified until repository use';
}

function testResultMessage(view: IntegrationStatus) {
  if (view.repo_access === 'validated') return `Test passed: repository access validated${view.repository ? ` for ${view.repository}` : ''}.`;
  if (view.identity_state === 'available' && view.identity) return `Test passed: signed in as ${view.identity.username}.`;
  if (view.identity_state === 'identity_less') return 'Test finished: the credential does not expose an account identity.';
  return 'Test finished: repository access remains unverified without a workspace.';
}
