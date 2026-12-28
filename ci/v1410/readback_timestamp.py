"""Exact stock CE v1.4.9 readback response timestamp types, normalized to ms."""
import datetime,re
# Go time.Time MarshalJSON emits RFC3339Nano (fraction up to 9 digits),
# whereas telemetry history model emits an integer Unix millisecond stamp.
RFC3339=re.compile(r'^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$')
EPOCH=datetime.datetime(1970,1,1,tzinfo=datetime.timezone.utc)
def rfc3339_ms(value):
    assert isinstance(value,str)
    m=RFC3339.fullmatch(value);assert m is not None
    base,frac,zone=m.groups()
    if zone!='Z':assert int(zone[1:3])<=23 and int(zone[4:6])<=59
    # int64 history is milliseconds; truncate fractional nanoseconds exactly,
    # avoiding float timestamp rounding and timezone-naive conversion.
    micros=(frac or '').ljust(6,'0')[:6]
    dt=datetime.datetime.fromisoformat(base+'.'+micros+('+00:00' if zone=='Z' else zone))
    assert dt.tzinfo is not None
    delta=dt-EPOCH
    ts=delta.days*86400000+delta.seconds*1000+delta.microseconds//1000
    assert ts>10**12
    return ts
def current_stamp(row):return rfc3339_ms(row['ts'])
def history_stamp(row):
    ts=row['ts'];assert type(ts) is int and ts>10**12
    return ts

def explicit_read_denial(exc):
    # Stock AuthorizeWebSocketDeviceRead returns CodeNoPermission=201001.
    # Generic database or access errors do not establish this authorization gate.
    return re.search(r'(?:returned code |HTTP [0-9]{3}, code )201001$',str(exc)) is not None
