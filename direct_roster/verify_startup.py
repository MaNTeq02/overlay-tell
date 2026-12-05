"""Check that the packaged launcher shows its settings and reports readiness."""
import secrets
import socket
import subprocess
import sys


def check(executable, mode):
    token = secrets.token_hex(24)
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        listener.listen(1)
        listener.settimeout(35)
        port = listener.getsockname()[1]
        app = subprocess.Popen([executable, "--self-test", f"--{mode}-port", str(port),
                                f"--{mode}-token", token])
        try:
            stream, _ = listener.accept()
            with stream:
                stream.settimeout(5)
                with stream.makefile("rb") as reader:
                    if reader.readline(128) != (token + "\n").encode("ascii"):
                        raise RuntimeError("Wrong launch token")
                    stream.sendall(b"READY\n")
                    if app.wait(timeout=20):
                        raise RuntimeError(f"{mode} settings failed to open")
        finally:
            if app.poll() is None:
                app.kill()
                app.wait(timeout=10)


if __name__ == "__main__":
    for kind in ("ready", "visual"):
        check(sys.argv[1], kind)
        print(f"{kind} window opened and completed its startup check")
