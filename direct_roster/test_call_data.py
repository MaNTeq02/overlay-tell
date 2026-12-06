import unittest
from datetime import datetime, timezone
from types import SimpleNamespace
from unittest.mock import AsyncMock, call, patch

from telethon import errors, functions, types

from call_data import CallMessage, Member, call_for, incoming_call_message, read_groups, read_roster


class MockTelegram:
    def __init__(self, pages):
        self.pages = iter(pages)
        self.requests = []

    async def __call__(self, request):
        self.requests.append(request)
        return next(self.pages)


def participant(peer, *, muted=False, left=False):
    return types.GroupCallParticipant(peer, datetime.now(timezone.utc), 0, muted=muted, left=left)


class CallDataTest(unittest.IsolatedAsyncioTestCase):
    def test_only_text_updates_for_the_selected_call_are_displayed(self):
        call = types.InputGroupCall(5, 7)
        sender = types.PeerUser(3)
        body = types.TextWithEntities("سلام 👋", [])
        message = types.GroupCallMessage(11, sender, datetime.now(timezone.utc), body)
        update = types.UpdateGroupCallMessage(call, message)
        self.assertEqual(incoming_call_message(call, update, (Member(3, "نیکا", False),)),
                         CallMessage(11, 3, "نیکا", "سلام 👋"))
        update._entities = {3: types.User(3, first_name="نیکا")}
        self.assertEqual(incoming_call_message(call, update, ()), CallMessage(11, 3, "نیکا", "سلام 👋"))
        self.assertIsNone(incoming_call_message(types.InputGroupCall(9, 7), update, ()))
        self.assertIsNone(incoming_call_message(call, types.UpdateDeleteGroupCallMessages(call, [11]), ()))

    async def test_group_discovery_waits_and_resumes_the_pending_page(self):
        wait_initial = errors.FloodWaitError(request=None, capture=3)
        wait_next_page = errors.FloodWaitError(request=None, capture=7)
        now = datetime.now(timezone.utc)
        chat = types.Chat(5, "Quiet group", types.ChatPhotoEmpty(), 2, now, 1)
        channel = types.Channel(6, "Active group", types.ChatPhotoEmpty(), now, call_active=True)
        replies = iter([
            wait_initial,
            SimpleNamespace(entity=chat, name=chat.title, id=-5),
            wait_next_page,
            SimpleNamespace(entity=channel, name=channel.title, id=-1000000000006),
        ])

        class DialogIterator:
            def __aiter__(self):
                return self

            async def __anext__(self):
                reply = next(replies, None)
                if reply is None:
                    raise StopAsyncIteration
                if isinstance(reply, Exception):
                    raise reply
                return reply

        client = SimpleNamespace(iter_dialogs=DialogIterator)
        waits = []
        with patch("call_data.asyncio.sleep", new_callable=AsyncMock) as sleep:
            groups = await read_groups(client, waits.append)
        self.assertEqual(sleep.await_args_list, [call(3), call(7)])
        self.assertEqual(waits, [3, 0, 7, 0])
        self.assertEqual(groups, [
            (True, channel.title, -1000000000006, channel), (False, chat.title, -5, chat),
        ])

    async def test_pages_include_offscreen_users_and_distinct_peers(self):
        call = types.InputGroupCall(5, 7)
        first = SimpleNamespace(
            call=types.GroupCall(5, 7, 4, 30, 1),
            users=[types.User(11, first_name="آرمان"), types.User(12, first_name="آرمان")],
            chats=[],
            participants=[participant(types.PeerUser(11), muted=True),
                          participant(types.PeerUser(12)),
                          participant(types.PeerUser(13))],
            participants_next_offset="telegram-cursor",
        )
        second = SimpleNamespace(
            users=[types.User(14, first_name="نیکا")],
            chats=[types.Chat(11, "کانال تماس", types.ChatPhotoEmpty(),
                              20, datetime.now(timezone.utc), 1)],
            participants=[participant(types.PeerUser(13), left=True),
                          participant(types.PeerUser(11)),
                          participant(types.PeerUser(14)),
                          participant(types.PeerChat(11))],
            next_offset="",
            count=4,
        )
        client = MockTelegram([first, second])
        roster = await read_roster(client, call)
        self.assertEqual(len(roster.members), 4)
        self.assertEqual([(m.peer_id, m.name, m.muted) for m in roster.members],
                         [(11, "آرمان", False), (12, "آرمان", False),
                          (14, "نیکا", False), (-11, "کانال تماس", False)])
        self.assertFalse(roster.incomplete)
        self.assertIsInstance(client.requests[0], functions.phone.GetGroupCallRequest)
        self.assertIsInstance(client.requests[1], functions.phone.GetGroupParticipantsRequest)
        self.assertEqual(client.requests[1].offset, "telegram-cursor")

    async def test_hidden_listeners_and_repeated_cursor(self):
        call = types.InputGroupCall(5, 7)
        head = SimpleNamespace(
            call=types.GroupCall(5, 7, 10, 30, 1, listeners_hidden=True),
            users=[], chats=[], participants=[], participants_next_offset="repeat",
        )
        continuation = SimpleNamespace(users=[], chats=[], participants=[], count=10, next_offset="repeat")
        client = MockTelegram([head, continuation])
        roster = await read_roster(client, call)
        self.assertTrue(roster.listeners_hidden and roster.incomplete)
        self.assertEqual(len(client.requests), 2)

    async def test_group_call_discovery(self):
        call = types.InputGroupCall(5, 7)
        channel = types.Channel(3, "Group", types.ChatPhotoEmpty(), datetime.now(timezone.utc), access_hash=9)
        client = MockTelegram([SimpleNamespace(full_chat=SimpleNamespace(call=call))])
        self.assertEqual(await call_for(client, channel), call)
        self.assertIsInstance(client.requests[0], functions.channels.GetFullChannelRequest)

    async def test_discarded_call_is_distinct_from_an_empty_active_call(self):
        call = types.InputGroupCall(5, 7)
        closed = MockTelegram([SimpleNamespace(call=types.GroupCallDiscarded(5, 7, 42))])
        with self.assertRaises(errors.GroupcallInvalidError):
            await read_roster(closed, call)
        open_call = MockTelegram([SimpleNamespace(
            call=types.GroupCall(5, 7, 0, 30, 1),
            users=[], chats=[], participants=[], participants_next_offset="",
        )])
        self.assertEqual((await read_roster(open_call, call)).reported_count, 0)


