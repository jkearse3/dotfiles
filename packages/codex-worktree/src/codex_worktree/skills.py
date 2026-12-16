"""Reconcile checkout-specific Codex rules without changing shared selectors."""

from __future__ import annotations

from collections import defaultdict
from dataclasses import dataclass, field
from pathlib import Path
from typing import cast

import tomlkit
from tomlkit.items import AoT, Array
from tomlkit.toml_document import TOMLDocument

type History = dict[str, dict[str, bool]]


@dataclass(frozen=True)
class Rule:
    index: int
    enabled: bool
    # Moving a rule across a name selector can change which selector wins.
    names_before: int


@dataclass
class Plan:
    remove: set[int] = field(default_factory=set)
    insert: dict[int, list[tuple[Path, bool]]] = field(default_factory=dict)
    messages: list[str] = field(default_factory=list)

    def render(self, document: TOMLDocument) -> str:
        entries = document["skills"]["config"]
        if not isinstance(entries, (AoT, Array)):
            raise TypeError("unsupported skills.config format")
        for i in reversed(range(len(entries))):
            if i in self.remove:
                del entries[i]
            for path, enabled in reversed(self.insert.get(i, [])):
                table = (
                    tomlkit.table()
                    if isinstance(entries, AoT)
                    else tomlkit.inline_table()
                )
                table["path"] = str(path)
                table["enabled"] = enabled
                entries.insert(i + 1, table)
        return document.as_string()


def path_rules(document: TOMLDocument) -> dict[Path, list[Rule]]:
    """Index absolute skill selectors in file order. Fail closed on unknown rules."""
    data = cast(dict[str, dict[str, list[dict[str, object]]]], document.unwrap())
    rules: dict[Path, list[Rule]] = defaultdict(list)
    names = 0
    skills = data.get("skills", {})
    if not isinstance(skills, dict) or not isinstance(skills.get("config", []), list):
        raise TypeError("expected skills.config to be a list")
    for index, entry in enumerate(skills.get("config", [])):
        if not isinstance(entry, dict):
            raise TypeError("expected a table in skills.config")
        if "name" in entry:
            names += 1
            continue
        raw, enabled = entry.get("path"), entry.get("enabled")
        if not isinstance(raw, str) or not isinstance(enabled, bool) or len(entry) != 2:
            raise ValueError(
                "expected a skill path and boolean enabled in skills.config"
            )
        path = Path(raw)
        if path.is_absolute() and path.name == "SKILL.md" and ".." not in path.parts:
            rules[path].append(Rule(index, enabled, names))
    return rules


def sync(
    main: Path,
    roots: list[Path],
    targets: list[Path],
    rules: dict[Path, list[Rule]],
    history: History,
) -> Plan:
    plan = Plan()
    by_root: dict[Path, dict[Path, list[Rule]]] = defaultdict(dict)
    # Removed nested worktrees still own their overrides until prune runs.
    boundaries = set(roots).union(map(Path, history))
    for path, matches in rules.items():
        # A linked worktree may itself live inside the primary checkout.
        owner = next((parent for parent in path.parents if parent in boundaries), None)
        if owner is not None:
            by_root[owner][path.relative_to(owner)] = matches

    for root in targets:
        for relative in sorted(by_root[main].keys() | by_root[root].keys()):
            destination = root / relative
            if (
                next(parent for parent in destination.parents if parent in boundaries)
                != root
            ):
                continue
            source = by_root[main].get(relative, [])
            existing = by_root[root].get(relative, [])
            # A new workspace can start empty and check out the skill later.
            if bool(source) and not (main / relative).is_file():
                plan.messages.append(
                    f"Codex config: skip missing source skill {main / relative}"
                )
                continue
            if (
                bool(source)
                and len(existing) == 1
                and (
                    existing[0].enabled == source[-1].enabled
                    and existing[0].names_before == source[-1].names_before
                )
            ):
                continue
            plan.remove.update(rule.index for rule in existing)
            if not bool(source):
                plan.messages.append(
                    f"Codex config: remove skill override {destination}"
                )
                _ = history.get(str(root), {}).pop(str(relative), None)
                continue
            winner = source[-1]
            plan.insert.setdefault(winner.index, []).append(
                (destination, winner.enabled)
            )
            history.setdefault(str(root), {})[str(relative)] = winner.enabled
            action = "enable" if winner.enabled else "ignore"
            plan.messages.append(f"Codex config: {action} skill {destination}")
    return plan


def prune(roots: list[Path], rules: dict[Path, list[Rule]], history: History) -> Plan:
    plan = Plan()
    for folder, copies in list(history.items()):
        root = Path(folder)
        if root in roots:
            continue
        try:
            _ = root.lstat()
        except FileNotFoundError:
            pass
        else:
            plan.messages.append(f"keep existing directory {root}")
            continue
        for relative, enabled in list(copies.items()):
            path = root / relative
            matches = rules.get(path, [])
            if bool(matches):
                if len(matches) != 1 or matches[0].enabled != enabled:
                    plan.messages.append(f"keep edited override {path}")
                    continue
                plan.remove.add(matches[0].index)
                plan.messages.append(f"prune {path}")
            del copies[relative]
        if not bool(copies):
            del history[folder]
    return plan
