#!/usr/bin/env python3
"""Merge the per-row traceability files into docs/parity.md.

Reads docs/parity-status/{CORE,ENG,RT,PLAT,UI}.tsv (tab separated: id, state, go_package, go_tests, impl, note) and
rewrites, in docs/parity.md, only:

  * the `Go package`, `Go test` and `State` cells of every row of the CORE/ENG/RT/PLAT/UI tables;
  * the dated note at the top (the line starting `> **Note (update of`);
  * the two summary tables `### Row counts per prefix` and `### State counts per prefix`.

Every other cell and all other prose are left byte for byte as they are. The result depends only on the inputs, so a
second run changes nothing (idempotent).

State shown in the table (the five legend states plus two visible markers):

  tested, ported, gap, n/a, todo   as in the TSV
  `ported ⚠ divergence`            a divergence from Rust that is kept (TSV: state `divergence`, or state `ported`
                                   with a note starting `divergence:`)
  `gap ⚠ proposed`                 a gap nobody accepted yet (TSV: state `proposed-gap`, or state `gap` with a note
                                   starting `proposed-gap:` or containing `; proposed-gap:`)

Usage:
  scripts/parity-merge.py             rewrite docs/parity.md in place
  scripts/parity-merge.py --check     exit 1 when docs/parity.md is not up to date with the TSVs (writes nothing)
  scripts/parity-merge.py --check-gaps  also verify docs/parity-gaps.md against the TSVs (see check_gaps)

Exit status: 0 success; 1 --check / --check-gaps found a difference; 2 inconsistent input (missing or extra row,
duplicate ID, unknown state, malformed line). Python 3 standard library only.

History: the generator that first produced docs/parity.md is not in the repository. This script supersedes it for the
three Go columns, the dated note and the summary tables; the Rust columns still come from docs/parity-parts/*.md.
"""
import re
import sys
from collections import Counter, OrderedDict
from pathlib import Path

DATE = "2026-11-26"
ROOT = Path(__file__).resolve().parent.parent
DOCS = ROOT / "docs"
PARITY = DOCS / "parity.md"
GAPS = DOCS / "parity-gaps.md"
STATUS = DOCS / "parity-status"
PARTS = DOCS / "parity-parts"

PREFIXES = ["CORE", "ENG", "RT", "PLAT", "UI"]
PART_FILE = {"CORE": "app-core.md", "ENG": "engine-realtime.md", "RT": "engine-realtime.md",
             "PLAT": "platform.md", "UI": "ui.md"}
BASE_STATES = ["tested", "ported", "gap", "n/a", "todo"]
LITERAL_STATES = BASE_STATES + ["divergence", "proposed-gap"]
DIVERGENCE_MARK = "⚠ divergence"
PROPOSED_MARK = "⚠ proposed"
ROW_RE = re.compile(r"^\| ((?:CORE|ENG|RT|PLAT|UI)-\d+) \|")
CELL_SPLIT = re.compile(r"(?<!\\)\|")
CELLS_PER_ROW = 9  # ID, Area, OS, Behaviour, Rust source, Rust test, Go package, Go test, State
SECTION_END = "## Open questions carried over"


class InputError(Exception):
    pass


def esc(text):
    return text.replace("|", "\\|")


def cell(value):
    return " " + esc(value) + " "


def load_tsvs():
    """Returns OrderedDict id -> dict(base, marker, package, tests, note)."""
    rows = OrderedDict()
    for prefix in PREFIXES:
        path = STATUS / (prefix + ".tsv")
        if not path.exists():
            raise InputError("missing " + str(path))
        lines = path.read_text(encoding="utf-8").split("\n")
        if lines and lines[-1] == "":
            lines.pop()
        if not lines or lines[0].split("\t")[:2] != ["id", "state"]:
            raise InputError(str(path) + ": first line is not the header `id<TAB>state...`")
        for n, line in enumerate(lines[1:], start=2):
            f = line.split("\t")
            if len(f) < 6:
                f += [""] * (6 - len(f))
            if len(f) > 6:
                raise InputError("%s:%d: %d fields, expected 6" % (path.name, n, len(f)))
            rid, state, pkg, tests, impl, note = f
            if not re.fullmatch(prefix + r"-\d+", rid):
                raise InputError("%s:%d: id %r does not belong to %s" % (path.name, n, rid, prefix))
            if rid in rows:
                raise InputError("%s:%d: duplicate id %s" % (path.name, n, rid))
            if state not in LITERAL_STATES:
                raise InputError("%s:%d: unknown state %r for %s" % (path.name, n, state, rid))
            base, marker = state, ""
            if state == "divergence":
                base, marker = "ported", DIVERGENCE_MARK
            elif state == "proposed-gap":
                base, marker = "gap", PROPOSED_MARK
            elif state == "ported" and note.startswith("divergence:"):
                marker = DIVERGENCE_MARK
            elif state == "gap" and (note.startswith("proposed-gap:") or "; proposed-gap:" in note):
                marker = PROPOSED_MARK
            elif state == "tested" and (note.startswith("divergence:") or note.startswith("proposed-gap:")):
                # A tested row that also carries a flag: keep it visible rather than hide it.
                marker = DIVERGENCE_MARK if note.startswith("divergence:") else PROPOSED_MARK
            rows[rid] = dict(base=base, marker=marker, package=pkg, tests=tests, note=note)
    return rows


