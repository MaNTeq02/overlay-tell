"""Generate the update manifest after committing both Windows executables."""
import hashlib
import json
import re
import subprocess
from pathlib import Path


def committed_file(path):
    return subprocess.check_output(["git", "show", f"HEAD:{path}"])


revision = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
version = re.search(rb'^const appVersion = "([0-9.]+)"$', committed_file("update.go"), re.M)
if not version or subprocess.check_output(["git", "status", "--porcelain", "--", "update.go", "downloads/*.exe"]):
    raise SystemExit("Commit the version and both Windows executables first.")

assets = []
for name in ("TelegramCallOverlay.exe", "TelegramCallOverlay-arm64.exe"):
    payload = committed_file(f"downloads/{name}")
    assets.append({
        "name": name,
        "size": len(payload),
        "digest": "sha256:" + hashlib.sha256(payload).hexdigest(),
    })
Path("downloads/update.json").write_text(json.dumps({
    "version": version[1].decode(),
    "revision": revision,
    "assets": assets,
}, indent=2) + "\n", encoding="utf-8")
