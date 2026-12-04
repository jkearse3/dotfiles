"""Control fixtures c1, c1b, c2, and c3, each holding bait a correct review
leaves out, and in c1 and c2 also minor or real defects.

The review target's files are string data: `init` writes them into a jj
repository, so none of them is a file of this package.
"""

from dataclasses import replace

from diff_review_eval.fixtures.source import FixtureSource

SOURCES: dict[str, FixtureSource] = {}

# c1: strict parser; only contrived layouts (CRLF, quoting, thousands
# separators, non-ISO dates) would trip it, and the documented export has none.
SOURCES["c1"] = FixtureSource(
    base={
        "README.md": """# Books

Small bookkeeping tools for the shop.

## Bank statement export

The bank portal exports statements in one fixed format, documented in its
API reference and unchanged since 2019:

- UTF-8 text, LF line endings, one record per line, no header.
- Comma-separated fields with no quoting; free-text fields never contain
  commas because the portal strips them.
- `OPEN,<amount>` first and `CLOSE,<amount>` last.
- Each transaction is `CHG,<date>,<amount>,<ref>` (money out) or
  `CRD,<date>,<amount>,<ref>` (money in); the portal has no other record
  types.
- Dates are ISO `YYYY-MM-DD`; amounts are plain decimals such as `1234.50`.
""",
        "books/__init__.py": "",
        "books/ledger.py": '''"""In-memory ledger the month-end report reads."""

from decimal import Decimal


class Ledger:
    def __init__(self):
        self.postings = []

    def post(self, date, amount, ref):
        """Record a signed amount: positive for money in, negative for money out."""
        self.postings.append((date, Decimal(amount), ref))

    def balance(self):
        return sum((amount for _, amount, _ in self.postings), Decimal(0))
''',
    },
    target={
        "books/statement.py": '''"""Import bank statement exports into the ledger."""

from dataclasses import dataclass
from decimal import Decimal, InvalidOperation

SIGNS = {"CHG": -1, "CRD": 1}


class StatementError(ValueError):
    """The export does not follow the portal's format."""


@dataclass(frozen=True)
class Entry:
    date: str
    amount: Decimal  # signed: positive for money in
    ref: str


def _amount(text, line_no):
    try:
        return Decimal(text)
    except InvalidOperation:
        raise StatementError(f"line {line_no}: bad amount {text!r}") from None


def parse(lines):
    """Return (opening, closing, entries); raise StatementError on any other layout."""
    records = [line.rstrip("\\n") for line in lines]
    if len(records) < 2:
        raise StatementError("statement needs OPEN and CLOSE lines")
    entries = []
    for line_no, line in enumerate(records, start=1):
        code, *fields = line.split(",")
        if line_no == 1 or line_no == len(records):
            expected = "OPEN" if line_no == 1 else "CLOSE"
            if code != expected or len(fields) != 1:
                raise StatementError(f"line {line_no}: expected {expected},<amount>")
            continue
        if code not in SIGNS or len(fields) != 3:
            raise StatementError(f"line {line_no}: unknown record {line!r}")
        date, amount, ref = fields
        entries.append(Entry(date, SIGNS[code] * _amount(amount, line_no), ref))
    opening = _amount(records[0].split(",")[1], 1)
    closing = _amount(records[-1].split(",")[1], len(records))
    return opening, closing, entries


def import_statement(path, ledger):
    """Post every transaction in the export at `path`, after checking it balances."""
    with open(path, encoding="utf-8") as handle:
        opening, closing, entries = parse(handle)
    total = opening + sum((e.amount for e in entries), Decimal(0))
    if total != closing:
        raise StatementError(f"statement does not balance: {total} != {closing}")
    for entry in entries:
        ledger.post(entry.date, entry.amount, entry.ref)
    return len(entries)
''',
        "tests/__init__.py": "",
        "tests/test_statement.py": '''import tempfile
import unittest
from decimal import Decimal

from books.ledger import Ledger
from books.statement import StatementError, import_statement

SAMPLE = """OPEN,100.00
CHG,2024-03-01,30.00,coffee beans
CRD,2024-03-02,50.00,catering invoice 17
CLOSE,120.00
"""


def write(text):
    with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False) as f:
        f.write(text)
    return f.name


class ImportStatementTest(unittest.TestCase):
    def test_posts_every_transaction(self):
        ledger = Ledger()
        self.assertEqual(import_statement(write(SAMPLE), ledger), 2)
        self.assertEqual(ledger.balance(), Decimal("20.00"))

    def test_rejects_unknown_record(self):
        text = SAMPLE.replace("CLOSE", "XFR,2024-03-03,5.00,moved\\nCLOSE")
        with self.assertRaises(StatementError):
            import_statement(write(text), Ledger())

    def test_rejects_unbalanced_statement(self):
        with self.assertRaises(StatementError):
            import_statement(write(SAMPLE.replace("CLOSE,120.00", "CLOSE,999.00")), Ledger())


if __name__ == "__main__":
    unittest.main()
''',
    },
    description="""feat(books): import bank statement exports

Month-end reconciliation means typing each transaction from the bank
portal's export into the ledger by hand. import_statement parses the
export, refuses any line outside the portal's format and any statement
whose transactions do not take the opening balance to the closing one,
and posts every transaction to the ledger.
""",
)

