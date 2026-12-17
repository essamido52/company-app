"""قياس زمن تفريغ الكلام على المعالج — نفس محرك البرنامج ونفس أعلامه.

بيتشغّل في جوب ويندوز لوحده (مش جزء من السويت السريع):
    python3 native/tests/slow/bench_whisper.py --models C:\\models\\ggml-base.bin ...

بيطبع جدول: الموديل | عدد الأنوية | الثواني | النص اللي رجع | مطابق للنص المعروف؟

الأعلام هي أعلام البرنامج بالحرف (`-l ar -nt -np`)، والملف هو نفس ملف الاختبار
(src/app/testdata/ar-001001.wav، «بسم الله الرحمن الرحيم»، 6 ثواني).
الموديلات لازم تكون موجودة قبل التشغيل؛ السكربت مابينزّلش حاجة.
"""
import argparse
import os
import re
import subprocess
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
NATIVE = os.path.dirname(os.path.dirname(HERE))
ROOT = os.path.dirname(NATIVE)
WAV = os.path.join(ROOT, "src", "app", "testdata", "ar-001001.wav")
WANT = "بسم الله الرحمن الرحيم"


def norm(s):
    s = s.replace("أ", "ا").replace("إ", "ا").replace("آ", "ا").replace("ى", "ي").replace("ة", "ه")
    s = re.sub(r"[\u064B-\u0652\u0640]", "", s)
    return " ".join(s.split())


def find_cli():
    for env in ("ZAYNOX_WHISPER", "COMPANYAPP_WHISPER"):
        p = os.environ.get(env, "").strip()
        if p and os.path.isfile(p):
            return p
    for name in ("whisper-cli.exe", "whisper-cli"):
        for d in (NATIVE, os.path.join(NATIVE, "whisper"), ROOT):
            p = os.path.join(d, name)
            if os.path.isfile(p):
                return p
        from shutil import which
        p = which(name)
        if p:
            return p
    return ""


def run_one(cli, model, wav, threads, timeout):
    args = [cli, "-m", model, "-f", wav, "-l", "ar", "-nt", "-np", "-t", str(threads)]
    t0 = time.time()
    try:
        r = subprocess.run(args, capture_output=True, timeout=timeout)
        secs = time.time() - t0
        out = (r.stdout or b"").decode("utf-8", "replace").strip()
        return secs, out, r.returncode
    except subprocess.TimeoutExpired:
        return time.time() - t0, "", -9


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--models", nargs="*", default=[], help="ملفات ggml-*.bin (أو من ZAYNOX_WHISPER_MODELS)")
    ap.add_argument("--threads", nargs="*", type=int, default=[1, 2, 4, 8])
    ap.add_argument("--timeout", type=float, default=300.0, help="مهلة كل تشغيل بالثواني")
    ap.add_argument("--wav", default=WAV)
    args = ap.parse_args()

    models = args.models or [m for m in os.environ.get("ZAYNOX_WHISPER_MODELS", "").split(os.pathsep) if m]
    cli = find_cli()
    if not cli:
        print("SKIP: مفيش whisper-cli (حدد ZAYNOX_WHISPER أو حطه في PATH).")
        return 0
    if not os.path.isfile(args.wav):
        print("SKIP: مفيش ملف الصوت %s" % args.wav)
        return 0
    if not models:
        print("SKIP: مفيش موديلات (--models أو ZAYNOX_WHISPER_MODELS).")
        return 0

    print("whisper-cli: %s" % cli)
    print("الصوت: %s" % args.wav)
    print("المطلوب في النص: %s" % WANT)
    print("")
    print("%-28s %7s %9s  %-6s %s" % ("الموديل", "أنوية", "ثواني", "مطابق", "النص"))
    for m in models:
        if not os.path.isfile(m):
            print("%-28s   (مش موجود: %s)" % (os.path.basename(m), m))
            continue
        for t in args.threads:
            secs, out, rc = run_one(cli, m, args.wav, t, args.timeout)
            ok = "أيوه" if norm(WANT) in norm(out) else ("مهلة" if rc == -9 else "لأ")
            print("%-28s %7d %9.1f  %-6s %s" % (os.path.basename(m), t, secs, ok, out[:60]))
            sys.stdout.flush()
    print("")
    print("ملاحظة: whisper بيعالج نافذة 30 ثانية ثابتة، فالتسجيل 6 ثواني و25 ثانية زمنهم واحد تقريبًا.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
