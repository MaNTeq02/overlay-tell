"""Store the Telegram API pair in the current Windows user's credential vault."""

import ctypes
from ctypes import wintypes
import sys


TARGET = "TelegramRosterAPI/TelegramAPI"
CRED_TYPE_GENERIC = 1
CRED_PERSIST_LOCAL_MACHINE = 2


class Credential(ctypes.Structure):
    _fields_ = [
        ("Flags", wintypes.DWORD),
        ("Type", wintypes.DWORD),
        ("TargetName", wintypes.LPWSTR),
        ("Comment", wintypes.LPWSTR),
        ("LastWritten", wintypes.FILETIME),
        ("CredentialBlobSize", wintypes.DWORD),
        ("CredentialBlob", wintypes.LPBYTE),
        ("Persist", wintypes.DWORD),
        ("AttributeCount", wintypes.DWORD),
        ("Attributes", ctypes.c_void_p),
        ("TargetAlias", wintypes.LPWSTR),
        ("UserName", wintypes.LPWSTR),
    ]


CredentialPointer = ctypes.POINTER(Credential)


def parse_credentials(raw_id, api_hash):
    api_id = int(raw_id.strip())
    api_hash = api_hash.strip()
    if api_id <= 0 or len(api_hash) != 32 or len(bytes.fromhex(api_hash)) != 16:
        raise ValueError("Invalid Telegram API credentials")
    return api_id, api_hash


def load_credentials():
    if sys.platform != "win32":
        return None
    vault = ctypes.WinDLL("advapi32")
    read = vault.CredReadW
    read.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD,
                     ctypes.POINTER(CredentialPointer)]
    read.restype = wintypes.BOOL
    free = vault.CredFree
    free.argtypes = [ctypes.c_void_p]
    free.restype = None

    credential = CredentialPointer()
    if not read(TARGET, CRED_TYPE_GENERIC, 0, ctypes.byref(credential)):
        return None
    try:
        record = credential.contents
        if not record.UserName or not record.CredentialBlob or record.CredentialBlobSize != 32:
            return None
        api_hash = ctypes.string_at(record.CredentialBlob, record.CredentialBlobSize).decode("ascii")
        return parse_credentials(record.UserName, api_hash)
    except ValueError:
        return None
    finally:
        free(credential)


def save_credentials(api_id, api_hash):
    if sys.platform != "win32":
        return False
    write = ctypes.WinDLL("advapi32").CredWriteW
    write.argtypes = [CredentialPointer, wintypes.DWORD]
    write.restype = wintypes.BOOL
    secret = api_hash.encode("ascii")
    blob = (wintypes.BYTE * len(secret)).from_buffer_copy(secret)
    credential = Credential(
        Type=CRED_TYPE_GENERIC,
        TargetName=TARGET,
        CredentialBlobSize=len(blob),
        CredentialBlob=blob,
        Persist=CRED_PERSIST_LOCAL_MACHINE,
        UserName=str(api_id),
    )
    return bool(write(ctypes.byref(credential), 0))
