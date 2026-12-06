"""Check that the packaged launcher shows its settings and reports readiness."""
from pathlib import Path
import secrets
import socket
import subprocess
import sys
from tempfile import TemporaryDirectory


def check(command, mode, *, disconnect=False):
    token = secrets.token_hex(24)
    with TemporaryDirectory() as work, socket.socket() as listener:
        result = Path(work) / "smoke-test.log"
        listener.bind(("127.0.0.1", 0))
        listener.listen(1)
        listener.settimeout(35)
        port = listener.getsockname()[1]
        options = [f"--{mode}-port", str(port), f"--{mode}-token", token]
        if not disconnect:
            options.extend(["--self-test", str(result)])
        app = subprocess.Popen([*command, *options])
        try:
            stream, _ = listener.accept()
            with stream:
                stream.settimeout(5)
                with stream.makefile("rb") as reader:
                    if reader.readline(128) != (token + "\n").encode("ascii"):
                        raise RuntimeError("Wrong launch token")
                    stream.sendall(b"READY\n")
                    if disconnect:
                        stream.shutdown(socket.SHUT_WR)
                    if app.wait(timeout=20):
                        raise RuntimeError(f"{mode} settings failed its {'disconnect' if disconnect else 'startup'} check")
        except Exception as exc:
            if result.exists():
                raise RuntimeError(result.read_text(encoding="utf-8")) from exc
            raise
        finally:
            if app.poll() is None:
                app.kill()
                app.wait(timeout=10)


if __name__ == "__main__":
    for kind in ("ready", "visual"):
        check(sys.argv[1:], kind)
        check(sys.argv[1:], kind, disconnect=True)
        print(f"{kind} window opened and closed when the launcher disconnected")
