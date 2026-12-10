"""155: النسخة المطبوعة وقت البناء هي الحقيقة، مش ملف .zaynox-version.

لو الملف قديم أو ناقص، لازم النافذة تفضل تعرف نسختها، والمحرك القديم ما يعديش
الفحص ويتعرض على إنه بتاعنا.
"""
import os, sys
os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.dirname(HERE))
import zaynox_native as zn


def main():
    bad = []
    old = zn.BUILD_VERSION
    try:
        zn.BUILD_VERSION = "native-win-155"
        if zn.expected_version() != "native-win-155":
            bad.append(("نسخة البناء مش هي المتوقعة", zn.expected_version()))
        # ملف تثبيت قديم أو ناقص ما يغيّرش الحقيقة
        zn.install_version = lambda: "native-win-138"
        if zn.expected_version() != "native-win-155":
            bad.append(("ملف قديم غلب نسخة البناء", zn.expected_version()))
        if not zn.backend_is_stale(zn.expected_version(), "native-win-138"):
            bad.append("محرك 138 اعتبر حديث")
        if zn.backend_is_stale(zn.expected_version(), "native-win-155"):
            bad.append("محرك 155 اعتبر قديم")
        # من غير نسخة بناء (تشغيل من الشجرة) بنرجع لملف التثبيت زي الأول
        zn.BUILD_VERSION = ""
        if zn.expected_version() != "native-win-138":
            bad.append(("من غير نسخة بناء المفروض ملف التثبيت", zn.expected_version()))
    finally:
        zn.BUILD_VERSION = old
    if bad:
        print("FAIL:", bad)
        return 1
    print("OK: نسخة البناء بتغلب ملف التثبيت، والفحص بيرفض المحرك المختلف")
    return 0


if __name__ == "__main__":
    sys.exit(main())
