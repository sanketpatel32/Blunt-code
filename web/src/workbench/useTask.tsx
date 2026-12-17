import { useRef, useState } from 'react';
import { Failure } from './ui';
import { message } from '../lib/notice';

export function useTask() {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(''),
    [notice, setNotice] = useState('');
  const locked = useRef(false);
  async function run(task: () => Promise<unknown>, success = '') {
    if (locked.current) return;
    locked.current = true;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      await task();
      setNotice(success);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
      locked.current = false;
    }
  }
  const feedback = error ? <Failure error={error} /> : notice ? <p role="status">{notice}</p> : null;
  return { busy, run, feedback };
}
