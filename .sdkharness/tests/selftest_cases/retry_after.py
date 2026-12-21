#!/usr/bin/env python3
"""Offline verdict tests for Retry-After journal timing evidence."""
import contextlib
import io
import runpy
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]


class RetryAfterEvidence(unittest.TestCase):
    def test_sampler_records_poll_errors_and_missing_first(self):
        for status in (429, 503):
            with self.subTest(status=status):
                g = runpy.run_path(str(ROOT / 'resilience' / f'api.retry_after_{status}'))
                stamps = g['Stamps']()
                class Stop:
                    calls = 0
                    def is_set(self):
                        return self.calls >= 2
                    def wait(self, _):
                        self.calls += 1
                stamps._stop = Stop()
                responses = [ValueError('discarded'), {'entries': [{'seq': 2}]}]
                def poll(*_):
                    value = responses.pop(0)
                    if isinstance(value, Exception):
                        raise value
                    return value
                with mock.patch.dict(g['Stamps']._run.__globals__, {'control': poll}):
                    stamps._run()
                with self.assertRaises(g['Failure']) as caught:
                    stamps.gap({'seq': 1}, {'seq': 2})
                self.assertEqual(caught.exception.step, 'timing evidence')
                self.assertIn('seq 1', caught.exception.detail)
                self.assertIn('1 failed polls', caught.exception.detail)
                self.assertIn('ValueError', caught.exception.detail)

    def test_verdicts(self):
        for status in (429, 503):
            path = ROOT / 'resilience' / f'api.retry_after_{status}'
            for gap, expected in ((None, 'FAIL (timing evidence --'), (4, 'PASS'),
                                  (1, 'sooner than the 2 s Retry-After')):
                with self.subTest(status=status, gap=gap):
                    mod = runpy.run_path(str(path))
                    run = mod['run']
                    g = run.__globals__
                    entries = [dict(seq=1, endpoint='b2_list_file_names', fault='injected', status=status),
                               dict(seq=2, endpoint='b2_list_file_names', fault=None, status=200)]
                    class TF:
                        def must_apply(self, *args):
                            pass
                        def output(self, name):
                            return [g['OBJECT_NAME']]
                    class Samples(g['Stamps']):
                        def __enter__(self):
                            self.seen[1] = 10.0
                            if gap is not None:
                                self.seen[2] = 10.0 + gap
                            return self
                        def __exit__(self, *_):
                            pass
                    clock = iter((0, 4, 10, 14))
                    out = io.StringIO()
                    with mock.patch.dict(g, {'setup': lambda *a: TF(), 'arm': lambda: None,
                                             'journal': lambda: entries, 'Stamps': Samples}), \
                         mock.patch.object(g['time'], 'monotonic', side_effect=lambda: next(clock)), \
                         mock.patch.object(g['time'], 'sleep'), contextlib.redirect_stdout(out):
                        result = g['main']()
                    self.assertIn(expected, out.getvalue())
                    self.assertEqual(result, 0 if gap == 4 else 1)
                    if gap is None:
                        self.assertIn('seq 2', out.getvalue())
                        self.assertIn('failed polls', out.getvalue())
                        self.assertNotIn('setup -- KeyError', out.getvalue())


if __name__ == '__main__':
    unittest.main()
