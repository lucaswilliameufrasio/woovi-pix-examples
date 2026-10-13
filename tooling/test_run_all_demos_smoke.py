from __future__ import annotations

import unittest
import urllib.parse

from run_all_demos_smoke import build_targets, compose_command


class IntegratedSmokeTests(unittest.TestCase):
    def test_targets_use_distinct_loopback_databases_and_projects(self) -> None:
        targets = build_targets("0123456789ab", (55440, 55441, 55443))
        identities = set()
        for target in targets:
            parsed = urllib.parse.urlsplit(
                target.smoke_environment.get(
                    "TEST_DATABASE_URL",
                    f"postgres://offers:offers-local-only@127.0.0.1:{target.port}/offers",
                )
            )
            self.assertIn(parsed.hostname, {"127.0.0.1", "::1"})
            self.assertEqual(parsed.port, target.port)
            identities.add((parsed.hostname, parsed.port, parsed.path))
        self.assertEqual(len(identities), 3)
        self.assertEqual(len({target.project for target in targets}), 3)

    def test_compose_commands_never_put_local_database_passwords_in_argv(self) -> None:
        targets = build_targets("abcdef123456", (55440, 55441, 55443))
        for target in targets:
            command = compose_command(target, "up")
            joined = " ".join(command)
            for key in ("CLICK_COLLECT_DB_PASSWORD", "RESERVAS_DB_PASSWORD"):
                secret = target.compose_environment.get(key)
                if secret is not None:
                    self.assertNotIn(secret, joined)
            self.assertIn(target.project, command)
            self.assertIn(str(target.compose_file), command)

    def test_target_builder_rejects_shared_ports_and_invalid_project_id(self) -> None:
        with self.assertRaises(ValueError):
            build_targets("0123456789ab", (55440, 55440, 55443))
        with self.assertRaises(ValueError):
            build_targets("not-a-run-id", (55440, 55441, 55443))


if __name__ == "__main__":
    unittest.main()
