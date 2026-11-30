import os
import unittest

from tally.core import load_rows, totals

DATA = os.path.join(os.path.dirname(__file__), "..", "data")


class CoreTest(unittest.TestCase):
    def test_loads_every_row(self):
        self.assertEqual(len(load_rows(os.path.join(DATA, "sample.csv"))), 5)

    def test_totals_by_category(self):
        rows = [{"date": "2026-01-02", "category": "food", "amount": "3.10"}, {"date": "2026-01-03", "category": "food", "amount": "1.20"}]
        self.assertEqual(totals(rows), {"food": 4.3})

    def test_empty_input(self):
        self.assertEqual(totals([]), {})
