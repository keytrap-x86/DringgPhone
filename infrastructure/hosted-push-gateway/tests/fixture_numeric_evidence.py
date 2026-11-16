"""Artifact boundary: only the exact numeric fixture schema may leave Android's private file."""


def numeric_evidence(value, pid):
    keys = {"version", "pid", "network_triggers", "network_cause", "path_change_mask", "native_readout", "native_status_complete", "events", "native_events", "native_status"}
    integer = lambda number, low, high: type(number) is int and low <= number <= high
    if not isinstance(value, dict) or set(value) != keys:
        return None
    if value["version"] != 1 or not integer(value["version"], 1, 1) or value["pid"] != pid or not integer(value["pid"], 1, 2**31 - 1) or not integer(pid, 1, 2**31 - 1):
        return None
    if not integer(value["network_triggers"], 0, 1000000) or any(not integer(value[key], 0, 1) for key in ("native_readout", "native_status_complete")):
        return None
    if not integer(value["network_cause"], 0, 2) or not integer(value["path_change_mask"], 0, 31):
        return None
    events, native, statuses = value["events"], value["native_events"], value["native_status"]
    if not isinstance(events, list) or len(events) > 128 or not isinstance(native, list) or len(native) > 128 * 8 or len(native) % 8:
        return None
    if not isinstance(statuses, list) or len(statuses) > 4:
        return None
    event_bounds = [(1, 2**63 - 1), (0, 2**63 - 1), (1, 3), (0, 2), (0, 2**31 - 1), (0, 2**31 - 1), (-1, 100), (0, 1000000), (0, 2), (0, 31)]
    native_bounds = [(1, 2**63 - 1), (0, 2**63 - 1), (-3, 9), (0, 2**31 - 1), (0, 2**31 - 1), (0, 6), (0, 1), (0, 100)]
    for rows, bounds in ((events, event_bounds), ([native[index:index + 8] for index in range(0, len(native), 8)], native_bounds)):
        if any(not isinstance(row, list) or len(row) != len(bounds) or any(not integer(number, *limit) for number, limit in zip(row, bounds)) for row in rows):
            return None
    for row in statuses:
        if (not isinstance(row, list) or len(row) != 2 or not integer(row[0], 1, 2**31 - 1) or
                type(row[1]) is not int or row[1] not in {-101, -100, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 100}):
            return None
    return value


def stable_startup(value, attempts, monitor_complete):
    if not isinstance(value, dict) or type(attempts) is not int or attempts != 1 or monitor_complete is not True:
        return False
    events = value.get("events", [])
    incoming = [row for row in events if row[2:4] == [1, 2] and row[6] == 2]
    if not incoming or len({row[5] for row in incoming}) != 1:
        return False
    first = min(row[1] for row in incoming)
    endings = [row[1] for row in events if row[2:4] == [1, 2] and row[5] == incoming[0][5] and row[6] == 6 and row[1] >= first]
    if not endings:
        return False
    ended = min(endings)
    return all(row[7] == 0 for row in events if first <= row[1] <= ended)
