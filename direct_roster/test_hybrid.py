import unittest

from hybrid import match_voice


def row(rgb, name=8, speaking=False):
    return {"rgb": rgb, "name": [name]*64, "width": 40, "speaking": speaking}


class HybridTest(unittest.TestCase):
    def test_api_membership_and_go_speaking_are_independent(self):
        first = [32, 90, 78]*36
        second = [185, 66, 94]*36
        stranger = row([70, 40, 197]*36, speaking=True)
        profiles = {11: (first,), 12: (second,), 13: (stranger["rgb"],)}
        rows = [dict(row(first, speaking=True), level=3), stranger, row(second)]
        self.assertEqual(match_voice({11, 12}, profiles, {}, rows), {11: 3, 12: 0})
        rows.reverse()
        rows[-1]["speaking"] = False
        self.assertEqual(match_voice({11, 12}, profiles, {}, rows), {11: 0, 12: 0})

    def test_duplicate_portrait_stays_neutral_until_manual_match(self):
        photo = [32, 90, 78]*36
        first, second = row(photo, 8, True), row(photo, 15, False)
        self.assertEqual(match_voice({1, 2}, {1: (photo,), 2: (photo,)}, {}, [first, second]), {})
        self.assertEqual(match_voice({1, 2}, {1: (photo,), 2: (photo,)}, {2: second}, [first, second]),
                         {1: 1, 2: 0})
        self.assertEqual(match_voice({1, 2}, {}, {1: first, 2: first}, [first]), {})


    def test_portrait_crop_change_during_speech(self):
        profile = ([24, 90, 160] * 36, [75, 50, 25] * 36)
        nearby = row([75, 50, 25] * 36, speaking=True)
        self.assertEqual(match_voice({1}, {1: profile}, {}, [nearby]), {1: 1})
