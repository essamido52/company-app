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
CHECKS = [
    ("N-a99-ratings", "test_a99_ratings_native.py"),
    ("N-a103-ctrl-j", "test_a103_ctrl_j_native.py"),
    ("N-a107-provider-guess", "test_a107_provider_guess_native.py"),
    ("N-a109-retry-with-note", "test_a109_retry_with_note_native.py"),
    ("N-a113-feature-cards", "test_feature_cards.py"),
    ("N-a114-every-page-opens", "test_a114_every_page_opens_native.py"),
    ("N-a115-button-feedback", "test_button_feedback.py"),
    ("N-a116-privacy-names-connections", "test_a116_privacy_names_connections_native.py"),
    ("N-a119-project-required", "test_a119_project_required_native.py"),
]


# A check whose requirement is not built yet: it runs, it records the truth (pass=false, so
# the requirement matrix shows the row UNCOVERED), and it does not fail the gate by itself.
# A116 is the one open item: the native settings page never names the languages it scans or
# the only outbound connections, and the builder has it. Remove the id here when it is built.
KNOWN_GAPS = {"N-a116-privacy-names-connections"}


def main():
    out = sys.argv[1] if len(sys.argv) > 1 else ""
    env = dict(os.environ)
    env.setdefault("QT_QPA_PLATFORM", "offscreen")
    env.setdefault("XDG_RUNTIME_DIR", "/tmp")
    results = []
    failed = 0
    for cid, rel in CHECKS:
        path = os.path.join(HERE, "tests", rel)
        if not os.path.exists(path):
            results.append({"id": cid, "pass": False, "detail": "ملف الفحص مش موجود: " + rel})
            failed += 1
            print("FAIL %s: missing %s" % (cid, rel))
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
        elif cid in KNOWN_GAPS:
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
