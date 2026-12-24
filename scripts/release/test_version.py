import unittest

from version import version


class ReleaseTag(unittest.TestCase):
    def test_valid(self):
        for tag in ("v0.1.0", "v1.2.3-rc.1", "v12.0.100-0.a-b.01x", "v1.2.3-" + "x" * 122):
            with self.subTest(tag=tag):
                self.assertEqual(version(tag), tag[1:])

    def test_invalid(self):
        for tag in ("1.2.3", "v1.2", "v1.2.3.4", "v01.0.0", "v1.02.3", "v1.2.03",
                    "v1.2.3-01", "v1.2.3-rc.01", "v1.2.3-", "v1.2.3-rc..1",
                    "v1.2.3+build", "v1.2.3\n", "v1.2.3/x", "v1.2.3-" + "x" * 123):
            with self.subTest(tag=tag), self.assertRaises(ValueError):
                version(tag)