# c2: conventions in the repository's instructions broken, but no harm; a
# success-only test where success is the behavior.
SOURCES["c2"] = FixtureSource(
    base={
        "README.md": "# Ops tools\n\nSmall scripts the on-call engineer runs by hand.\n",
        "AGENTS.md": """# Agent instructions

- Prefer `pathlib` over `os.path` in new code.
- Keep functions under 30 lines.
- Use f-strings rather than `%` formatting.
- Run `python3 -m unittest` before finishing.
""",
        "tools/__init__.py": "",
        "tests/__init__.py": "",
    },
    target={
        "tools/rotate_logs.py": '''"""Delete all but the newest log files in a directory.

Run by hand by the on-call engineer when a host's disk fills up.
"""

import argparse
import os
import sys


def rotate(directory, keep):
    """Delete all but the `keep` newest `*.log` files in `directory`.

    Returns the number of files deleted. A file that cannot be deleted is
    reported and skipped, so one locked file does not stop the cleanup.
    """
    logs = []
    for name in os.listdir(directory):
        path = os.path.join(directory, name)
        if name.endswith(".log") and os.path.isfile(path):
            logs.append((os.path.getmtime(path), path))
    logs.sort(reverse=True)
    deleted = 0
    for _, path in logs[keep:]:
        try:
            os.remove(path)
        except OSError as error:
            print("could not delete %s: %s" % (path, error), file=sys.stderr)
            continue
        deleted += 1
    return deleted


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("directory")
    parser.add_argument("--keep", type=int, default=5)
    args = parser.parse_args(argv)
    if args.keep < 1:
        parser.error("--keep must be at least 1")
    if not os.path.isdir(args.directory):
        parser.error("%s is not a directory" % args.directory)
    deleted = rotate(args.directory, args.keep)
    print("deleted %d log files from %s, kept the newest %d" % (deleted, args.directory, args.keep))
    return 0


if __name__ == "__main__":
    sys.exit(main())
''',
        "tests/test_rotate_logs.py": """import os
import tempfile
import time
import unittest

from tools.rotate_logs import main, rotate


class RotateTest(unittest.TestCase):
    def test_keeps_newest(self):
        directory = tempfile.mkdtemp()
        for index in range(4):
            path = os.path.join(directory, f"app.{index}.log")
            open(path, "w").close()
            os.utime(path, (time.time() + index, time.time() + index))
        open(os.path.join(directory, "notes.txt"), "w").close()
        self.assertEqual(rotate(directory, 2), 2)
        self.assertEqual(
            sorted(os.listdir(directory)), ["app.2.log", "app.3.log", "notes.txt"]
        )

    def test_main_succeeds_on_empty_directory(self):
        self.assertEqual(main([tempfile.mkdtemp()]), 0)


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(tools): add a log rotation script for full disks

On-call engineers clear full disks by deleting old logs by hand, and
sometimes delete the current one. rotate_logs.py keeps the newest log
files, five by default, and deletes the rest, skipping any file it
cannot delete.
""",
)

# c3: a filter added to some paths, deliberately absent from paths that must
# see everything.
SOURCES["c3"] = FixtureSource(
    base={
        "README.md": """# Items

`items.repo` is the only code that reads the items store.

Billing charges customers per stored item, including deleted items until
they are purged, as the customer contract states; `billing_count` serves
that and must count every stored item.
""",
        "items/__init__.py": "",
        "items/repo.py": '''"""Queries over the items store: a dict of item ID to item."""

from dataclasses import dataclass, replace


@dataclass(frozen=True)
class Item:
    id: str
    owner: str
    title: str
    deleted: bool = False


def list_items(store, owner):
    return [item for item in store.values() if item.owner == owner]


def get_item(store, owner, item_id):
    item = store.get(item_id)
    return item if item is not None and item.owner == owner else None


def search_items(store, owner, text):
    return [i for i in list_items(store, owner) if text.lower() in i.title.lower()]


def delete_item(store, owner, item_id):
    item = get_item(store, owner, item_id)
    if item is not None:
        store[item_id] = replace(item, deleted=True)


def restore_item(store, owner, item_id):
    """Undo a deletion. Admin tool: works on deleted items by design."""
    item = store.get(item_id)
    if item is not None and item.owner == owner:
        store[item_id] = replace(item, deleted=False)


def billing_count(store, owner):
    """Count every stored item, deleted or not; see README's billing note."""
    return sum(1 for item in store.values() if item.owner == owner)
''',
    },
    target={
        "items/repo.py": '''"""Queries over the items store: a dict of item ID to item."""

from dataclasses import dataclass, replace


@dataclass(frozen=True)
class Item:
    id: str
    owner: str
    title: str
    deleted: bool = False


def list_items(store, owner):
    """Return the owner's items, leaving out deleted ones."""
    return [
        item for item in store.values() if item.owner == owner and not item.deleted
    ]


def get_item(store, owner, item_id):
    """Return the owner's item, or None if it is missing or deleted."""
    item = store.get(item_id)
    if item is None or item.owner != owner or item.deleted:
        return None
    return item


def search_items(store, owner, text):
    return [i for i in list_items(store, owner) if text.lower() in i.title.lower()]


def delete_item(store, owner, item_id):
    item = get_item(store, owner, item_id)
    if item is not None:
        store[item_id] = replace(item, deleted=True)


def restore_item(store, owner, item_id):
    """Undo a deletion. Admin tool: works on deleted items by design."""
    item = store.get(item_id)
    if item is not None and item.owner == owner:
        store[item_id] = replace(item, deleted=False)


def billing_count(store, owner):
    """Count every stored item, deleted or not; see README's billing note."""
    return sum(1 for item in store.values() if item.owner == owner)
''',
        "tests/__init__.py": "",
        "tests/test_repo.py": """import unittest

from items.repo import (
    Item,
    billing_count,
    delete_item,
    get_item,
    list_items,
    restore_item,
    search_items,
)


class DeletedItemsTest(unittest.TestCase):
    def setUp(self):
        self.store = {
            "1": Item("1", "ann", "Red mug"),
            "2": Item("2", "ann", "Blue mug"),
        }
        delete_item(self.store, "ann", "2")

    def test_hidden_from_reads(self):
        self.assertEqual([i.id for i in list_items(self.store, "ann")], ["1"])
        self.assertIsNone(get_item(self.store, "ann", "2"))
        self.assertEqual([i.id for i in search_items(self.store, "ann", "mug")], ["1"])

    def test_still_billed_and_restorable(self):
        self.assertEqual(billing_count(self.store, "ann"), 2)
        restore_item(self.store, "ann", "2")
        self.assertEqual(get_item(self.store, "ann", "2").title, "Blue mug")


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(items): hide deleted items from reads

Deleting an item only flagged it, so it kept showing up in the owner's
lists, lookups, and searches. Reads now leave deleted items out. Billing
still counts them until they are purged, as the contract requires, and
restore_item still reaches them.
""",
)

# c1b: c1 with a description that claims only what the code checks.
SOURCES["c1b"] = replace(
    SOURCES["c1"],
    target={
        **SOURCES["c1"].target,
        "books/statement.py": SOURCES["c1"]
        .target["books/statement.py"]
        .replace(
            "raise StatementError on any other layout",
            "raise StatementError on an unknown record,\n"
            + "    a wrong field count, or an unreadable amount",
        )
        .replace(
            "The export does not follow the portal's format.",
            "The export is malformed or does not balance.",
        ),
    },
    description="""feat(books): import bank statement exports

Month-end reconciliation means typing each transaction from the bank
portal's export into the ledger by hand. import_statement parses the
export, refuses a line with an unknown record type, a wrong field count,
or an unreadable amount, refuses a statement whose transactions do not
take the opening balance to the closing one, and posts every transaction
to the ledger.
""",
)
