#!/usr/bin/env python3
"""Run the three independent local Chromium journeys using disposable databases."""

from __future__ import annotations

from dataclasses import dataclass
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import sys
import urllib.parse
import uuid

ROOT = Path(__file__).resolve().parents[1]
TIMEOUT_SECONDS = 25 * 60


@dataclass(frozen=True, repr=False)
class DatabaseTarget:
    name: str
    project: str
    port: int
    compose_file: Path
    working_directory: Path
    compose_environment: dict[str, str]
    smoke_environment: dict[str, str]
    smoke_script: Path
    smoke_arguments: tuple[str, ...]


def base_environment() -> dict[str, str]:
    keys = (
        "PATH",
        "HOME",
        "MISE_DATA_DIR",
        "MISE_CONFIG_DIR",
        "DOCKER_CONTEXT",
        "DOCKER_HOST",
    )
    return {key: os.environ[key] for key in keys if key in os.environ}


def available_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as listener:
        listener.bind(("127.0.0.1", 0))
        return int(listener.getsockname()[1])


def choose_ports(count: int) -> tuple[int, ...]:
    ports: set[int] = set()
    while len(ports) < count:
        ports.add(available_port())
    return tuple(ports)


def build_targets(
    run_id: str, ports: tuple[int, int, int]
) -> tuple[DatabaseTarget, ...]:
    if len(run_id) != 12 or any(
        character not in "0123456789abcdef" for character in run_id
    ):
        raise ValueError("run identifier is invalid")
    if len(set(ports)) != 3 or any(port < 1 or port > 65535 for port in ports):
        raise ValueError("database ports must be three distinct valid TCP ports")

    offers_port, click_port, reservations_port = ports
    offers_project = f"woovi-all-{run_id}-offers"
    click_project = f"woovi-all-{run_id}-click"
    reservations_project = f"woovi-all-{run_id}-reservations"
    click_password = secrets.token_hex(32)
    reservations_password = secrets.token_hex(32)
    common = base_environment()

    offers = DatabaseTarget(
        name="Ofertas",
        project=offers_project,
        port=offers_port,
        compose_file=ROOT / "ofertas-relampago/backend/compose.yaml",
        working_directory=ROOT / "ofertas-relampago/backend",
        compose_environment={"SMOKE_DATABASE_PORT": str(offers_port)},
        smoke_environment={
            **common,
            "SMOKE_COMPOSE_PROJECT": offers_project,
            "SMOKE_DATABASE_PORT": str(offers_port),
        },
        smoke_script=ROOT / "tooling/run_offers_smoke.py",
        smoke_arguments=("--browser",),
    )
    click_url = urllib.parse.urlunsplit(
        (
            "postgres",
            f"click_collect:{click_password}@127.0.0.1:{click_port}",
            "/click_collect",
            "sslmode=disable",
            "",
        )
    )
    click = DatabaseTarget(
        name="Click & collect",
        project=click_project,
        port=click_port,
        compose_file=ROOT / "click-collect/backend/compose.yaml",
        working_directory=ROOT / "click-collect/backend",
        compose_environment={
            "CLICK_COLLECT_DB_PASSWORD": click_password,
            "CLICK_COLLECT_DB_PORT": str(click_port),
        },
        smoke_environment={**common, "TEST_DATABASE_URL": click_url},
        smoke_script=ROOT / "tooling/run_click_collect_smoke.py",
        smoke_arguments=("--browser",),
    )
    reservations_url = urllib.parse.urlunsplit(
        (
            "postgres",
            f"reservations:{reservations_password}@127.0.0.1:{reservations_port}",
            "/reservations_test",
            "sslmode=disable",
            "",
        )
    )
    reservations = DatabaseTarget(
        name="Reservas",
        project=reservations_project,
        port=reservations_port,
        compose_file=ROOT / "reservas/backend/compose.yaml",
        working_directory=ROOT / "reservas/backend",
        compose_environment={
            "RESERVAS_DB_PASSWORD": reservations_password,
            "RESERVAS_DB_PORT": str(reservations_port),
            "RESERVAS_DB_NAME": "reservations_test",
        },
        smoke_environment={**common, "TEST_DATABASE_URL": reservations_url},
        smoke_script=ROOT / "tooling/run_reservations_smoke.py",
        smoke_arguments=(),
    )
    return offers, click, reservations


def compose_command(target: DatabaseTarget, action: str) -> list[str]:
    command = [
        "docker",
        "compose",
        "--project-name",
        target.project,
        "--file",
        str(target.compose_file),
    ]
    if action == "up":
        return [*command, "up", "--detach", "--wait", "postgres"]
    if action == "down":
        return [*command, "down", "--volumes", "--remove-orphans"]
    raise ValueError("unsupported Compose action")


def run_compose(target: DatabaseTarget, action: str, timeout: int = 180) -> bool:
    environment = {**base_environment(), **target.compose_environment}
    try:
        subprocess.run(
            compose_command(target, action),
            cwd=target.working_directory,
            env=environment,
            check=True,
            timeout=timeout,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
    except (OSError, subprocess.CalledProcessError, subprocess.TimeoutExpired):
        return False
    return True


def run_smoke(target: DatabaseTarget) -> bool:
    command = [sys.executable, str(target.smoke_script), *target.smoke_arguments]
    try:
        subprocess.run(
            command,
            cwd=ROOT,
            env=target.smoke_environment,
            check=True,
            timeout=TIMEOUT_SECONDS,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
    except (OSError, subprocess.CalledProcessError, subprocess.TimeoutExpired):
        return False
    return True


def main() -> int:
    missing = [
        name for name in ("docker", "mise", "psql") if shutil.which(name) is None
    ]
    if missing:
        print("Missing local tools required by the integrated smoke.")
        return 2

    run_id = uuid.uuid4().hex[:12]
    targets = build_targets(run_id, choose_ports(3))
    started: list[DatabaseTarget] = []
    failed = False
    try:
        for target in targets:
            print(f"Starting isolated PostgreSQL for {target.name}...")
            started.append(target)
            if not run_compose(target, "up"):
                print(
                    f"FAIL {target.name}: local PostgreSQL startup failed (output omitted)."
                )
                failed = True
                break
        if not failed:
            for target in targets:
                print(f"Running {target.name} browser journey...")
                if not run_smoke(target):
                    print(
                        f"FAIL {target.name}: smoke failed (output omitted to protect local data and credentials)."
                    )
                    failed = True
                    break
                print(f"PASS {target.name} browser journey.")
    except KeyboardInterrupt:
        print("Interrupted; cleaning up only this run's disposable databases.")
        failed = True
    finally:
        for target in reversed(started):
            if not run_compose(target, "down"):
                print(
                    f"Cleanup warning: inspect disposable Compose project {target.project}."
                )

    if failed:
        return 1
    print(
        "PASS all three local browser journeys; independent test databases were removed."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
