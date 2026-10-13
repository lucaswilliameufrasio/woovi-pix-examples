#!/usr/bin/env python3
"""Ensure every registered demo HTTP route is represented in its OpenAPI contract."""

from __future__ import annotations

import re
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[1]
HTTP_METHODS = {"get", "post", "put", "patch", "delete", "options", "head", "trace"}
CONTRACTS = {
    "ofertas-relampago/backend/openapi.yaml": [
        "ofertas-relampago/backend/internal/httpapi/api.go",
        "ofertas-relampago/backend/internal/simulator/simulator.go",
    ],
    "click-collect/backend/openapi.yaml": [
        "click-collect/backend/internal/httpapi/api.go",
    ],
    "reservas/backend/openapi.yaml": [
        "reservas/backend/internal/httpapi/api.go",
    ],
}


def registered_routes(source_paths: list[str]) -> set[tuple[str, str]]:
    routes: set[tuple[str, str]] = set()
    pattern = re.compile(r'mux\.Handle(?:Func)?\("([A-Z]+) ([^"]+)"')
    for source_path in source_paths:
        source = (ROOT / source_path).read_text(encoding="utf-8")
        for method, path in pattern.findall(source):
            routes.add((method.lower(), path))
    return routes


def documented_routes(contract: dict[str, object]) -> set[tuple[str, str]]:
    paths = contract.get("paths")
    if not isinstance(paths, dict):
        raise ValueError("OpenAPI document has no paths object")
    routes: set[tuple[str, str]] = set()
    for path, path_item in paths.items():
        if not isinstance(path_item, dict):
            continue
        for method in path_item:
            if method in HTTP_METHODS:
                routes.add((method, path))
    return routes


def main() -> int:
    failed = False
    for contract_path, source_paths in CONTRACTS.items():
        document = yaml.safe_load((ROOT / contract_path).read_text(encoding="utf-8"))
        source_routes = registered_routes(source_paths)
        contract_routes = documented_routes(document)
        missing = sorted(source_routes - contract_routes)
        stale = sorted(contract_routes - source_routes)
        if missing or stale:
            failed = True
            print(f"{contract_path}: route coverage mismatch")
            for method, path in missing:
                print(f"  missing from OpenAPI: {method.upper()} {path}")
            for method, path in stale:
                print(f"  not registered by API: {method.upper()} {path}")
        else:
            print(f"{contract_path}: {len(source_routes)} routes match")
    return int(failed)


if __name__ == "__main__":
    raise SystemExit(main())
