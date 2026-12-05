import asyncio
from collections import defaultdict
import logging
import unittest

from telethon.network.connection import ConnectionTcpFull

from network import Route, system_route


class RouteTest(unittest.TestCase):
    def test_system_and_direct_routes(self):
        route = system_route({"https": "http://local%40user:secret%3Akey@[::1]:8080"})
        self.assertEqual(route.telethon_proxy(), {
            "proxy_type": "http", "addr": "::1", "port": 8080, "rdns": True,
            "username": "local@user", "password": "secret:key",
        })
        self.assertIsNone(Route().telethon_proxy())
        self.assertEqual(Route("system").telethon_proxy({"all": "socks5h://127.0.0.1:4141"})["proxy_type"], "socks5")

    def test_bad_proxy_is_not_silently_used(self):
        for route in (Route("socks5", "", "1080"), Route("http", "127.0.0.1", "no"),
                      Route("http", "127.0.0.1/path", "1080"), Route("http", "127.0.0.1", "0")):
            with self.subTest(route=route), self.assertRaises(ValueError):
                route.telethon_proxy()
        with self.assertRaises(ValueError):
            Route("system").telethon_proxy({"https": "https://127.0.0.1:8443"})


class ConnectionRoutingTest(unittest.IsolatedAsyncioTestCase):
    async def proxy_connection(self, protocol, handler):
        async with await asyncio.start_server(handler, "127.0.0.1", 0) as listener:
            route = Route(protocol, "127.0.0.1", str(listener.sockets[0].getsockname()[1]))
            mtproto = ConnectionTcpFull("198.51.100.10", 443, 2,
                                        loggers=defaultdict(lambda: logging.getLogger("proxy-test")),
                                        proxy=route.telethon_proxy())
            connection = await mtproto._proxy_connect(timeout=3)
            connection.close()

    async def test_http_connect_uses_selected_tcp_endpoint(self):
        handshakes = []

        async def handler(reader, writer):
            async with asyncio.timeout(3):
                handshakes.append(await reader.readuntil(b"\r\n\r\n"))
                writer.write(b"HTTP/1.1 200 Connection established\r\n\r\n")
                await writer.drain()
            writer.close()
            await writer.wait_closed()

        await self.proxy_connection("http", handler)
        self.assertTrue(handshakes[0].startswith(b"CONNECT 198.51.100.10:443 HTTP/1.1"))

    async def test_socks5_uses_selected_tcp_endpoint(self):
        handshakes = []

        async def handler(reader, writer):
            async with asyncio.timeout(3):
                handshakes.append(await reader.readexactly(3))
                writer.write(b"\x05\x00")
                await writer.drain()
                handshakes.append(await reader.readexactly(10))
                writer.write(b"\x05\x00\x00\x01\x7f\x00\x00\x01\x01\xbb")
                await writer.drain()
            writer.close()
            await writer.wait_closed()

        await self.proxy_connection("socks5", handler)
        self.assertEqual(handshakes, [b"\x05\x01\x00", b"\x05\x01\x00\x01\xc6\x33\x64\x0a\x01\xbb"])
