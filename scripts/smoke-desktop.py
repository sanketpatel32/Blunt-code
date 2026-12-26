"""Windows desktop smoke test. Run with Python 3.10+ and a built bluntcode.exe."""

from contextlib import contextmanager
import ctypes as win
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time


kernel = win.WinDLL("kernel32", use_last_error=True)
user = win.WinDLL("user32")
user.GetPropW.argtypes = (win.c_void_p, win.c_wchar_p)
user.GetPropW.restype = win.c_void_p


def app_windows(pid):
    visible = []

    @win.WINFUNCTYPE(win.c_bool, win.c_void_p, win.c_void_p)
    def collect(hwnd, _):
        owner = win.c_ulong()
        user.GetWindowThreadProcessId(hwnd, win.byref(owner))
        if owner.value == pid and user.IsWindowVisible(hwnd):
            visible.append(hwnd)
        return True

    user.EnumWindows(collect, 0)
    return visible


@contextmanager
def isolated_profile():
    profile = tempfile.TemporaryDirectory()
    try:
        yield profile.name
    finally:
        # WebView2 can still be releasing its cache after WM_CLOSE.
        for attempt in range(20):
            try:
                profile.cleanup()
                break
            except OSError as error:
                # Cache files can be locked or created while rmtree walks.
                if error.winerror not in (5, 32, 145) or attempt == 19:
                    raise
                time.sleep(0.25)


def check(exe, hidden):
    startup = subprocess.STARTUPINFO()
    if hidden:
        startup.dwFlags |= subprocess.STARTF_USESHOWWINDOW
        startup.wShowWindow = subprocess.SW_HIDE
    with isolated_profile() as root:
        data = Path(root) / "BluntCode"
        env = dict(os.environ, LOCALAPPDATA=root)
        app = subprocess.Popen(
            [exe, "--port", "0"], env=env, startupinfo=startup,
            creationflags=subprocess.CREATE_NEW_CONSOLE if hidden else 0,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        try:
            deadline = time.monotonic() + 30
            while time.monotonic() < deadline:
                assert app.poll() is None, "desktop exited before startup"
                windows = app_windows(app.pid)
                if len(windows) == 1 and user.GetPropW(windows[0], "BluntCode.ServerPort"):
                    break
                time.sleep(0.1)
            else:
                raise TimeoutError("expected one visible desktop window")

            if kernel.AttachConsole(app.pid):
                kernel.FreeConsole()
                raise AssertionError("desktop still owns a console")
            assert win.get_last_error() == 6, "unexpected AttachConsole failure"
            again = subprocess.run([exe], env=env, capture_output=True, timeout=10, check=True)
            assert not again.stdout and not again.stderr, "unexpected output from second launch"
            assert app_windows(app.pid) == windows, "second launch replaced the window"

            user.PostMessageW(windows[0], 0x0010, 0, 0)  # WM_CLOSE
            output, errors = app.communicate(timeout=30)
            assert app.returncode == 0 and not output and b"#token=" not in errors
            assert not (data / "server.token").exists() and not (data / "server.port").exists()
        finally:
            if app.poll() is None:
                app.kill()
                app.wait()
    print("Passed:", "hidden installer launch" if hidden else "desktop launch")


if __name__ == "__main__":
    if len(sys.argv) == 2:
        # Simulate Explorer. Detach the test driver, leaving the app free to
        # allocate a console if its embedded manifest regresses.
        result = subprocess.run(
            [sys.executable, __file__, sys.argv[1], "--driver"],
            creationflags=subprocess.DETACHED_PROCESS, capture_output=True,
        )
        sys.stdout.buffer.write(result.stdout)
        sys.stderr.buffer.write(result.stderr)
        sys.exit(result.returncode)
    if len(sys.argv) != 3 or sys.argv[2] != "--driver":
        sys.exit("Usage: python scripts/smoke-desktop.py path-to-bluntcode.exe")
    executable = Path(sys.argv[1]).resolve(strict=True)
    check(executable, hidden=False)
    check(executable, hidden=True)
