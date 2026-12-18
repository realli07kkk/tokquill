"""只测试判定规则，无需构建或启动浏览器。"""
from contextlib import redirect_stdout
from copy import deepcopy
import io
import unittest

import performance


class RegressionTest(unittest.TestCase):
    def setUp(self):
        self.base = {
            "version": performance.VERSION,
            "head": "abc1234",
            "dirty": False,
            "environment": ["os", "arch", "go", "node", "browser"],
            "samples": {k: [100] * n for k, (n, _, _) in performance.RULES.items()},
        }
        self.current = deepcopy(self.base)

    def compare(self):
        with redirect_stdout(io.StringIO()):
            return performance.compare(self.current, self.base)

    def test_same(self):
        self.assertEqual(self.compare(), [])

    def test_single_page_regression_cannot_be_offset(self):
        self.current["samples"]["page_lookups"][0] += 1
        self.current["samples"]["history_ms"] = [50] * 25
        self.assertEqual(self.compare(), ["page_lookups"])

    def test_tail_even_when_median_is_stable(self):
        self.current["samples"]["group_ms"][-2:] = [150, 150]
        self.assertEqual(self.compare(), ["group_ms_p95"])

    def test_memory(self):
        self.current["samples"]["js_heap_bytes"] = [110]
        self.assertEqual(self.compare(), ["js_heap_bytes"])

    def test_incomparable_or_incomplete(self):
        for bad in ([], [float("nan")], [0], [100, 100]):
            self.current["samples"]["cache_writes"] = bad
            with self.assertRaises(ValueError):
                self.compare()
        self.current = deepcopy(self.base)
        self.current["environment"][-1] = "other"
        with self.assertRaises(ValueError):
            self.compare()
        del self.base["samples"]["projects_bytes"]
        with self.assertRaises(ValueError):
            performance.validate(self.base)


if __name__ == "__main__":
    unittest.main()