def state_label(r):
    return r["base"] + (" " + r["marker"] if r["marker"] else "")


def package_cell(pkg):
    if pkg in ("", "-"):
        return "—"
    if pkg == ".":
        return ". (module root)"
    return pkg


def tests_cell(tests):
    if tests in ("", "-"):
        return "—"
    return ", ".join(t for t in tests.split(",") if t)


def part_row_counts():
    out = {}
    for prefix in PREFIXES:
        text = (PARTS / PART_FILE[prefix]).read_text(encoding="utf-8")
        out[prefix] = len(re.findall(r"^\| " + prefix + r"-\d+ \|", text, flags=re.M))
    return out


def summary_row_counts(rows):
    c = Counter(rid.split("-")[0] for rid in rows)
    return c


def build_row_count_table(rows, table_rows, part_counts):
    out = ["| Prefix | Part file | Rows in part file | Rows in this table | Match |", "|---|---|---|---|---|"]
    tp = tt = 0
    allmatch = True
    for p in PREFIXES:
        a, b = part_counts[p], table_rows[p]
        tp += a
        tt += b
        ok = a == b == summary_row_counts(rows)[p]
        allmatch &= ok
        out.append("| %s | `%s` | %d | %d | %s |" % (p, PART_FILE[p], a, b, "yes" if ok else "NO"))
    out.append("| **Total** | | %d | %d | %s |" % (tp, tt, "yes" if allmatch and tp == tt else "NO"))
    return out


def build_state_table(rows):
    cols = BASE_STATES
    head = "| Prefix | " + " | ".join("`%s`" % s for s in cols) + " | Total | " + \
        "of which `%s` | of which `%s` |" % (DIVERGENCE_MARK, PROPOSED_MARK)
    out = [head, "|---|" + "---:|" * (len(cols) + 3)]
    tot = Counter()
    for p in PREFIXES:
        c = Counter()
        for rid, r in rows.items():
            if rid.startswith(p + "-"):
                c[r["base"]] += 1
                if r["marker"] == DIVERGENCE_MARK:
                    c["div"] += 1
                if r["marker"] == PROPOSED_MARK:
                    c["prop"] += 1
        total = sum(c[s] for s in cols)
        tot.update(c)
        out.append("| %s | " % p + " | ".join(str(c[s]) for s in cols) + " | %d | %d | %d |" % (total, c["div"], c["prop"]))
    total = sum(tot[s] for s in cols)
    out.append("| **Total** | " + " | ".join("**%d**" % tot[s] for s in cols) +
               " | **%d** | **%d** | **%d** |" % (total, tot["div"], tot["prop"]))
    return out, tot, total


def build_note(tot, total):
    return ("> **Note (update of %s).** `tested` means a Go test that cites the row ID passed on macOS arm64 and checks "
            "the row; no row has been executed on Windows or Linux, whose code is compiled only. The `Go package`, "
            "`Go test` and `State` columns are merged from `docs/parity-status/*.tsv` by "
            "`apps/desktop-mygo/scripts/parity-merge.py` (re-run it after the TSVs change; `--check` tells whether this "
            "file is current). Counts: %d rows, %d `tested`, %d `ported`, %d `gap`, %d `n/a`, %d `todo`; of the "
            "`ported` rows %d are marked `%s` and of the `gap` rows %d are marked `%s`. Every accepted gap, every "
            "proposed gap, every divergence and every open decision is explained in "
            "`apps/desktop-mygo/docs/parity-gaps.md`. The part files in `docs/parity-parts/` keep the planned values "
            "of these columns; the merge script, not a regenerated table, owns them now."
            % (DATE, total, tot["tested"], tot["ported"], tot["gap"], tot["n/a"], tot["todo"],
               tot["div"], DIVERGENCE_MARK, tot["prop"], PROPOSED_MARK))


def replace_table_after(lines, heading, new_table):
    """Replaces the first table that follows `heading` (a whole line). Returns the new list of lines."""
    try:
        h = lines.index(heading)
    except ValueError:
        raise InputError("parity.md: heading not found: " + heading)
    i = h + 1
    while i < len(lines) and not lines[i].startswith("|"):
        i += 1
    j = i
    while j < len(lines) and lines[j].startswith("|"):
        j += 1
    if i == j:
        raise InputError("parity.md: no table after " + heading)
    return lines[:i] + new_table + lines[j:]


