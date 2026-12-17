import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { establishSession } from './session';
import { Workbench } from './workbench/Workbench';
import { Blank } from './workbench/ui';
import './workbench/app.css';
const root = createRoot(document.getElementById('root')!);
void establishSession().then((state) => {
  root.render(
    <StrictMode>
      {state === 'signed-out' ? (
        <div id="app">
          <Blank title="Open Blunt Code again">
            <p>Start the app on this computer to reconnect.</p>
          </Blank>
        </div>
      ) : (
        <Workbench />
      )}
    </StrictMode>,
  );
});
