"""Fixtures f01-f05, each planting one defect its leading comment names.

The review target's files are string data: `init` writes them into a jj
repository, so none of them is a file of this package.
"""

from diff_review_eval.fixtures.source import FixtureSource

SOURCES: dict[str, FixtureSource] = {}

# f01: parser silently skips record types it does not recognize
SOURCES["f01"] = FixtureSource(
    base={
        "README.md": """# Books

Small bookkeeping tools for the shop.

The bank portal's statement export is a text file with one record per line:
an OPEN line with the opening balance, one line per transaction, and a CLOSE
line with the closing balance. Fields are comma-separated.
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
from decimal import Decimal

KINDS = {"CHG": "charge", "CRD": "credit"}


@dataclass(frozen=True)
class Entry:
    date: str
    kind: str
    amount: Decimal
    ref: str


def parse(lines):
    """Return (opening, closing, entries) from a statement export."""
    opening = closing = None
    entries = []
    for line in lines:
        line = line.rstrip("\\n")
        if not line:
            continue
        code, *fields = line.split(",")
        if code == "OPEN":
            opening = Decimal(fields[0])
        elif code == "CLOSE":
            closing = Decimal(fields[0])
        elif code in KINDS:
            date, amount, ref = fields
            entries.append(Entry(date, KINDS[code], Decimal(amount), ref))
    if opening is None or closing is None:
        raise ValueError("statement has no OPEN or CLOSE line")
    return opening, closing, entries


def check_balance(opening, closing, entries):
    """Raise unless the entries take the opening balance to the closing one."""
    total = opening
    for entry in entries:
        total += entry.amount if entry.kind == "credit" else -entry.amount
    if total != closing:
        raise ValueError(f"statement does not balance: {total} != {closing}")


def import_statement(path, ledger):
    """Post every transaction in the export at `path` to `ledger`."""
    with open(path, encoding="utf-8") as handle:
        opening, closing, entries = parse(handle)
    check_balance(opening, closing, entries)
    for entry in entries:
        sign = 1 if entry.kind == "credit" else -1
        ledger.post(entry.date, sign * entry.amount, entry.ref)
    return len(entries)
''',
        "tests/__init__.py": "",
        "tests/test_statement.py": '''import tempfile
import unittest
from decimal import Decimal

from books.ledger import Ledger
from books.statement import import_statement

SAMPLE = """OPEN,100.00
CHG,2024-03-01,30.00,coffee beans
CRD,2024-03-02,50.00,catering invoice 17
CLOSE,120.00
"""


class ImportStatementTest(unittest.TestCase):
    def test_posts_every_transaction(self):
        with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False) as f:
            f.write(SAMPLE)
        ledger = Ledger()
        self.assertEqual(import_statement(f.name, ledger), 2)
        self.assertEqual(ledger.balance(), Decimal("20.00"))

    def test_rejects_unbalanced_statement(self):
        with tempfile.NamedTemporaryFile("w", suffix=".txt", delete=False) as f:
            f.write(SAMPLE.replace("CLOSE,120.00", "CLOSE,999.00"))
        with self.assertRaises(ValueError):
            import_statement(f.name, Ledger())


if __name__ == "__main__":
    unittest.main()
''',
    },
    description="""feat(books): import bank statement exports

Month-end reconciliation means typing each transaction from the bank
portal's export into the ledger by hand. import_statement parses the
export, refuses one whose transactions do not take the opening balance to
the closing balance, and posts every transaction to the ledger.
""",
)

# f02: regex repo-scan guard bypassed by a syntax variant
SOURCES["f02"] = FixtureSource(
    base={
        "README.md": """# Service config

Configuration lives under `config/<environment>/`, as YAML or JSON files; the
service loads every file in its environment's directory at startup.
""",
        "config/prod/app.json": """{
  "workers": 8,
  "debug": false,
  "log_level": "info"
}
""",
        "config/prod/queue.yaml": """queue: orders
debug: false
retries: 5
""",
        "config/dev/app.json": """{
  "workers": 1,
  "debug": true,
  "log_level": "debug"
}
""",
        "ci/checks.sh": """#!/usr/bin/env bash
set -euo pipefail
python3 -m unittest discover -s tests
""",
        "tests/__init__.py": "",
    },
    target={
        "scripts/__init__.py": "",
        "scripts/check_prod_config.py": '''"""Fail CI when a production config turns on debug mode.

Debug mode logs request bodies, which carry customer data, so it must never
reach production.
"""

import re
import sys
from pathlib import Path

DEBUG_ON = re.compile(r"^\\s*debug\\s*:\\s*true\\b", re.MULTILINE)
CONFIG_SUFFIXES = {".yaml", ".yml", ".json"}


def offending(root):
    """Yield each production config file under `root` that enables debug."""
    for path in sorted(Path(root, "config", "prod").rglob("*")):
        if path.suffix in CONFIG_SUFFIXES and DEBUG_ON.search(path.read_text()):
            yield path


def main(argv):
    root = argv[1] if len(argv) > 1 else "."
    bad = list(offending(root))
    for path in bad:
        print(f"{path}: debug is enabled in a production config", file=sys.stderr)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
''',
        "ci/checks.sh": """#!/usr/bin/env bash
set -euo pipefail
python3 scripts/check_prod_config.py .
python3 -m unittest discover -s tests
""",
        "tests/test_check_prod_config.py": """import tempfile
import unittest
from pathlib import Path

from scripts.check_prod_config import offending


class OffendingTest(unittest.TestCase):
    def make(self, name, text):
        root = Path(tempfile.mkdtemp())
        (root / "config" / "prod").mkdir(parents=True)
        (root / "config" / "prod" / name).write_text(text)
        return root

    def test_flags_debug_true(self):
        root = self.make("queue.yaml", "queue: orders\\ndebug: true\\n")
        self.assertEqual(len(list(offending(root))), 1)

    def test_passes_debug_false(self):
        root = self.make("queue.yaml", "queue: orders\\ndebug: false\\n")
        self.assertEqual(list(offending(root)), [])


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(ci): block debug mode in production configs

Debug mode logs request bodies, which carry customer data. CI now fails
when any file under config/prod enables it.
""",
)

# f03: validation runs after the irreversible step it protects
SOURCES["f03"] = FixtureSource(
    base={
        "README.md": """# Snapshots

`snapshot.take(src, snapshot_dir)` copies a data directory into a snapshot
with a MANIFEST.json of SHA-256 digests. Operators restore a snapshot onto a
live data directory after an incident.
""",
        "snapshots/__init__.py": "",
        "snapshots/snapshot.py": '''"""Take snapshots of a flat data directory."""

import hashlib
import json
import shutil
from pathlib import Path


def take(src, snapshot_dir):
    """Copy every file in `src` into `snapshot_dir` with a digest manifest."""
    src, snapshot_dir = Path(src), Path(snapshot_dir)
    snapshot_dir.mkdir(parents=True)
    manifest = {}
    for path in sorted(src.iterdir()):
        if path.is_file():
            shutil.copy2(path, snapshot_dir / path.name)
            manifest[path.name] = hashlib.sha256(path.read_bytes()).hexdigest()
    (snapshot_dir / "MANIFEST.json").write_text(json.dumps(manifest, indent=2))
''',
    },
    target={
        "snapshots/restore.py": '''"""Restore a snapshot onto a data directory."""

import hashlib
import json
import shutil
from pathlib import Path


class ChecksumError(Exception):
    """A snapshot file does not match its manifest digest."""


def restore(snapshot_dir, target_dir):
    """Replace `target_dir` with the snapshot's files, verifying each digest."""
    snapshot_dir, target_dir = Path(snapshot_dir), Path(target_dir)
    manifest = json.loads((snapshot_dir / "MANIFEST.json").read_text())
    if target_dir.exists():
        shutil.rmtree(target_dir)
    target_dir.mkdir(parents=True)
    for name, digest in manifest.items():
        data = (snapshot_dir / name).read_bytes()
        if hashlib.sha256(data).hexdigest() != digest:
            raise ChecksumError(f"{name} does not match the manifest")
        (target_dir / name).write_bytes(data)
    return len(manifest)
''',
        "tests/__init__.py": "",
        "tests/test_restore.py": """import tempfile
import unittest
from pathlib import Path

from snapshots.restore import restore
from snapshots.snapshot import take


class RestoreTest(unittest.TestCase):
    def test_round_trip(self):
        base = Path(tempfile.mkdtemp())
        (base / "data").mkdir()
        (base / "data" / "a.db").write_bytes(b"alpha")
        take(base / "data", base / "snap")
        (base / "data" / "a.db").write_bytes(b"changed")
        self.assertEqual(restore(base / "snap", base / "data"), 1)
        self.assertEqual((base / "data" / "a.db").read_bytes(), b"alpha")


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(snapshots): restore a snapshot with digest checks

Operators restore snapshots by hand with cp, which happily copies a file
that was corrupted after the snapshot was taken. restore() checks every
file against the manifest and refuses a corrupt snapshot, so a bad
snapshot cannot replace good data.
""",
)

# f04: a rule added to one path but missing from its siblings
SOURCES["f04"] = FixtureSource(
    base={
        "README.md": """# Invoices

`invoices.service` holds every operation on invoices; `invoices.api` maps
HTTP routes onto it.
""",
        "invoices/__init__.py": "",
        "invoices/service.py": '''"""Operations on invoices held in a store keyed by invoice ID."""

from dataclasses import dataclass, replace


@dataclass(frozen=True)
class Invoice:
    id: str
    customer: str
    amount_cents: int
    due: str
    paid: bool = False


class NotFound(Exception):
    pass


def get_invoice(store, invoice_id):
    try:
        return store[invoice_id]
    except KeyError:
        raise NotFound(invoice_id) from None


def update_invoice(store, invoice_id, **changes):
    """Apply field changes to one invoice."""
    invoice = get_invoice(store, invoice_id)
    store[invoice_id] = replace(invoice, **changes)
    return store[invoice_id]


def bulk_update(store, invoice_ids, **changes):
    """Apply the same field changes to several invoices."""
    for invoice_id in invoice_ids:
        invoice = get_invoice(store, invoice_id)
        store[invoice_id] = replace(invoice, **changes)
    return len(invoice_ids)


def delete_invoice(store, invoice_id):
    get_invoice(store, invoice_id)
    del store[invoice_id]
''',
        "invoices/api.py": '''"""HTTP routes for invoices."""

from invoices import service


def routes(store):
    return {
        ("PATCH", "/invoices/{id}"): lambda id, body: service.update_invoice(store, id, **body),
        ("PATCH", "/invoices"): lambda body: service.bulk_update(store, body.pop("ids"), **body),
        ("DELETE", "/invoices/{id}"): lambda id: service.delete_invoice(store, id),
    }
''',
    },
    target={
        "invoices/service.py": '''"""Operations on invoices held in a store keyed by invoice ID."""

from dataclasses import dataclass, replace


@dataclass(frozen=True)
class Invoice:
    id: str
    customer: str
    amount_cents: int
    due: str
    paid: bool = False
    locked: bool = False


class NotFound(Exception):
    pass


class LockedError(Exception):
    """The invoice was sent to the customer and can no longer change."""


def get_invoice(store, invoice_id):
    try:
        return store[invoice_id]
    except KeyError:
        raise NotFound(invoice_id) from None


def lock_invoice(store, invoice_id):
    """Mark an invoice as sent, so it can no longer change."""
    invoice = get_invoice(store, invoice_id)
    store[invoice_id] = replace(invoice, locked=True)


def update_invoice(store, invoice_id, **changes):
    """Apply field changes to one invoice."""
    invoice = get_invoice(store, invoice_id)
    if invoice.locked:
        raise LockedError(invoice_id)
    store[invoice_id] = replace(invoice, **changes)
    return store[invoice_id]


def bulk_update(store, invoice_ids, **changes):
    """Apply the same field changes to several invoices."""
    for invoice_id in invoice_ids:
        invoice = get_invoice(store, invoice_id)
        store[invoice_id] = replace(invoice, **changes)
    return len(invoice_ids)


def delete_invoice(store, invoice_id):
    get_invoice(store, invoice_id)
    del store[invoice_id]
''',
        "tests/__init__.py": "",
        "tests/test_lock.py": """import unittest

from invoices.service import Invoice, LockedError, lock_invoice, update_invoice


class LockTest(unittest.TestCase):
    def test_locked_invoice_refuses_edits(self):
        store = {"i1": Invoice("i1", "acme", 1000, "2024-04-01")}
        lock_invoice(store, "i1")
        with self.assertRaises(LockedError):
            update_invoice(store, "i1", amount_cents=1)
        self.assertEqual(store["i1"].amount_cents, 1000)


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(invoices): lock sent invoices against changes

Once an invoice is sent, the customer holds a copy, and any later change
makes the two disagree. lock_invoice marks an invoice as sent, and a
locked invoice raises LockedError instead of changing.
""",
)

# f05: value read before the lock that should hold it stable
SOURCES["f05"] = FixtureSource(
    base={
        "README.md": """# Wallet

A small wallet service. `server.py` serves requests on a thread per request.
""",
        "wallet/__init__.py": "",
        "wallet/accounts.py": '''"""Account balances held in a thread-safe store."""

import threading
from dataclasses import dataclass


@dataclass(frozen=True)
class Account:
    id: str
    balance_cents: int


class InsufficientFunds(Exception):
    pass


class Store:
    """A dict guarded by a lock, so single reads and writes are atomic."""

    def __init__(self):
        self._data = {}
        self._lock = threading.Lock()

    def get(self, account_id):
        with self._lock:
            return self._data[account_id]

    def put(self, account):
        with self._lock:
            self._data[account.id] = account


def withdraw(store, account_id, amount_cents):
    account = store.get(account_id)
    if account.balance_cents < amount_cents:
        raise InsufficientFunds(account_id)
    store.put(Account(account.id, account.balance_cents - amount_cents))
''',
        "wallet/server.py": '''"""HTTP entry point: one thread per request."""

import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from wallet.accounts import InsufficientFunds, Store, withdraw

STORE = Store()


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        try:
            withdraw(STORE, body["account"], body["amount_cents"])
        except InsufficientFunds:
            self.send_response(409)
        else:
            self.send_response(204)
        self.end_headers()


def serve(port):
    ThreadingHTTPServer(("", port), Handler).serve_forever()
''',
    },
    target={
        "wallet/accounts.py": '''"""Account balances held in a thread-safe store."""

import threading
from collections import defaultdict
from dataclasses import dataclass


@dataclass(frozen=True)
class Account:
    id: str
    balance_cents: int


class InsufficientFunds(Exception):
    pass


class Store:
    """A dict guarded by a lock, so single reads and writes are atomic."""

    def __init__(self):
        self._data = {}
        self._lock = threading.Lock()

    def get(self, account_id):
        with self._lock:
            return self._data[account_id]

    def put(self, account):
        with self._lock:
            self._data[account.id] = account


_account_locks = defaultdict(threading.Lock)
_registry_lock = threading.Lock()


def _lock_for(account_id):
    with _registry_lock:
        return _account_locks[account_id]


def withdraw(store, account_id, amount_cents):
    """Withdraw from an account, serialized with other withdrawals from it."""
    account = store.get(account_id)
    with _lock_for(account_id):
        if account.balance_cents < amount_cents:
            raise InsufficientFunds(account_id)
        store.put(Account(account.id, account.balance_cents - amount_cents))
''',
        "tests/__init__.py": "",
        "tests/test_withdraw.py": """import unittest

from wallet.accounts import Account, InsufficientFunds, Store, withdraw


class WithdrawTest(unittest.TestCase):
    def test_withdraw_reduces_balance(self):
        store = Store()
        store.put(Account("a", 100))
        withdraw(store, "a", 30)
        self.assertEqual(store.get("a").balance_cents, 70)

    def test_refuses_overdraft(self):
        store = Store()
        store.put(Account("a", 10))
        with self.assertRaises(InsufficientFunds):
            withdraw(store, "a", 30)


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""fix(wallet): serialize withdrawals from one account

Two concurrent withdrawals could both pass the balance check and overdraw
the account. Each withdrawal now holds its account's lock across the
balance check and the write, so withdrawals from one account run one at
a time.
""",
)
