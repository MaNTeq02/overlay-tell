import asyncio
from concurrent.futures import Future
from queue import SimpleQueue
from types import SimpleNamespace
import unittest
from unittest.mock import AsyncMock, patch

from main import TelegramSource


class TelegramSourceTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.events = SimpleQueue()
        self.source = TelegramSource(self.events)

    def run_source(self, operation):
        return asyncio.wrap_future(asyncio.run_coroutine_threadsafe(operation, self.source.loop))

    async def asyncTearDown(self):
        await self.run_source(self.source.shutdown())
        self.source.loop.call_soon_threadsafe(self.source.loop.stop)
        self.source.worker.join(timeout=2)
        self.assertFalse(self.source.worker.is_alive())

    async def test_cancelled_qr_releases_the_session_and_can_retry(self):
        waiting = Future()

        async def scan():
            waiting.set_result(None)
            await asyncio.Event().wait()

        qr = SimpleNamespace(url="tg://login?fixture", wait=scan)
        first = SimpleNamespace(connect=AsyncMock(), disconnect=AsyncMock(),
                                is_user_authorized=AsyncMock(return_value=False),
                                qr_login=AsyncMock(return_value=qr))
        second = SimpleNamespace(connect=AsyncMock(), disconnect=AsyncMock(),
                                 is_user_authorized=AsyncMock(return_value=True))
        route = SimpleNamespace(telethon_proxy=lambda: None)
        with patch("main.SESSION_DIR"), patch("main.TelegramClient", side_effect=[first, second]), \
                patch("main.save_credentials", return_value=True) as save_credentials, \
                patch.object(self.source, "refresh_groups", new_callable=AsyncMock):
            operation = self.run_source(self.source.connect(1, "fixture", route))
            await asyncio.wait_for(asyncio.wrap_future(waiting), timeout=2)
            self.source.loop.call_soon_threadsafe(self.source.cancel_connect)
            await asyncio.wait_for(operation, timeout=2)
            first.disconnect.assert_awaited_once()
            self.assertIsNone(self.source.client)
            save_credentials.assert_not_called()
            await self.run_source(self.source.connect(1, "fixture", route))
            self.assertIs(self.source.client, second)
            save_credentials.assert_called_once_with(1, "fixture")
        kinds = []
        while not self.events.empty():
            kinds.append(self.events.get_nowait()[0])
        self.assertIn("error", kinds)
        self.assertEqual(kinds[-1], "connected")

    async def test_replaced_or_removed_portraits_in_the_same_call(self):
        client = SimpleNamespace(download_profile_photo=AsyncMock(return_value=b"fixture"))
        cache = {}
        with patch("main.decode_portrait", return_value=("signature", "image")):
            for photo_id in (4, 9, 4, None):
                entity = SimpleNamespace(photo=None if photo_id is None else SimpleNamespace(photo_id=photo_id))
                await self.run_source(self.source.load_portraits(client, {17: entity}, 2, 5, cache))
        self.assertEqual(client.download_profile_photo.await_count, 3)
        for _ in range(3):
            self.assertEqual(self.events.get_nowait(), ("portrait", (2, 5, 17, "signature", "image")))
        self.assertEqual(self.events.get_nowait(), ("portrait", (2, 5, 17, None, None)))
