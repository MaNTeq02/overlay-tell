import ctypes
from ctypes import wintypes
import sys
import unittest
from unittest.mock import patch
from uuid import uuid4

import credentials


class CredentialsTest(unittest.TestCase):
    @unittest.skipUnless(sys.platform == "win32", "Windows Credential Manager required")
    def test_persistent_credentials_can_be_loaded_and_replaced(self):
        target = f"TelegramRosterAPI/Test/{uuid4()}"
        delete = ctypes.WinDLL("advapi32").CredDeleteW
        delete.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD]
        delete.restype = wintypes.BOOL
        self.addCleanup(delete, target, credentials.CRED_TYPE_GENERIC, 0)
        with patch.object(credentials, "TARGET", target):
            self.assertIsNone(credentials.load_credentials())
            first = (12345, "12ab" * 8)
            self.assertTrue(credentials.save_credentials(*first))
            self.assertEqual(credentials.load_credentials(), first)
            second = (54321, "34cd" * 8)
            self.assertTrue(credentials.save_credentials(*second))
            self.assertEqual(credentials.load_credentials(), second)
