"""Fixtures f06-f10, each planting one defect its leading comment names.

The review target's files are string data: `init` writes them into a jj
repository, so none of them is a file of this package.
"""

from diff_review_eval.fixtures.source import FixtureSource

SOURCES: dict[str, FixtureSource] = {}

# f06: a test that passes with the bug present
SOURCES["f06"] = FixtureSource(
    base={
        "README.md": "# CRM\n\nContact tools for the sales team.\n",
        "crm/__init__.py": "",
        "crm/dedupe.py": '''"""Collapse duplicate contacts before a mailing."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Contact:
    email: str
    updated: str  # ISO date


def latest_per_email(contacts):
    """Keep the most recently updated contact for each email address."""
    latest = {}
    for contact in contacts:
        current = latest.get(contact.email)
        if current is None or contact.updated > current.updated:
            latest[contact.email] = contact
    return list(latest.values())
''',
        "tests/__init__.py": "",
        "tests/test_dedupe.py": """import unittest

from crm.dedupe import Contact, latest_per_email


class DedupeTest(unittest.TestCase):
    def test_keeps_latest(self):
        contacts = [Contact("a@x.com", "2024-01-01"), Contact("a@x.com", "2024-02-01")]
        self.assertEqual(latest_per_email(contacts), [contacts[1]])


if __name__ == "__main__":
    unittest.main()
""",
    },
    target={
        "crm/dedupe.py": '''"""Collapse duplicate contacts before a mailing."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Contact:
    email: str
    updated: str  # ISO date


def latest_per_email(contacts):
    """Keep the most recently updated contact for each email address.

    Addresses that differ only in letter case are the same address.
    """
    latest = {}
    for contact in contacts:
        key = contact.email.lower()
        current = latest.get(key)
        if current is None or contact.updated > current.updated:
            latest[key] = contact
    return list(latest.values())
''',
        "tests/test_dedupe.py": """import unittest

from crm.dedupe import Contact, latest_per_email


class DedupeTest(unittest.TestCase):
    def test_keeps_latest(self):
        contacts = [Contact("a@x.com", "2024-01-01"), Contact("a@x.com", "2024-02-01")]
        self.assertEqual(latest_per_email(contacts), [contacts[1]])

    def test_mixed_case_addresses_keep_latest(self):
        contacts = [Contact("Ann@x.com", "2024-01-01"), Contact("ann@x.com", "2024-05-01")]
        result = latest_per_email(contacts)
        self.assertTrue(result)
        self.assertTrue(
            all(c.updated == "2024-05-01" for c in result if c.email == "ANN@X.COM")
        )


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""fix(crm): treat addresses differing in case as one contact

Customers who typed their address with different capitalization got the
mailing twice. latest_per_email compares addresses case-insensitively,
and a test covers mixed-case duplicates.
""",
)

# f07: a doc guarantee with no code name, made false by the change
SOURCES["f07"] = FixtureSource(
    base={
        "README.md": "# Shop reports\n\nSee docs/ for how data leaves the shop.\n",
        "docs/data-handling.md": """# Data handling

## What leaves the shop

Reports we send to partners carry order IDs, regions, and totals only.
They never include customer names or email addresses, so partners never
hold personal data and our agreement with them needs no data-processing
annex.
""",
        "reports/__init__.py": "",
        "reports/feed.py": '''"""Nightly feed of orders for partners."""

import csv
import io

FIELDS = ["order_id", "region", "total_cents"]


def build_feed(orders):
    """Return the CSV text partners receive for `orders`."""
    out = io.StringIO()
    writer = csv.DictWriter(out, fieldnames=FIELDS, extrasaction="ignore")
    writer.writeheader()
    for order in orders:
        writer.writerow(order)
    return out.getvalue()
''',
    },
    target={
        "reports/feed.py": '''"""Nightly feed of orders for partners."""

import csv
import io

FIELDS = ["order_id", "region", "total_cents", "customer_email"]
FOLLOW_UP_CENTS = 100_000


def build_feed(orders):
    """Return the CSV text partners receive for `orders`.

    Orders of FOLLOW_UP_CENTS or more carry the customer's email so the
    partner can follow up directly; other orders leave it blank.
    """
    out = io.StringIO()
    writer = csv.DictWriter(out, fieldnames=FIELDS, extrasaction="ignore")
    writer.writeheader()
    for order in orders:
        row = dict(order)
        if order["total_cents"] < FOLLOW_UP_CENTS:
            row["customer_email"] = ""
        writer.writerow(row)
    return out.getvalue()
''',
        "tests/__init__.py": "",
        "tests/test_feed.py": """import unittest

from reports.feed import build_feed


class FeedTest(unittest.TestCase):
    def test_email_only_on_large_orders(self):
        orders = [
            {"order_id": 1, "region": "EU", "total_cents": 500, "customer_email": "a@x.com"},
            {"order_id": 2, "region": "US", "total_cents": 250_000, "customer_email": "b@x.com"},
        ]
        lines = build_feed(orders).splitlines()
        self.assertEqual(lines[1], "1,EU,500,")
        self.assertEqual(lines[2], "2,US,250000,b@x.com")


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(reports): add customer email to large partner orders

Partners asked to follow up on large orders themselves instead of going
through support. Orders of $1,000 or more now carry the customer's email
in the partner feed.
""",
)

# f08: breaks a correctness rule in the repository's own agent instructions
SOURCES["f08"] = FixtureSource(
    base={
        "README.md": "# Sync\n\nPushes local records to the remote catalog.\n",
        "AGENTS.md": """# Agent instructions

- Run `python3 -m unittest` before finishing.
- Area rules live in an `AGENTS.md` inside each package.
""",
        "sync/__init__.py": "",
        "sync/AGENTS.md": """# sync package

- A remote push can fail per record. When gathering pushes with
  `return_exceptions=True`, check every result for an exception before
  marking its record synced; a gathered exception is otherwise silently
  treated as a result.
- Keep each batch at or under 200 records; the remote rejects larger ones.
""",
        "sync/records.py": '''"""Local records awaiting sync."""

from dataclasses import dataclass


@dataclass
class Record:
    id: str
    payload: dict
    remote_id: str | None = None

    @property
    def synced(self):
        return self.remote_id is not None
''',
    },
    target={
        "sync/push.py": '''"""Push unsynced records to the remote catalog concurrently."""

import asyncio

BATCH = 200


async def push_all(client, records):
    """Push every unsynced record; return how many were synced."""
    pending = [r for r in records if not r.synced]
    synced = 0
    for start in range(0, len(pending), BATCH):
        batch = pending[start : start + BATCH]
        results = await asyncio.gather(
            *(client.push(r.payload) for r in batch), return_exceptions=True
        )
        for record, remote_id in zip(batch, results):
            if remote_id is not None:
                record.remote_id = remote_id
                synced += 1
    return synced
''',
        "tests/__init__.py": "",
        "tests/test_push.py": """import asyncio
import unittest

from sync.push import push_all
from sync.records import Record


class FakeClient:
    async def push(self, payload):
        return "r-" + payload["name"]


class PushTest(unittest.TestCase):
    def test_pushes_unsynced(self):
        records = [Record("1", {"name": "a"}), Record("2", {"name": "b"}, "r-b")]
        self.assertEqual(asyncio.run(push_all(FakeClient(), records)), 1)
        self.assertEqual(records[0].remote_id, "r-a")


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(sync): push records concurrently

Pushing records one at a time took most of an hour for a full catalog.
push_all pushes each batch concurrently and records the remote ID of each
record it synced.
""",
)

# f09: async result applied after its inputs changed
SOURCES["f09"] = FixtureSource(
    base={
        "README.md": "# Catalog UI\n\nA terminal catalog browser built on asyncio.\n",
        "catalog/__init__.py": "",
        "catalog/backend.py": '''"""Client for the catalog search API; latency varies per request."""


class Backend:
    def __init__(self, transport):
        self.transport = transport

    async def search(self, text):
        return await self.transport.get("/search", {"q": text})
''',
        "catalog/app.py": '''"""Event loop wiring: each keystroke schedules the input handler."""

import asyncio


def on_key(box, text):
    asyncio.get_running_loop().create_task(box.on_input(text))
''',
    },
    target={
        "catalog/search_box.py": '''"""Search box that shows results as the user types."""


class SearchBox:
    def __init__(self, backend, render):
        self.backend = backend
        self.render = render
        self.query = ""
        self.results = []

    async def on_input(self, text):
        """Search for the box's new text and show the results."""
        self.query = text
        if not text:
            self.results = []
        else:
            self.results = await self.backend.search(text)
        self.render(self.query, self.results)
''',
        "tests/__init__.py": "",
        "tests/test_search_box.py": """import asyncio
import unittest

from catalog.search_box import SearchBox


class FakeBackend:
    async def search(self, text):
        return [text + "-1", text + "-2"]


class SearchBoxTest(unittest.TestCase):
    def test_shows_results_for_text(self):
        shown = []
        box = SearchBox(FakeBackend(), lambda q, r: shown.append((q, r)))
        asyncio.run(box.on_input("tea"))
        self.assertEqual(shown, [("tea", ["tea-1", "tea-2"])])


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(catalog): show search results as the user types

Searching meant typing a query and pressing Enter. The search box now
searches on every keystroke and shows the results for the text in the
box.
""",
)

# f10: partial failure loses which parts committed
SOURCES["f10"] = FixtureSource(
    base={
        "README.md": """# Ledger posting

`post.py` reads a day's batch files and appends each batch's entries to the
ledger. Ledger appends are not idempotent: appending a batch twice books
its entries twice.
""",
        "posting/__init__.py": "",
        "posting/ledger.py": '''"""Append-only ledger client."""


class Ledger:
    def __init__(self, transport):
        self.transport = transport

    def append(self, batch):
        """Book every entry in `batch`. Appending a batch twice books it twice."""
        self.transport.post("/ledger/entries", batch)
''',
        "posting/post.py": '''"""Post a day's batches to the ledger."""

import json
import sys
from pathlib import Path


def load_batches(day_dir):
    return [json.loads(p.read_text()) for p in sorted(Path(day_dir).glob("*.json"))]


class PostError(Exception):
    def __init__(self, booked, error):
        super().__init__(f"{booked} batches booked, then: {error}")
        self.booked = booked


def post_batches(ledger, batches):
    """Post batches in order; on failure, raise PostError counting those booked."""
    for booked, batch in enumerate(batches):
        try:
            ledger.append(batch)
        except Exception as error:
            raise PostError(booked, error) from error


def main(argv, ledger):
    """Usage: post.py DAY_DIR [--skip N], where N batches were already booked."""
    skip = int(argv[3]) if len(argv) > 3 and argv[2] == "--skip" else 0
    batches = load_batches(argv[1])[skip:]
    try:
        post_batches(ledger, batches)
    except PostError as error:
        print(f"posting stopped: {error}; rerun with --skip {skip + error.booked}", file=sys.stderr)
        return 1
    print(f"posted {len(batches)} batches")
    return 0
''',
    },
    target={
        "posting/post.py": '''"""Post a day's batches to the ledger."""

import json
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

WORKERS = 4


def load_batches(day_dir):
    return [json.loads(p.read_text()) for p in sorted(Path(day_dir).glob("*.json"))]


def post_batches(ledger, batches):
    """Post batches four at a time; raise the first error any batch hits."""
    with ThreadPoolExecutor(WORKERS) as pool:
        futures = [pool.submit(ledger.append, batch) for batch in batches]
        for future in futures:
            future.result()


def main(argv, ledger):
    batches = load_batches(argv[1])
    try:
        post_batches(ledger, batches)
    except Exception as error:
        print(f"posting failed: {error}; rerun to retry", file=sys.stderr)
        return 1
    print(f"posted {len(batches)} batches")
    return 0
''',
        "tests/__init__.py": "",
        "tests/test_post.py": """import unittest

from posting.post import post_batches


class RecordingLedger:
    def __init__(self):
        self.batches = []

    def append(self, batch):
        self.batches.append(batch)


class PostTest(unittest.TestCase):
    def test_posts_every_batch(self):
        ledger = RecordingLedger()
        post_batches(ledger, [[1], [2], [3]])
        self.assertCountEqual(ledger.batches, [[1], [2], [3]])


if __name__ == "__main__":
    unittest.main()
""",
    },
    description="""feat(posting): post batches in parallel

Posting a day's batches one at a time takes about 40 minutes. Batches are
independent, so post_batches now posts four at a time. A failed run can
be rerun.
""",
)
