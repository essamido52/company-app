"""بناء الصوت الأوفلاين: مصدر واحد، وإصدار مثبّت، وفشل لو الملف مش في الباندل أو الزيب.

العيب اللي حصل فعلاً: بناء whisper.cpp اتحط في build-native-windows.yml، واللي بيطلع
الزيب المنشور هو ci.yml بينادي src/scripts/build-native-windows.ps1، فالزيب طلع من
غير whisper-cli.exe. التست ده بيثبت إن البناء في السكربت الواحد، وإن الـworkflow بيناديه.
"""
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))

fails = []

ps1 = open(os.path.join(ROOT, "src", "scripts", "build-native-windows.ps1"), encoding="utf-8").read()
wf = open(os.path.join(ROOT, ".github", "workflows", "build-native-windows.yml"), encoding="utf-8").read()

for want in (
    'git clone --depth 1 --branch $whisperTag https://github.com/ggml-org/whisper.cpp',
    '$whisperTag = "v1.9.6"',
    '$whisperCommit = "96ec4d9823e9d0211944172da35f9f29134af990"',
    'if ($head -ne $whisperCommit)',
    '--target whisper-cli',
    'Join-Path $internal "whisper"',
    'whisper-cli.exe',
):
    if want not in ps1:
        fails.append("السكربت ناقص: %r" % want)

if "the bundle has no _internal" not in ps1:
    fails.append("مفيش فشل لما whisper-cli.exe يغيب من الباندل")
if "the zip has no whisper-cli.exe" not in ps1:
    fails.append("مفيش فشل لما whisper-cli.exe يغيب من الزيب")
if 'Write-Host "whisper.cpp: $whisperTag ($head)"' not in ps1:
    fails.append("مش بيطبع إصدار whisper.cpp والبصمة في اللوج")

if "src/scripts/build-native-windows.ps1" not in wf:
    fails.append("الـworkflow مش بينادي السكربت")
for dup in ("cmake", "git clone", "Compress-Archive", "PyInstaller @", "pyinstaller --"):
    if dup in wf:
        fails.append("الـworkflow فيه بناء مكرر: %r" % dup)

if fails:
    print("فشل:")
    for f in fails:
        print(" -", f)
    sys.exit(1)
print("ناجح: بناء whisper في السكربت الواحد، إصدار مثبّت، وفشل لو غاب من الباندل أو الزيب")