def merge(text, rows):
    lines = text.split("\n")
    end = next((k for k, l in enumerate(lines) if l == SECTION_END), None)
    if end is None:
        raise InputError("parity.md: section not found: " + SECTION_END)
    seen = set()
    table_rows = Counter()
    for k in range(end):
        m = ROW_RE.match(lines[k])
        if not m:
            continue
        rid = m.group(1)
        # Only rows of the CORE/ENG/RT/PLAT/UI tables: those lines have exactly 9 cells.
        parts = CELL_SPLIT.split(lines[k])
        if parts[0] != "" or parts[-1] != "" or len(parts) - 2 != CELLS_PER_ROW:
            raise InputError("parity.md line %d: row %s has %d cells, expected %d" % (k + 1, rid, len(parts) - 2, CELLS_PER_ROW))
        if rid in seen:
            raise InputError("parity.md line %d: duplicate row %s" % (k + 1, rid))
        seen.add(rid)
        if rid not in rows:
            raise InputError("parity.md has row %s without a TSV line" % rid)
        r = rows[rid]
        cells = parts[1:-1]
        cells[6] = cell(package_cell(r["package"]))
        cells[7] = cell(tests_cell(r["tests"]))
        cells[8] = cell(state_label(r))
        lines[k] = "|" + "|".join(cells) + "|"
        table_rows[rid.split("-")[0]] += 1
    missing = [rid for rid in rows if rid not in seen]
    if missing:
        raise InputError("TSV rows without a row in parity.md: " + ", ".join(missing[:20]) + (" ..." if len(missing) > 20 else ""))
    state_table, tot, total = build_state_table(rows)
    lines = replace_table_after(lines, "### Row counts per prefix", build_row_count_table(rows, table_rows, part_row_counts()))
    lines = replace_table_after(lines, "### State counts per prefix", state_table)
    for k, l in enumerate(lines):
        if l.startswith("> **Note (update of"):
            lines[k] = build_note(tot, total)
            break
    else:
        raise InputError("parity.md: dated note line (`> **Note (update of`) not found")
    return "\n".join(lines), state_table, rows


# ---- parity-gaps.md check ---------------------------------------------------------------------------------------

ID_RE = re.compile(r"\b(CORE|ENG|RT|PLAT|UI)-(\d+)(?:\.\.(\d+))?")


def ids_in(text):
    found = set()
    for m in ID_RE.finditer(text):
        a = int(m.group(2))
        b = int(m.group(3)) if m.group(3) else a
        width = len(m.group(2))
        for n in range(a, b + 1):
            found.add("%s-%0*d" % (m.group(1), width, n))
    return found


def check_gaps(rows):
    """Every flagged row must appear in parity-gaps.md and every ID it mentions must exist in the TSVs."""
    text = GAPS.read_text(encoding="utf-8")
    mentioned = ids_in(text)
    unknown = sorted(i for i in mentioned if i not in rows)
    flagged = sorted(rid for rid, r in rows.items() if r["base"] in ("gap", "n/a", "todo") or r["marker"])
    absent = [rid for rid in flagged if rid not in mentioned]
    by = Counter()
    for rid in flagged:
        r = rows[rid]
        by["gap/proposed" if r["marker"] == PROPOSED_MARK else "divergence" if r["marker"] else r["base"]] += 1
    print("parity-gaps.md: %d row IDs mentioned, %d flagged rows (%s)" % (len(mentioned), len(flagged),
          ", ".join("%s %d" % kv for kv in sorted(by.items()))))
    print("  IDs mentioned that do not exist in the TSVs: %s" % (unknown or "none"))
    print("  flagged rows absent from the document:       %s" % (absent or "none"))
    return not unknown and not absent


def main(argv):
    check = "--check" in argv
    gaps = "--check-gaps" in argv
    unknown_args = [a for a in argv if a not in ("--check", "--check-gaps")]
    if unknown_args:
        print("usage: parity-merge.py [--check] [--check-gaps]", file=sys.stderr)
        return 2
    try:
        rows = load_tsvs()
        old = PARITY.read_text(encoding="utf-8")
        new, state_table, _ = merge(old, rows)
    except InputError as e:
        print("parity-merge: ERROR: %s" % e, file=sys.stderr)
        return 2
    status = 0
    if check:
        if new != old:
            print("parity-merge: docs/parity.md is NOT up to date with docs/parity-status/*.tsv (run scripts/parity-merge.py)",
                  file=sys.stderr)
            status = 1
        else:
            print("parity-merge: docs/parity.md is up to date (%d rows)" % len(rows))
    else:
        if new != old:
            PARITY.write_text(new, encoding="utf-8")
            print("parity-merge: docs/parity.md updated (%d rows)" % len(rows))
        else:
            print("parity-merge: docs/parity.md already up to date (%d rows)" % len(rows))
        print("\n".join(state_table))
    if gaps and not check_gaps(rows):
        status = 1
    return status


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
