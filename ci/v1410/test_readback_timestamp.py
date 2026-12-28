"""Stock pinned Go serialization fixture, independent exact type and boundary tests."""
import unittest
from readback_timestamp import current_stamp,history_stamp,rfc3339_ms,explicit_read_denial
class Tests(unittest.TestCase):
    def test_exact_stock_current_and_history_vector(self):
        # Independently reproduced Go time.Time and int64 serializers from exact
        # CE v1.4.9 model declarations (3335049), not guessed API text.
        current={'ts':'2026-12-28T15:15:45.123456789Z','value':800}
        history={'ts':1798470945123,'value':800}
        self.assertEqual(current_stamp(current),1798470945123)
        self.assertEqual(history_stamp(history),1798470945123)
        self.assertEqual(current_stamp(current),history_stamp(history))
        # Exactly the former gate assumption fails on the actual current type.
        with self.assertRaises(AssertionError):assert isinstance(current['ts'],(int,float)) and not isinstance(current['ts'],bool) and current['ts']>10**12
    def test_strict_rfc3339_and_nanosecond_truncation(self):
        self.assertEqual(rfc3339_ms('2026-12-28T23:15:45.123456789+08:00'),1798470945123)
        self.assertEqual(rfc3339_ms('2026-12-28T10:15:45.123999999-05:00'),1798470945123)
        self.assertEqual(rfc3339_ms('2026-12-28T15:15:45Z'),1798470945000)
        self.assertEqual(rfc3339_ms('2026-12-28T15:15:45.124Z'),1798470945124)
        for invalid in (1798470945123,'1798470945123',True,'2026-12-28T15:15:45','2026-12-28 15:15:45Z','2026-12-28T15:15:45+0800','2026-12-28T15:15:45+24:00','2026-12-28T15:15:45+08:60','2026-02-30T15:15:45Z','2026-12-28T15:15:45.1234567891Z','2026-12-28T15:15:45Z\n','1970-01-01T00:00:00Z'):
            with self.subTest(invalid=type(invalid).__name__):
                with self.assertRaises((AssertionError,ValueError)):rfc3339_ms(invalid)
    def test_history_rejects_loose_types_and_units(self):
        for invalid in ('1798470945123',1798470945,1798470945123.0,True,'2026-12-28T15:15:45Z'):
            with self.assertRaises(AssertionError):history_stamp({'ts':invalid})
    def test_no_permission_code_only(self):
        for exact in ('GET /api/v1/telemetry/datas/current/fixture: returned code 201001','GET /api/v1/telemetry/datas/history: HTTP 403, code 201001'):
            self.assertTrue(explicit_read_denial(RuntimeError(exact)))
        for invalid in ('HTTP 500, code 101001','network error','returned code 105001','returned code 201001 and data','HTTP 403, code None'):
            self.assertFalse(explicit_read_denial(RuntimeError(invalid)))
if __name__=='__main__':unittest.main(verbosity=2)
