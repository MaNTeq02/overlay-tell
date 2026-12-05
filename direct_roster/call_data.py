from dataclasses import dataclass

from telethon import functions, types, utils


@dataclass(frozen=True)
class Member:
    peer_id: int
    name: str
    muted: bool


@dataclass(frozen=True)
class Roster:
    members: tuple[Member, ...] = ()
    reported_count: int = 0
    listeners_hidden: bool = False
    incomplete: bool = False


def display_name(entity):
    return " ".join(utils.get_display_name(entity).split())


async def call_for(client, entity):
    if isinstance(entity, types.Channel):
        full = await client(functions.channels.GetFullChannelRequest(entity))
    else:
        full = await client(functions.messages.GetFullChatRequest(entity.id))
    return full.full_chat.call


async def read_roster(client, call):
    """Follow the server's cursor and key every participant by Telegram peer ID."""
    head = await client(functions.phone.GetGroupCallRequest(call, limit=100))
    if not isinstance(head.call, types.GroupCall):
        return Roster()
    entities = {}
    participants = {}
    visited = set()
    page = head
    offset = head.participants_next_offset
    count = head.call.participants_count
    hidden = bool(head.call.listeners_hidden)
    incomplete = False
    while True:
        for entity in (*page.users, *page.chats):
            name = display_name(entity)
            if name:
                entities[utils.get_peer_id(entity)] = name
        for p in page.participants:
            peer = utils.get_peer_id(p.peer)
            if p.left:
                participants.pop(peer, None)
            else:
                participants[peer] = bool(p.muted)
        if not offset:
            break
        if offset in visited:
            incomplete = True
            break
        visited.add(offset)
        page = await client(functions.phone.GetGroupParticipantsRequest(
            call, ids=[], sources=[], offset=offset, limit=100,
        ))
        count = page.count
        offset = page.next_offset
    return Roster(
        tuple(Member(peer, entities.get(peer, f"عضو {peer}"), muted)
              for peer, muted in participants.items()),
        count,
        hidden,
        incomplete or count > len(participants),
    )
