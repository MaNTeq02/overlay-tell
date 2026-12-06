import asyncio
from dataclasses import dataclass, field, replace

from telethon import errors, functions, types, utils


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
    version: int = field(default=0, compare=False)
    portrait_entities: dict = field(default_factory=dict, compare=False, repr=False)


@dataclass(frozen=True)
class CallMessage:
    message_id: int
    peer_id: int
    sender: str
    text: str


def display_name(entity):
    return " ".join(utils.get_display_name(entity).split())


def incoming_call_message(call, update, members):
    if not isinstance(update, types.UpdateGroupCallMessage) or update.call.id != call.id:
        return None
    message = update.message
    peer = utils.get_peer_id(message.from_id)
    if not message.message.text.strip():
        return None
    sender = next((member.name for member in members if member.peer_id == peer), "")
    if not sender:
        entity = getattr(update, "_entities", {}).get(peer)
        sender = (display_name(entity) if entity else "") or f"عضو {peer}"
    return CallMessage(message.id, peer, sender, message.message.text)


async def read_groups(client, report_wait):
    dialogs = aiter(client.iter_dialogs())
    groups = []
    while True:
        try:
            dialog = await anext(dialogs)
        except StopAsyncIteration:
            return sorted(groups, key=lambda group: (not group[0], group[1].casefold(), group[2]))
        except (errors.FloodWaitError, errors.FloodPremiumWaitError) as exc:
            seconds = max(1, exc.seconds)
            report_wait(seconds)
            await asyncio.sleep(seconds)
            report_wait(0)
            # Keep the same Telethon iterator so it retries the pending page.
            continue
        entity = dialog.entity
        if isinstance(entity, (types.Channel, types.Chat)) and not entity.left:
            groups.append((bool(entity.call_active), dialog.name, dialog.id, entity))


async def call_for(client, entity):
    if isinstance(entity, types.Channel):
        request = functions.channels.GetFullChannelRequest(entity)
    else:
        request = functions.messages.GetFullChatRequest(entity.id)
    full = await asyncio.wait_for(client(request), timeout=15)
    return full.full_chat.call


async def read_roster(client, call):
    """Follow the server's cursor and key every participant by Telegram peer ID."""
    request = functions.phone.GetGroupCallRequest(call, limit=100)
    head = await asyncio.wait_for(client(request), timeout=15)
    if not isinstance(head.call, types.GroupCall):
        raise errors.GroupcallInvalidError(request)
    entities = {}
    portrait_entities = {}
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
                peer = utils.get_peer_id(entity)
                entities[peer] = name
                if getattr(getattr(entity, "photo", None), "photo_id", None) or (
                    isinstance(entity, (types.User, types.Chat, types.Channel))
                    and not getattr(entity, "min", False)
                ):
                    portrait_entities[peer] = entity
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
        request = functions.phone.GetGroupParticipantsRequest(
            call, ids=[], sources=[], offset=offset, limit=100,
        )
        page = await asyncio.wait_for(client(request), timeout=15)
        count = page.count
        offset = page.next_offset
    return Roster(
        tuple(Member(peer, entities.get(peer, f"عضو {peer}"), muted)
              for peer, muted in participants.items()),
        count,
        hidden,
        incomplete or count > len(participants),
        head.call.version,
        {peer: entity for peer, entity in portrait_entities.items() if peer in participants},
    )


class LiveRoster:
    """Apply mute changes on receipt and reconcile participant pages separately."""
    def __init__(self, call_id):
        self.call_id = call_id
        self.roster = Roster()
        self.refresh_updates = None
        self.version_seen = None

    def begin_refresh(self):
        self.refresh_updates = []

    def finish_refresh(self, roster):
        updates = self.refresh_updates
        self.refresh_updates = None
        if roster.version < self.roster.version:
            return False
        self.roster = roster
        self.version_seen = None
        refresh_needed = False
        for update in updates:
            refresh_needed = self.receive(update) or refresh_needed
        return refresh_needed

    def receive(self, update):
        if update.call.id != self.call_id:
            return False
        if self.refresh_updates is not None:
            self.refresh_updates.append(update)
        if not self.roster.members:
            return bool(update.participants)
        versioned = any(p.versioned or p.left or p.just_joined for p in update.participants)
        version = self.roster.version
        if versioned:
            if update.version < version or update.version == self.version_seen:
                return False
            if update.version > version + 1:
                return True
            version = self.version_seen = update.version

        members = {m.peer_id: m for m in self.roster.members}
        refresh_needed = False
        for participant in update.participants:
            peer = utils.get_peer_id(participant.peer)
            member = members.get(peer)
            if participant.left or member is None:
                # The next complete page refresh supplies join names, removes
                # departed peers and reconciles the server's member count.
                refresh_needed = True
            elif member.muted != bool(participant.muted):
                members[peer] = replace(member, muted=bool(participant.muted))
        self.roster = replace(self.roster, members=tuple(members.values()), version=version)
        return refresh_needed