class LiveRosterTest(unittest.TestCase):
    def test_stale_empty_snapshot_does_not_erase_a_live_roster(self):
        from call_data import LiveRoster, Roster

        live = LiveRoster(5)
        good = Roster((Member(11, "آرمان", False),), 1, version=7)
        live.begin_refresh()
        live.finish_refresh(good)
        live.begin_refresh()
        live.finish_refresh(Roster(version=6))
        self.assertEqual(live.roster, good)

    def test_event_survives_in_flight_poll(self):
        from call_data import LiveRoster, Member, Roster

        call = types.InputGroupCall(5, 7)
        roster = Roster((Member(11, "آرمان", True),), 1, version=12)
        live = LiveRoster(call.id)
        live.begin_refresh()
        live.finish_refresh(roster)
        live.begin_refresh()
        event = types.UpdateGroupCallParticipants(call, [participant(types.PeerUser(11))], 12)
        self.assertFalse(live.receive(event))
        self.assertFalse(live.roster.members[0].muted)
        live.finish_refresh(roster)
        self.assertFalse(live.roster.members[0].muted)

        other = types.UpdateGroupCallParticipants(types.InputGroupCall(8, 9),
                                                  [participant(types.PeerUser(11), muted=True)], 13)
        self.assertFalse(live.receive(other))
        self.assertFalse(live.roster.members[0].muted)

    def test_version_gaps_and_unknown_users_request_refresh(self):
        from call_data import LiveRoster, Member, Roster

        call = types.InputGroupCall(5, 7)
        live = LiveRoster(call.id)
        live.begin_refresh()
        live.finish_refresh(Roster((Member(11, "عضو", False),), 1, version=12))
        delta = participant(types.PeerUser(11), muted=True)
        delta.versioned = True
        self.assertTrue(live.receive(types.UpdateGroupCallParticipants(call, [delta], 15)))
        self.assertFalse(live.roster.members[0].muted)
        self.assertFalse(live.receive(types.UpdateGroupCallParticipants(call, [delta], 13)))
        self.assertTrue(live.roster.members[0].muted)
        unknown = participant(types.PeerUser(14))
        self.assertTrue(live.receive(types.UpdateGroupCallParticipants(call, [unknown], 13)))
        self.assertEqual(len(live.roster.members), 1)
