
/**
 * Shown when the API refuses this tab's session: the server restarted (every
 * launch mints a new token) or the page was opened without the launcher's
 * sign-in link. Nothing here may call the API.
 */
export function SignedOut() {
  return (
    <div className="farewell">
      <section className="about-card farewell-card" aria-labelledby="signed-out-title">
        <h1 id="signed-out-title">This tab signed out</h1>
        <p>Blunt Code creates a private sign-in link each time it starts. This link has expired.</p>
        <ol className="farewell-steps">
          <li className="farewell-step"><span className="farewell-step-dot" aria-hidden="true" /><span>Open Blunt Code from the Windows Start menu.</span></li>
          <li className="farewell-step"><span className="farewell-step-dot" aria-hidden="true" /><span>Close this tab once the desktop window opens.</span></li>
          <li className="farewell-step"><span className="farewell-step-dot" aria-hidden="true" /><span>Running with <code>--no-browser</code>? Open the <strong>Sign in:</strong> link it prints</span></li>
        </ol>
      </section>
    </div>
  );
}
