"""Match locally captured voice cues to the API's stable participant IDs."""
from functools import lru_cache
import io
import json
import socket

from PIL import Image, ImageChops, ImageOps

GRID = 6


def decode_portrait(blob):
    with Image.open(io.BytesIO(blob)) as photo:
        square = ImageOps.fit(photo.convert("RGB"), (120, 120))
        # Telegram shrinks the visible portrait while animating the halo.
        # Compare several centered crops while keeping the same score gate.
        signatures = []
        for margin in (24, 17, 10):
            cells = square.crop((margin, margin, 120-margin, 120-margin)).resize(
                (GRID, GRID), Image.Resampling.BOX,
            )
            signatures.append(tuple(channel for pixel in cells.getdata() for channel in pixel))
    square.thumbnail((72, 72), Image.Resampling.LANCZOS)
    return tuple(signatures), square


def distance(a, b):
    if not a or not b or len(a) != len(b):
        return float("inf")
    return sum(abs(x - y) for x, y in zip(a, b)) / len(a)


@lru_cache(maxsize=2048)
def portrait_pixels(signature):
    return Image.frombytes("L", (len(signature), 1), signature)


@lru_cache(maxsize=32768)
def portrait_distance(a, b):
    if not a or not b or len(a) != len(b):
        return float("inf")
    delta = ImageChops.difference(portrait_pixels(a), portrait_pixels(b))
    return sum(delta.tobytes()) / len(a)


def name_distance(a, b):
    return distance(a["name"], b["name"]) + abs(a["width"] - b["width"]) / 4


def confident_choice(scores, ceiling, margin):
    ranked = sorted(scores)
    if ranked and ranked[0][0] <= ceiling and (
        len(ranked) == 1 or ranked[1][0] - ranked[0][0] >= margin
    ):
        return ranked[0][1]
    return None


def match_voice(member_ids, portraits, manual, rows):
    if not rows or not member_ids:
        return {}
    row_colors = [bytes(row["rgb"]) for row in rows]
    # Manual matches also require a unique local row. A visually identical
    # pair must not receive the same microphone indication.
    proposed = {}
    for peer, reference in manual.items():
        if peer not in member_ids:
            continue
        scores = [
            (name_distance(reference, row) + portrait_distance(bytes(reference["rgb"]), row_colors[i]) / 6, i)
            for i, row in enumerate(rows)
        ]
        candidate = confident_choice(scores, 7, 2)
        if candidate is not None:
            proposed[peer] = candidate
    reserved = set(proposed.values())
    result = {
        peer: index for peer, index in proposed.items()
        if sum(other == index for other in proposed.values()) == 1
    }
    # Automatic matching is mutual: one unambiguous API portrait must
    # prefer this row and this row must prefer that same API portrait.
    known = {peer: tuple(bytes(variant) for variant in photo) for peer, photo in portraits.items()
             if peer in member_ids and photo and peer not in manual}
    available = [i for i in range(len(rows)) if i not in reserved]
    matrix = {i: [(min(portrait_distance(variant, row_colors[i]) for variant in photo), peer)
                  for peer, photo in known.items()]
              for i in available}
    row_choices = {i: confident_choice(column, 19, 7) for i, column in matrix.items()}
    for column, peer in enumerate(known):
        index = confident_choice([(matrix[i][column][0], i) for i in available], 19, 7)
        if index is not None and row_choices[index] == peer:
            result[peer] = index
    return {peer: max(1, min(3, rows[i].get("level", 0))) if rows[i]["speaking"] else 0
            for peer, i in result.items()}


def listen_to_capture(port, token, events, hybrid=True):
    ready = False
    try:
        with socket.create_connection(("127.0.0.1", port), timeout=12) as stream:
            stream.sendall((token + "\n").encode("ascii"))
            with stream.makefile("rb") as reader:
                if reader.readline(16) != b"READY\n":
                    raise OSError("Startup handshake was not acknowledged")
                ready = True
                events.put(("launcher_ready", stream if hybrid else None))
                if hybrid:
                    stream.settimeout(None)
                    while line := reader.readline(256 * 1024):
                        events.put(("voice", json.loads(line)))
    except (OSError, ValueError):
        if not ready:
            events.put(("launcher_failed", None))
    finally:
        if ready and hybrid:
            events.put(("voice_closed", None))
