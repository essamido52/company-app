"""Runs the native-UI checks that the retired web page's browser tests used to carry.

Each check is a standalone script under native/tests that builds the real Qt widgets
offscreen, drives them, and exits non-zero on a real failure. This runner gives each one
a stable id, runs it in its own process (so one crash cannot hide the others), and writes
the results into the gate's e2e-results.json so the requirement matrix can see them.

Usage: python3 native/run_native_checks.py [e2e-results.json]
"""
import json
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
def _registry():
    """The check ids come from src/scripts/native-checks.mjs, the one place they are listed
    (src/app/reqrefs_test.go resolves requirement refs by reading that file's text)."""
    out = subprocess.run(["node", os.path.join(HERE, "..", "src", "scripts", "native-checks.mjs"), "--list"],
                         capture_output=True, text=True, timeout=60)
    if out.returncode != 0:
        raise SystemExit("could not read the native check registry: " + (out.stderr or "").strip()[:300])
    return json.loads(out.stdout)


CHECKS = [(c["id"], c["file"], bool(c.get("gap"))) for c in _registry()]


def main():
    out = sys.argv[1] if len(sys.argv) > 1 else ""
    env = dict(os.environ)
    env.setdefault("QT_QPA_PLATFORM", "offscreen")
    env.setdefault("XDG_RUNTIME_DIR", "/tmp")
    results = []
    failed = 0
    # A check marked "gap" belongs to a requirement that is not built yet: it runs and records
    # the truth (pass=false, so the requirement matrix shows the row UNCOVERED) without failing
    # the gate by itself. The registry says which ones are gaps and why.
    known_gaps = {cid for cid, _, gap in CHECKS if gap}
    for cid, rel, _gap in CHECKS:
        path = os.path.join(HERE, "tests", rel)
        if not os.path.exists(path):
            detail = "ملف الفحص مش موجود: " + rel
            results.append({"id": cid, "pass": False, "detail": detail})
            if _gap:
                print("PENDING %s: %s (not in this tree yet, recorded as uncovered)" % (cid, detail))
            else:
                failed += 1
                print("FAIL %s: %s" % (cid, detail))
            continue
        try:
            p = subprocess.run([sys.executable, path], capture_output=True, text=True,
                               timeout=180, env=env, cwd=HERE)
            ok = p.returncode == 0
            raw = (p.stdout or "") + (p.stderr or "")
            lines = [l for l in raw.splitlines()
                     if l.strip() and "propagateSizeHints" not in l and "does not support raise" not in l]
            if ok:
                detail = lines[-1][:300] if lines else "ok"
            else:
                fails = [l for l in lines if l.startswith("FAIL")]
                detail = " | ".join(fails)[:400] if fails else (lines[-1][:400] if lines else "exit %d" % p.returncode)
        except subprocess.TimeoutExpired:
            ok = False
            detail = "الفحص عدّى 180 ثانية واتقتل"
        results.append({"id": cid, "pass": ok, "detail": detail})
        if ok:
            print("PASS " + cid + ": " + detail)
        elif cid in known_gaps:
            print("KNOWN-GAP " + cid + ": " + detail + " (recorded as uncovered; the requirement is not built yet)")
        else:
            print("FAIL " + cid + ": " + detail)
            failed += 1

    print("NATIVE SUMMARY %d checks, %d failed" % (len(results), failed))
    if out:
        try:
            doc = {}
            if os.path.exists(out):
                with open(out, encoding="utf-8") as f:
                    doc = json.load(f)
            if isinstance(doc, list):
                doc = {"results": doc}
            if not isinstance(doc, dict):
                doc = {}
            doc.setdefault("results", []).extend(results)
            with open(out, "w", encoding="utf-8") as f:
                json.dump(doc, f, ensure_ascii=False, indent=2)
        except Exception as e:  # noqa: BLE001
            print("could not write %s: %s" % (out, e))
            return 1
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
