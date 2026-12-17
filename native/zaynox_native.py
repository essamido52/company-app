#!/usr/bin/env python3
"""Zaynox native shell (program 1, N1 redesign).

Fully native Qt/PySide6 window for the Zaynox company app. No browser, no
web engine. Talks to the existing Go backend over localhost HTTP, same
endpoints the frozen web UI uses. The web UI stays untouched.

Run:  python3 zaynox_native.py [--port 8787] [--backend /path/to/zaynox]
      [--shot out.png --theme 'نهار Day' --page home|chat --project NAME]   (dev screenshot)
"""
import json
import os
import re
import signal
import subprocess
import sys
import time
import tempfile
import threading
# ويندوز بيفتح stdout/stderr بـcp1252، وأول print فيه حرف عربي بيقتل العملية
# (UnicodeEncodeError). التحويل ده لازم يحصل قبل أي كتابة نصية.
for _s in (sys.stdout, sys.stderr):
    try:
        _s.reconfigure(encoding="utf-8", errors="replace")
    except Exception:
        pass
import urllib.parse
import urllib.request
import urllib.error

from PySide6.QtCore import QPoint, QRect, Qt, QTimer, QSize, QObject, Signal, QEvent, QPropertyAnimation, QEasingCurve
from PySide6.QtGui import (
    QFont, QFontMetrics, QFontDatabase, QIcon, QLinearGradient, QColor, QPainter,
    QPainterPath, QPixmap, QBrush, QPen, QKeySequence, QShortcut,
)
from PySide6.QtWidgets import (
    QAbstractButton, QApplication, QCheckBox, QComboBox, QFrame, QGridLayout, QHBoxLayout, QInputDialog, QLabel, QLineEdit,
    QMainWindow, QPushButton, QScrollArea, QStackedWidget, QTabWidget, QTextEdit, QVBoxLayout,
    QWidget, QAbstractItemView, QProgressBar, QSizePolicy, QMessageBox, QDialogButtonBox, QDialog,
    QListWidget, QListWidgetItem, QSpinBox, QGraphicsOpacityEffect, QPlainTextEdit,
)

try:  # 155: نسخة البرنامج اللي الحزمة اتبنت بيها، بتتكتب وقت البناء
    from zaynox_buildver import VERSION as BUILD_VERSION
except Exception:
    BUILD_VERSION = ""

try:  # 144: QtMultimedia هو اللي بيخلي النافذة الأصلية تسمع. لازم يبقى في الباندل.
    from PySide6.QtMultimedia import QAudioSource, QAudioFormat, QMediaDevices, QMediaPlayer, QAudioOutput
    HAVE_AUDIO = True
except Exception:  # باندل قديم أو ناقص: نقول الحقيقة بدل ما الزرار يبان شغال
    QAudioSource = QAudioFormat = QMediaDevices = None
    QMediaPlayer = QAudioOutput = None
    HAVE_AUDIO = False


# السطر الواحد اللي المايك بيقوله لما مفيش مفتاح ولا موديل أوفلاين: مش رسالة خطأ
# تقنية، ولا تسجيل بيرجع فاضي من غير سبب.
SPEECH_NO_KEY_HINT = "الصوت محتاج مفتاح Groq أو موديل أوفلاين — الاتنين من صفحة الموديلات."


def _wav_bytes(pcm, rate, channels):
    """يلف PCM خام في هيدر WAV عشان الـengine يقدر يقراه."""
    import struct
    n = len(pcm)
    return (b"RIFF" + struct.pack("<I", 36 + n) + b"WAVEfmt " +
            struct.pack("<IHHIIHH", 16, 1, channels, rate, rate * channels * 2, channels * 2, 16) +
            b"data" + struct.pack("<I", n) + pcm)


PORT = "8787"
BASE = "http://127.0.0.1:" + PORT

# ---------------------------------------------------------------- palette ---
# Hand-tuned, three calm palettes. Warm neutrals, one restrained blue accent,
# high text/background contrast in every theme (WCAG-conscious choices).

THEMES = {
    "نهار Day": dict(
        window="#F5F3EE", sidebar="#FDFCFA", sidebarBorder="#E7E3D9",
        card="#FFFFFF", cardBorder="#E7E3D9",
        text="#202634", muted="#828A96", faint="#C9CDD6",
        accent="#2563EB", accentHi="#4C8DF6", accentSoft="#E7EEFD",
        onAccent="#FFFFFF",
        userBubble0="#2E6BE6", userBubble1="#4C8DF6", userText="#FFFFFF",
        botBubble="#FFFFFF", botBorder="#E7E3D9", botText="#202634",
        ok="#15803D", okSoft="#E3F3E9", warn="#B45309", warnSoft="#FBF0DD",
        err="#C23934", errSoft="#FBE7E5",
        inputBg="#F6F4EE", inputBorder="#C9C4B8",
        chipBg="#F0EDE4", shadow="#00000000",
    ),
    "ليل Night": dict(
        window="#14161B", sidebar="#1A1D24", sidebarBorder="#2A2E38",
        card="#1F232C", cardBorder="#2E333E",
        text="#ECEDF2", muted="#9BA1AD", faint="#4A4F5B",
        accent="#5B8EF4", accentHi="#7FA8F7", accentSoft="#26324A",
        onAccent="#0E1526",
        userBubble0="#3B7BF2", userBubble1="#5E9BF6", userText="#FFFFFF",
        botBubble="#262B35", botBorder="#363D49", botText="#ECEDF2",
        ok="#3ED37A", okSoft="#1E3328", warn="#E8B33E", warnSoft="#3A3018",
        err="#E25D5D", errSoft="#3B2424",
        inputBg="#1A1D24", inputBorder="#343A46",
        chipBg="#262B35", shadow="#00000000",
    ),
    "تباين عالي HC": dict(
        window="#000000", sidebar="#000000", sidebarBorder="#FFD400",
        card="#000000", cardBorder="#FFD400",
        text="#FFFFFF", muted="#FFE97A", faint="#9C9C9C",
        accent="#FFD400", accentHi="#FFE97A", accentSoft="#332A00",
        onAccent="#000000",
        userBubble0="#FFD400", userBubble1="#FFE97A", userText="#000000",
        botBubble="#000000", botBorder="#FFFFFF", botText="#FFFFFF",
        ok="#00E676", okSoft="#062A16", warn="#FFD400", warnSoft="#332A00",
        err="#FF5252", errSoft="#330B0B",
        inputBg="#000000", inputBorder="#FFFFFF",
        chipBg="#141400", shadow="#00000000",
    ),
}

FONT = "Noto Sans Arabic UI"


def _pad(w, l=30, t=0, r=30, b=0):
    """يحط الودجت جوه صندوق بحشو، فيفضل المحتوى في مكانه وشريط التمرير يطلع على حرف النافذة."""
    box = QWidget()
    v = QVBoxLayout(box)
    v.setContentsMargins(l, t, r, b)
    v.setSpacing(0)
    v.addWidget(w)
    return box


def _load_app_font():
    """Load the bundled Noto Sans Arabic so Arabic renders with correct metrics
    on every Windows machine (system fonts clip Arabic descenders at some DPIs).
    Falls back to system fonts when the file is missing. Returns the family name."""
    global FONT
    base = os.path.dirname(sys.executable) if getattr(sys, "frozen", False) else os.path.dirname(os.path.abspath(__file__))
    cands = [os.path.join(base, "fonts", "NotoSansArabicUI-Regular.ttf"),
             os.path.join(base, "_internal", "fonts", "NotoSansArabicUI-Regular.ttf"),
             os.path.join(base, "native", "fonts", "NotoSansArabicUI-Regular.ttf")]
    bold = [c.replace("Regular", "Bold") for c in cands]
    try:
        for c in cands + bold:
            if os.path.exists(c):
                fid = QFontDatabase.addApplicationFont(c)
                if fid >= 0 and c.endswith("Regular.ttf"):
                    fams = QFontDatabase.applicationFontFamilies(fid)
                    if fams:
                        FONT = fams[0]
    except Exception:
        pass
    return FONT


def _chevron(p):
    pm = QPixmap(24, 24)
    pm.fill(Qt.transparent)
    qp = QPainter(pm)
    qp.setRenderHint(QPainter.Antialiasing)
    qp.setPen(Qt.NoPen)
    qp.setBrush(QColor(p['muted']))
    path = QPainterPath()
    path.moveTo(5, 9)
    path.lineTo(19, 9)
    path.lineTo(12, 17)
    path.closeSubpath()
    qp.drawPath(path)
    qp.end()
    # 153: المسار الثابت /tmp/zaynox-chev.png على ويندوز معناه C:\tmp ومش موجود
    # على جهاز نضيف، فالسهم كان يختفي في كل القوايم. مجلد النظام المؤقت دايمًا موجود.
    out = os.path.join(tempfile.gettempdir(), "zaynox-chev.png")
    try:
        ok = bool(pm.save(out))
    except Exception:
        ok = False
    return out if ok else ""


def qss(p):
    p = dict(p)
    p['chev'] = _chevron(p)
    p['chevRule'] = ("QComboBox::down-arrow { image: url(%s); width: 12px; height: 12px; }"
                     % p['chev']) if p['chev'] else ""
    return f"""
    * {{ font-family: "{FONT}", "Segoe UI", "Noto Sans"; }}
    QWidget {{ background: {p['window']}; color: {p['text']}; font-size: 14px; }}
    QLabel {{ background: transparent; }}
    QMainWindow, QStackedWidget {{ background: {p['window']}; }}

    #sidebar {{ background: {p['sidebar']}; border-left: 1px solid {p['sidebarBorder']}; }}
    #appName {{ font-size: 21px; font-weight: 700; color: {p['text']}; padding: 4px 0px 8px; }}
    #appSub {{ font-size: 15.5px; font-weight: 600; letter-spacing: 1.5px; color: {p['muted']}; padding-bottom: 4px; }}
    /* صفوف القايمة بتتميز بالخاصية navRole، مش بالـobjectName: الـobjectName بقى
       nav-<slug> للقراءة الآلية، والـQSS مش بيتعلق بيه فكان بيرجع الإطار الافتراضي */
    QPushButton[navRole="page-tab"] {{
        text-align: right; padding: 7px 12px; border: none; border-radius: 10px;
        min-height: 22px;
        color: {p['muted']}; font-size: 14px; font-weight: 600; background: transparent;
    }}
    QPushButton[navRole="page-tab"]:hover {{ background: {p['chipBg']}; color: {p['text']}; }}
    QPushButton[navRole="page-tab"]:checked {{ background: {p['accentSoft']}; color: {p['accent']}; font-weight: 700; }}
    #navGroup {{
        text-align: right; padding: 6px 12px; border: none; border-radius: 8px;
        color: {p['muted']}; font-size: 12.5px; font-weight: 700; background: transparent;
    }}
    #navGroup:hover {{ background: {p['chipBg']}; color: {p['text']}; }}
    #navGroup:checked {{ color: {p['accent']}; }}
    #sideCaption {{ color: {p['muted']}; font-size: 12.5px; padding: 4px 6px; }}

    QScrollBar:vertical {{ width: 14px; background: transparent; margin: 0; border: none; }}
    QScrollBar::handle:vertical {{ background: {p['cardBorder']}; border-radius: 7px; min-height: 36px; }}
    QScrollBar::handle:vertical:hover {{ background: {p['muted']}; }}
    QScrollBar::add-line:vertical, QScrollBar::sub-line:vertical {{ height: 0; width: 0; border: none; background: none; }}
    QScrollBar::add-page:vertical, QScrollBar::sub-page:vertical {{ background: transparent; }}
    QScrollBar:horizontal {{ height: 14px; background: transparent; margin: 0; border: none; }}
    QScrollBar::handle:horizontal {{ background: {p['cardBorder']}; border-radius: 7px; min-width: 36px; }}
    QScrollBar::add-line:horizontal, QScrollBar::sub-line:horizontal {{ height: 0; width: 0; border: none; background: none; }}
    QScrollBar::add-page:horizontal, QScrollBar::sub-page:horizontal {{ background: transparent; }}
    #pageTitle {{ font-size: 22px; font-weight: 700; color: {p['text']}; }}
    #pageSub {{ font-size: 13px; color: {p['muted']}; }}
    QTabWidget::pane {{ border: none; background: transparent; }}
    QTabBar::tab {{ background: transparent; color: {p['muted']}; padding: 8px 18px; font-size: 13.5px;
        border: none; border-bottom: 2px solid transparent; }}
    QTabBar::tab:selected {{ color: {p['text']}; font-weight: 700; border-bottom: 2px solid {p['accent']}; }}
    QTabBar::tab:hover {{ color: {p['text']}; }}
    #emptyCard {{ background: {p['chipBg']}; border: 1px solid {p['cardBorder']}; border-radius: 14px; }}
    #rowBtn {{ background: transparent; border: 1px solid {p['cardBorder']}; border-radius: 8px;
        padding: 4px 6px; font-size: 12.5px; color: {p['muted']}; }}
    #rowBtn:hover {{ color: {p['text']}; border-color: {p['inputBorder']}; }}
    #statCard {{ background: {p['chipBg']}; border: 1px solid {p['cardBorder']}; border-radius: 12px; }}
    #section {{ font-size: 15px; font-weight: 700; color: {p['text']}; }}
    #sectionSub {{ font-size: 12px; color: {p['muted']}; }}

    #card {{ background: {p['card']}; border: 1px solid {p['cardBorder']}; border-radius: 14px; }}
    #chip {{ background: {p['chipBg']}; border: 1px solid {p['cardBorder']}; border-radius: 12px; }}
    #chipVal {{ font-size: 16px; font-weight: 700; color: {p['text']}; }}
    #chipLbl {{ font-size: 11.5px; color: {p['muted']}; }}

    #pill {{ border-radius: 13px; padding: 4px 12px; font-size: 12px; font-weight: 700; }}
    #pillOk {{ background: {p['okSoft']}; color: {p['ok']}; border-radius: 13px; padding: 4px 12px; }}
    #pillWarn {{ background: {p['warnSoft']}; color: {p['warn']}; border-radius: 13px; padding: 4px 12px; }}
    #pillErr {{ background: {p['errSoft']}; color: {p['err']}; border-radius: 13px; padding: 4px 12px; }}

    #projName {{ font-size: 15.5px; font-weight: 700; color: {p['text']}; }}
    #projMeta {{ font-size: 12px; color: {p['muted']}; }}
    QProgressBar {{
        background: {p['chipBg']}; border: none; border-radius: 6px;
        height: 16px; text-align: center; font-size: 10.5px; color: {p['muted']};
    }}
    QProgressBar::chunk {{
        border-radius: 6px;
        background: qlineargradient(x1:0,y1:0,x2:1,y2:0, stop:0 {p['accent']}, stop:1 {p['accentHi']});
    }}

    #bubbleUser {{
        background: qlineargradient(x1:0,y1:0,x2:1,y2:1, stop:0 {p['userBubble0']}, stop:1 {p['userBubble1']});
        color: {p['userText']}; border-radius: 16px; padding: 10px 14px; font-size: 14px;
    }}
    #bubbleBot {{
        background: {p['botBubble']}; border: 1px solid {p['botBorder']};
        color: {p['botText']}; border-radius: 16px; padding: 10px 14px; font-size: 14px;
    }}
    #bubbleMeta {{ color: {p['muted']}; font-size: 11px; padding: 0 6px; }}

    #composer {{ background: {p['card']}; border: 1px solid {p['cardBorder']}; border-radius: 18px; }}
    #composerInput {{
        background: transparent; border: none; padding: 10px 14px; font-size: 14.5px; color: {p['text']};
    }}
    /* 12: مكان واحد ثابت للأخطاء والحالة تحت خانة الكتابة، مابيتشالش بالكتابة ولا بالـrefresh */
    #composerStatus {{
        padding: 6px 10px; border-radius: 8px; font-size: 12.5px; color: {p['text']};
        background: {p['card']}; border: 1px solid {p['cardBorder']};
    }}
    #composerStatus[kind="error"] {{ border-color: #b3261e; color: #ffb4ab; }}
    #composerStatus[kind="info"] {{ border-color: #2e7d32; color: #a5d6a7; }}
    #sendBtn {{
        background: qlineargradient(x1:0,y1:0,x2:1,y2:1, stop:0 {p['accent']}, stop:1 {p['accentHi']});
        color: {p['onAccent']}; border: none; border-radius: 18px;
        font-size: 14px; font-weight: 700; padding: 0 18px; min-height: 36px; max-height: 36px;
    }}
    #sendBtn:hover {{ background: {p['accentHi']}; }}

    #primaryBtn {{
        background: qlineargradient(x1:0,y1:0,x2:1,y2:1, stop:0 {p['accent']}, stop:1 {p['accentHi']});
        color: {p['onAccent']}; border: none; border-radius: 10px;
        padding: 10px 20px; font-size: 14px; font-weight: 700;
    }}
    #ghostBtn {{
        background: transparent; border: 1px solid {p['cardBorder']}; border-radius: 10px;
        padding: 9px 16px; font-size: 13px; color: {p['text']};
    }}
    /* z263: زرار مقفول لازم يبان مقفول. قبل كده #primaryBtn و#ghostBtn كانوا
       بيرسموا بنفس الشكل في الحالتين، فالزرار اللي مش شغال كان بيبان زي الشغال. */
    #primaryBtn:disabled, #ghostBtn:disabled {{
        background: {p['chipBg']}; color: {p['muted']};
        border: 1px solid {p['cardBorder']};
    }}
    QComboBox {{
        background: {p['inputBg']}; border: 1px solid {p['inputBorder']}; border-radius: 12px;
        padding: 8px 30px 8px 10px; font-size: 13.5px; color: {p['text']}; min-height: 24px;
    }}
    QComboBox:hover {{ border: 1px solid {p['accent']}; }}
    QComboBox::drop-down {{ border: none; width: 32px; }}
    {p['chevRule']}
    QComboBox QAbstractItemView {{
        background: {p['card']}; border: 1px solid {p['cardBorder']}; border-radius: 10px;
        selection-background-color: {p['accentSoft']}; selection-color: {p['accent']};
        color: {p['text']}; padding: 4px; outline: none;
    }}
    QComboBox QAbstractItemView::item {{ min-height: 30px; padding: 4px 10px; border-radius: 8px; }}
    #emptyTitle {{ font-size: 15px; font-weight: 600; color: {p['text']}; }}
    #emptySub {{ font-size: 12.5px; color: {p['faint']}; }}
    #cardTitle {{ font-size: 15px; font-weight: 700; color: {p['text']}; }}
    #bigStat {{ font-size: 24px; font-weight: 700; color: {p['text']}; }}
    #tableHead {{ font-size: 12px; font-weight: 700; color: {p['faint']}; }}
    #cellMono {{ font-size: 13px; color: {p['text']}; font-family: "JetBrains Mono", "Noto Sans Mono", monospace; }}
    #cellText {{ font-size: 13px; color: {p['text']}; }}
    #okText {{ font-size: 13px; font-weight: 700; color: {p['ok']}; }}
    #errText {{ font-size: 13px; color: {p['err']}; }}
    #sep {{ background: {p['cardBorder']}; }}
    QScrollArea {{ border: none; background: transparent; }}
    #navCol {{ background: transparent; }}
    #specInner {{ background: transparent; }}
    QLineEdit {{
        background: {p['inputBg']}; border: 1px solid {p['inputBorder']}; border-radius: 10px;
        padding: 9px 12px; font-size: 14px; color: {p['text']};
    }}
    QPushButton:focus {{ border: 2px solid {p['accent']}; }}
    QComboBox:focus {{ border: 2px solid {p['accent']}; }}
    QCheckBox:focus {{ color: {p['accent']}; }}
    QLineEdit:focus {{ border: 1px solid {p['accent']}; }}
    QTextEdit {{
        background: {p['inputBg']}; border: 1px solid {p['inputBorder']}; border-radius: 10px;
        padding: 8px 10px; font-size: 14px; color: {p['text']};
    }}
    QTextEdit:focus {{ border: 1px solid {p['accent']}; }}
    QCheckBox {{ color: {p['text']}; font-size: 13.5px; spacing: 6px; background: transparent; }}
    QCheckBox::indicator {{ width: 18px; height: 18px; border-radius: 5px; border: 1px solid {p['inputBorder']}; background: {p['inputBg']}; }}
    QCheckBox::indicator:checked {{ background: {p['accent']}; border: 1px solid {p['accent']}; }}
    QScrollBar:vertical {{ background: {p['sidebarBorder']}; width: 12px; margin: 0px; }}
    QScrollBar::handle:vertical {{ background: {p['muted']}; border-radius: 6px; min-height: 30px; }}
    QScrollBar::add-line:vertical, QScrollBar::sub-line:vertical {{ height: 12px; background: {p['faint']}; }}
    QScrollBar::up-arrow:vertical, QScrollBar::down-arrow:vertical {{ width: 8px; height: 8px; }}
    """


# ------------------------------------------------------------------- api ---
def _log_path():
    base = os.path.dirname(sys.executable) if getattr(sys, "frozen", False) else os.path.dirname(os.path.abspath(__file__))
    p = os.path.join(base, "zaynox-native.log")
    try:
        with open(p, "a", encoding="utf-8"):
            pass
        return p
    except OSError:
        return os.path.join(tempfile.gettempdir(), "zaynox-native.log")


LOGPATH = _log_path()
DEFAULT_REPO = "essamido52/company-app"  # fallback when the engine has no saved source yet

EVERY_CHOICES = (5, 15, 30, 60)
DEFAULT_EVERY = 5


_PATH_RE = re.compile(r"((?:[A-Za-z]:\\|/)[^\s\"'<>|]*)")


def _install_done_line(name, message):
    """سطر نتيجة التثبيت: «اتثبت <الاسم> — <المسار>» لو الخرج فيه مسار حقيقي،
    وإلا «اتثبت <الاسم>» بس. مفيش «في» زيادة، ومفيش مسار من سطر تاني."""
    text = str(message or "")
    path = ""
    for line in reversed([l.strip() for l in text.splitlines() if l.strip()]):
        m = _PATH_RE.search(line)
        if m:
            path = m.group(1).replace("\\\\", "\\")
            while "//" in path:
                path = path.replace("//", "/")
            while path and path[-1] in ("/", "\\", ".", "،", ","):
                path = path[:-1]
            break
    base = "اتثبت %s" % name
    return base + ((" — " + path[:200]) if path else "")


def _every_minutes(raw):
    """The cadence to show and to save. A zero (unset, cleared, or an old state file) is
    not an interval: it used to reach the label as "بيفحص كل 0 دقايق". Anything that is
    not one of the offered values is the default, and the default is never 0."""
    try:
        n = int(str(raw).strip())
    except (TypeError, ValueError):
        return DEFAULT_EVERY
    return n if n in EVERY_CHOICES else DEFAULT_EVERY


def win_toast(title, msg):
    # Windows toast via PowerShell; best effort, silent on any failure (non-Windows or missing APIs)
    if not sys.platform.startswith("win"):
        return
    try:
        ps = ("[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null;"
              "$x = New-Object Windows.UI.Notifications.ToastNotificationManager;"
              "$t = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02);"
              "$n = $t.GetElementsByTagName('text'); $n.Item(0).AppendChild($t.CreateTextNode('" + title.replace("'", "''") + "')) | Out-Null;"
              "$n.Item(1).AppendChild($t.CreateTextNode('" + msg.replace("'", "''") + "')) | Out-Null;"
              "$toast = [Windows.UI.Notifications.ToastNotification]::new($t);"
              "$x.CreateToastNotifier('Zaynox').Show($toast)")
        import subprocess, base64
        # -EncodedCommand carries the Arabic as UTF-16 base64: a plain -Command line goes
        # through the Windows locale codec and mangles it
        enc = base64.b64encode(ps.encode("utf-16-le")).decode("ascii")
        popen_hidden(["powershell", "-NoProfile", "-WindowStyle", "Hidden", "-EncodedCommand", enc])
    except Exception:
        pass

# 163: مفيش نافذة كونسول على ويندوز. أي عملية بتتشغل من البرنامج بتمر من هنا:
# CREATE_NO_WINDOW على ويندوز، وSW_HIDE في startupinfo كخط تاني. نافذة سودة بتطلع
# في وش المستخدم معناها عنده إن البرنامج بيهنج، حتى لو العملية سليمة.
CREATE_NO_WINDOW = 0x08000000


def _hidden_kwargs(extra=None):
    kw = dict(extra or {})
    if os.name == "nt":
        kw["creationflags"] = int(kw.get("creationflags") or 0) | CREATE_NO_WINDOW
        try:
            si = subprocess.STARTUPINFO()
            si.dwFlags |= subprocess.STARTF_USESHOWWINDOW
            si.wShowWindow = 0  # SW_HIDE
            kw["startupinfo"] = si
        except Exception:
            pass
    return kw


def popen_hidden(args, **kw):
    """subprocess.Popen من غير نافذة كونسول."""
    return subprocess.Popen(args, **_hidden_kwargs(kw))


def run_hidden(args, **kw):
    """subprocess.run من غير نافذة كونسول."""
    return subprocess.run(args, **_hidden_kwargs(kw))


# 171: إيه اللي خيط الواجهة بيعمله دلوقتي — بيتكتب في سطر التجميد عشان نعرف مين مسك الخيط.
CURRENT_STEP = ""


def logline(msg):
    try:
        with open(LOGPATH, "a", encoding="utf-8") as f:
            f.write(time.strftime("%Y-%m-%d %H:%M:%S") + " " + msg + "\n")
    except OSError:
        pass


# آخر فشل في أي نداء للسيرفر: كود الحالة ورسالة السيرفر زي ما هي.
# قبل كده api() كانت بتمسك URLError (وده أبو HTTPError) وترجع None، فكل رسالة
# خطأ مكتوبة في الباك-إند كانت بتضيع والمستخدم يشوف «مفيش رد من البرنامج».
LAST_ERROR = {"status": 0, "text": "", "path": "", "body": "", "network": False}
API_ERROR_HANDLER = None
# وقت الإقلاع: المحرك لسه بيقوم، فنداء الواجهة نفسه مش خطأ يستحق يظهر للمستخدم.
# النداء بيتسجل في اللوج وبيتأجل، والخطأ يظهر بس لو المحرك فشل فعلًا.
BOOT_PHASE = False


def set_boot_phase(on):
    global BOOT_PHASE
    BOOT_PHASE = bool(on)


def boot_phase():
    return bool(BOOT_PHASE)
QUIET_PATHS = ("/api/version",)
_SHOWN = {"key": None, "at": 0.0}
ACTION_NAMES = {
    "/api/rules/set": "حفظ القواعد",
    "/api/plan/generate": "توليد الخطة",
    "/api/chat/send": "إرسال الرسالة",
    "/api/projects/create": "إنشاء المشروع",
    "/api/speech/transcribe": "تحويل الكلام لنص",
    "/api/github/export": "التصدير على GitHub",
}


def api_action(path):
    p = (path or "").split("?")[0]
    return ACTION_NAMES.get(p, "الطلب")


def server_error_text(raw):
    """رسالة السيرفر من الرد: {"error":{"message": ...}} أو نص خام."""
    raw = raw or ""
    try:
        d = json.loads(raw)
    except ValueError:
        return lat_digits(raw.strip()[:400])
    if isinstance(d, dict):
        err = d.get("error")
        if isinstance(err, dict):
            return str(err.get("message") or err.get("type") or "").strip()[:400]
        if isinstance(err, str):
            return err.strip()[:400]
        for k in ("message", "note", "detail"):
            if d.get(k):
                return str(d.get(k)).strip()[:400]
    return raw.strip()[:400]


def chat_fail_text(path="/api/chat/send"):
    """سبب فشل الشات بنفس مسار api_fail_text: السبب من السيرفر والخطوة الجاية.

    153: الشات كان المكان الوحيد اللي بيقول «مفيش رد من السيرفر» وخلاص، مع إن
    المواصفات والخطة بيستخدموا api_fail_text من الأول.
    """
    try:
        why = api_fail_text(path)
    except Exception:
        why = ""
    return why or "مفيش رد من السيرفر — جرّب تاني."


def engine_fail_text(res):
    """سبب فشل المحرك بلغة المستخدم، مع مسار السجل، ومن غير نص نظام أو رقم بورت.

    153: الشاشة كانت بتقول «افتح صفحة الأخطاء والدروس وابعت آخر سطر منها»،
    والصفحة دي بتيجي من المحرك نفسه، فوهو واقف بتبقى فاضية. والسبب الحقيقي
    (ملف المحرك مش موجود، أو خرج بكود خطأ) كان بيفضل في اللوج بس.
    """
    err = str((res or {}).get("error") or "").strip()
    low = err.lower()
    code = ""
    m = re.search(r"\b(?:exit|code)[^0-9]{0,8}(\d{1,3})\b", low)
    if m:
        code = m.group(1)
    if "not found" in low or "no such file" in low:
        why = "ملف المحرك (zaynox) مش موجود جوه مجلد البرنامج"
    elif code:
        why = "المحرك خرج من غير ما يشتغل (كود " + code + ")"
    elif "refused" in low or "no connection" in low:
        why = "المحرك ردّ بالرفض على أول اتصال"
    elif "timeout" in low or "timed out" in low:
        why = "المحرك اتأخر في الرد"
    else:
        # نص النظام الإنجليزي مايوصلش للشاشة: السبب بيتحوّل لجملة عربي واحدة
        why = "المحرك مقدرش يشتغل"
    # 213: مفيش كلام تقني على الشاشة: جملة واحدة عادية، والسبب الحقيقي
    # بيفضل في السجل. المحاولة التلقائية شغالة في الخلفية.
    _ = why
    return ("البرنامج مش قادر يبدأ دلوقتي. بنحاول تاني لوحدنا كل ١٠ ثواني — مش محتاج تعمل حاجة.\nالسجل: " + os.path.abspath(LOGPATH))


def _fit_btn_text(btn, pad=56):
    """عرض الزرار من نصه هو، على أي خط وأي عرض: مفيش نص جوه زرار يتقطع (157)."""
    try:
        btn.ensurePolished()  # الستايل بيتطبق هنا، فالخط المقاس هو الخط اللي هيتعرض
        txt = btn.text() or ""
        w = QFontMetrics(btn.font()).horizontalAdvance(txt) + pad
        btn.setMinimumWidth(max(w, 60))
        btn.setSizePolicy(QSizePolicy.Minimum, btn.sizePolicy().verticalPolicy())
    except Exception:
        pass
    return btn


def next_step_for(status, server_text=""):
    # 156: لو السيرفر قال الخطوة الجاية بنفسه، مفيش خطوة تانية تتحط جنبها — كانت
    # بتطلع سطرين متضاربين («افتح صفحة الموديلات» + «استنى ثانيتين»).
    if "الخطوة الجاية" in (server_text or ""):
        return ""
    # 400 جاي من سبب مكتوب بالفعل (باسورد قصير، اسم مش سليم، مسار غلط). خطوة عامة
    # زي «راجع المدخلات» بتتناقض مع السبب، فلو السبب موجود مفيش خطوة نضيفها.
    if status == 400:
        return "" if (server_text or "").strip() else "راجع المدخلات اللي اتبعتت (الاسم أو المسار) وعدّلها."
    return {
        401: "المفتاح أو التوكن مرفوض. افتح صفحة الموديلات وجرّب المفتاح تاني.",
        403: "الحساب مش مسموح له بالعملية دي. راجع صلاحيات الحساب في صفحة الموديلات.",
        404: "الحاجة المطلوبة مش موجودة. اضغط تحديث عشان القايمة تتظبط.",
        409: "الحاجة موجودة بالفعل. اختار اسم أو عنصر تاني.",
        429: "وصلت لحد الاستخدام. استنى شوية أو غيّر المزود من صفحة الموديلات.",
        500: "مشكلة جوه السيرفر. جرّب تاني، ولو فضلت ابعت آخر سطر من السجل.",
        502: "المزود مردّش. جرّب مزود تاني من صفحة الموديلات.",
        503: "السيرفر مش جاهز للطلب ده دلوقتي. استنى ثانيتين وابعت تاني.",
        504: "المزود اتأخر أكتر من الوقت المسموح. جرّب موديل أخف.",
        # 156: خبر بمسار مطلق، مش شرط ولا مسار يدوّر عليه المستخدم
    }.get(status, "السجل مكتوب في: " + os.path.abspath(LOGPATH))


def api_fail_text(path=None, status=None, server_text=None, next_step=None):
    """رسالة واحدة كاملة: إيه اللي فشل، السبب من السيرفر، والخطوة الجاية."""
    path = LAST_ERROR["path"] if path is None else path
    status = LAST_ERROR["status"] if status is None else status
    server_text = LAST_ERROR["text"] if server_text is None else server_text
    if status:
        # 4: مسار الـendpoint ورقم الـHTTP مش للمستخدم؛ السبب والخطوة بس
        reason = "السبب من السيرفر: %s" % (server_text or "من غير نص")
    else:
        # نص النظام ورقم البورت تقنيين: مكانهم اللوج (api() بيكتبهم هناك)،
        # والمستخدم بياخد جملة واحدة مفهومة بدل نص الخطأ الإنجليزي ورقم البورت
        reason = "البرنامج مش قادر يوصل للمحرك دلوقتي"
    step = next_step if next_step is not None else next_step_for(status, server_text)
    if not step:
        return "فشل: %s — %s" % (api_action(path), reason)
    return "فشل: %s — %s — الخطوة الجاية: %s" % (api_action(path), reason, step)


def fail_text(r, path=None, action="الحفظ"):
    """جملة فشل فيها السبب دايماً. مفيش نقطتين ورا بعض ومفيش سبب فاضي.

    r ممكن تكون None (api رجعت None لما السيرفر يرفض) أو dict فيه error.
    """
    if r is None:
        return api_fail_text(path)
    why = ""
    if isinstance(r, dict):
        err = r.get("error") or r.get("message") or ""
        if isinstance(err, dict):
            err = err.get("message") or json.dumps(err, ensure_ascii=False)
        why = str(err).strip()
    if not why:
        why = (LAST_ERROR.get("text") or "").strip() or "السيرفر مردّش بسبب واضح"
    # 35: لو السيرفر قال الخطوة الجاية بنفسه، مانكررهاش بخطوة عامة.
    if "الخطوة الجاية" in why:
        return "%s فشل: %s" % (action, why[:400])
    step = next_step_for(LAST_ERROR.get("status"), why)
    if not step:
        return "%s فشل: %s" % (action, why[:200])
    return "%s فشل: %s — الخطوة الجاية: %s" % (action, why[:200], step)


def _report_api_error(path):
    p = (path or "").split("?")[0]
    if API_ERROR_HANDLER is None or p in QUIET_PATHS:
        return
    key = (p, LAST_ERROR["status"], LAST_ERROR["text"])
    now = time.time()
    if _SHOWN["key"] == key and now - _SHOWN["at"] < 10:  # نفس الفشل مش بيتكرر كل ثانية
        return
    _SHOWN["key"] = key
    _SHOWN["at"] = now
    try:
        API_ERROR_HANDLER(api_fail_text(path))
    except Exception:
        pass


# 64: الإيموجي محتاج خط فيه رموزه. من غير سلسلة بديلة، الرمز بيطلع مربع فاضي
# على أي جهاز مش فيه خط إيموجي (زي جهاز الاختبار ده).
EMOJI_FAMILIES = ["Segoe UI", "Segoe UI Emoji", "Noto Color Emoji", "Apple Color Emoji", "Tahoma", "DejaVu Sans"]


def emoji_safe(widget):
    try:
        f = widget.font()
        f.setFamilies(EMOJI_FAMILIES)
        widget.setFont(f)
    except Exception:
        pass
    return widget


# D18: المستخدم بيشوف اسم المزود، مش الـid الداخلي
PROVIDER_AR = {
    "openrouter": "OpenRouter", "nvidia": "NVIDIA", "google": "Google", "cloudflare": "Cloudflare",
    "openai": "OpenAI", "anthropic": "Anthropic", "groq": "Groq", "mistral": "Mistral",
    "deepseek": "DeepSeek", "together": "Together", "fireworks": "Fireworks", "opencode": "OpenCode",
    "ollama": "Ollama", "xai": "xAI", "cerebras": "Cerebras", "sambanova": "SambaNova",
}


def split_check(cb, head, rest, lay):
    """مربع اختيار بنص قصير وسطر شرح ملفوف تحته.

    نص الـQCheckBox مش بيلف، فالنص الطويل كان بيوسّع صفحة الإعدادات كلها
    (613px مقابل 540 متاحة عند 900×620) ويطلع الأزرار بره الشمال. هنا الشرح
    بيروح لـQLabel بيلف، والمربع نفسه بيفضل صغير.
    """
    cb.setText(head)
    note = QLabel(rest)
    note.setObjectName("projMeta")
    note.setWordWrap(True)
    note.setMinimumWidth(1)
    note.setContentsMargins(26, 0, 0, 0)
    lay.addWidget(cb)
    lay.addWidget(note)
    return note


def provider_name(pid):
    """اسم المزود اللي المستخدم يشوفه، ولو مش معروف بنكتبه بحرف كبير من غير ما نخترع اسماً."""
    p = str(pid or "").strip()
    if not p:
        return ""
    return PROVIDER_AR.get(p.lower(), p[:1].upper() + p[1:])


def safe_url(u):
    """العربي في اسم المشروع بيدخل جوه الاستعلام، ولازم يتحوّل لـ%hex قبل الطلب.

    من غير كده urllib بيرمي UnicodeEncodeError وكل نداء على مشروع باسم عربي يفشل.
    """
    try:
        return urllib.parse.quote(u, safe=":/?&=#%[]@!$'()*+,;~")
    except Exception:
        return u


def project_name_error(name):
    """سبب رفض اسم المشروع بالعربي، أو نص فاضي لو الاسم ينفع.

    المسموح: عربي وإنجليزي وأرقام و- و_ والمسافة والنقطة في النص.
    المرفوض: اللي بيكسر اسم فولدر، والأسماء المحجوزة على ويندوز، والنقطة أو
    المسافة في الآخر، والاسم الفاضي.
    """
    name = (name or "").strip()
    if not name:
        return "اكتب اسم للمشروع الأول."
    if len(name) > 64:
        return "الاسم طويل: 64 حرف كتير على ويندوز. قصّره شوية."
    bad = sorted(set(c for c in name if c in '/\\:*?"<>|' or ord(c) < 32))
    if bad:
        return ("الاسم «" + name[:24] + "» فيه حروف ممنوعة (" + " ".join(bad) + "): "
                "دي بتكسر اسم الفولدر على ويندوز. شيلها وجرب تاني.")
    if name.endswith(".") or name.endswith(" "):
        return "الاسم مينفعش يخلص بنقطة أو مسافة. شيلها وجرب تاني."
    reserved = {"CON", "PRN", "AUX", "NUL"} | {"COM%d" % i for i in range(1, 10)} | {"LPT%d" % i for i in range(1, 10)}
    base = name.split(".")[0].strip().upper()
    if base in reserved:
        return ("«" + name[:24] + "» اسم محجوز على ويندوز ومينفعش يبقى فولدر. اختار اسم تاني.")
    return ""


def _ask_dialog(parent, title, label, text=""):
    """ديالوج إدخال سطر واحد زي QInputDialog.getText بالظبط، بخانة ليها اسم.

    UI Automation على ويندوز بيدوّر على اسم الخانة عشان يكتب فيها؛ الخانة اللي
    جوه getText مالهاش اسم خالص.
    """
    dlg = QInputDialog(parent)
    dlg.setWindowTitle(title)
    dlg.setLabelText(label)
    dlg.setInputMode(QInputDialog.TextInput)
    dlg.setTextValue(text)
    le = dlg.findChild(QLineEdit)
    if le is not None:
        le.setAccessibleName("اسم المشروع")
    return dlg


def ask_text(parent, title, label, text=""):
    """نفس القيمة الراجعة من QInputDialog.getText: (النص، اتأكد ولا اتلغى)."""
    dlg = _ask_dialog(parent, title, label, text)
    if dlg.exec() == QDialog.Accepted:
        return dlg.textValue(), True
    return "", False


def api(path, payload=None, timeout=5, port=None):
    global LAST_ERROR
    # خطأ أي نداء بيخص النداء نفسه: بنصفّره قبل كل محاولة عشان خطأ ميزة قديمة
    # مايظهرش في ميزة تانية.
    LAST_ERROR = {"status": 0, "text": "", "path": path, "body": "", "network": False}
    url = safe_url(("http://127.0.0.1:" + str(port or PORT)) + path)
    try:
        if payload is None:
            with urllib.request.urlopen(url, timeout=timeout) as r:
                return lat_deep(json.loads(r.read().decode("utf-8")))
        data = json.dumps(payload).encode("utf-8")
        req = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return lat_deep(json.loads(r.read().decode("utf-8")))
    except urllib.error.HTTPError as e:
        # لازم قبل URLError: HTTPError وارث منه، ولما كنا بنمسكه كـURLError
        # كان رد السيرفر (400/409/503...) بيضيع بالكامل.
        try:
            raw = e.read().decode("utf-8", "replace")
        except Exception:
            raw = ""
        LAST_ERROR = {"status": int(e.code), "text": server_error_text(raw),
                      "path": path, "body": raw, "network": False}
        logline("api %s -> HTTP %s %s" % (path, e.code, LAST_ERROR["text"][:160]))
        if not boot_phase():
            _report_api_error(path)
        return None
    except (urllib.error.URLError, ValueError, OSError) as e:
        LAST_ERROR = {"status": 0, "text": str(getattr(e, "reason", e)),
                      "path": path, "body": "", "network": True}
        logline("api %s -> no answer: %s" % (path, LAST_ERROR["text"][:160]))
        if not boot_phase():
            _report_api_error(path)
        return None


def api_text(path, timeout=10):
    try:
        with urllib.request.urlopen(safe_url(BASE + path), timeout=timeout) as r:
            return r.read().decode("utf-8"), None
    except urllib.error.HTTPError as e:
        try:
            return None, e.read().decode("utf-8")
        except Exception:
            return None, str(e)
    except (urllib.error.URLError, ValueError, OSError) as e:
        return None, str(e)


BACKEND_PROC = None


def shutdown_backend():
    """يقفل المحرك مع النافذة.

    BACKEND_PROC.terminate() لوحدها بتقفل المحرك اللي النافذة شغّلته بنفسها بس.
    لو النافذة اتعلّقت بمحرك كان شغال قبلها (أو المحرك فضل من تشغيل سابق) محدش
    بيقفله، والمساعد بيفضل مستني pid حي والتبديل ما بيبدأش. فبنقتل أي
    zaynox-backend.exe شغال من مجلد التثبيت كمان.
    """
    global BACKEND_PROC
    try:
        if BACKEND_PROC is not None:
            BACKEND_PROC.terminate()
    except Exception as e:
        logline("backend terminate failed: " + str(e))
    BACKEND_PROC = None
    try:
        killed = kill_install_backends()
        logline("install backends stopped on exit: " + str(killed))
    except Exception as e:
        logline("kill install backends on exit failed: " + str(e))


HARD_EXIT = os._exit

# محركات النافذة دي بس: كل pid بنشغّله بنفسنا بيتسجل هنا، والقفل عند الخروج
# بيمسكهم هما بس. مش بنلمس محرك عملية تانية حتى لو من نفس مجلد التثبيت.
OUR_ENGINE_PIDS = set()


def install_dir():
    """مجلد التثبيت اللي فيه Zaynox.exe (أو مجلد الملف ده وقت التطوير)."""
    try:
        return (os.path.dirname(sys.executable) if getattr(sys, "frozen", False)
                else os.path.dirname(os.path.abspath(__file__)))
    except Exception:
        return ""


def swap_lock_path():
    d = install_dir()
    return (d + "-swap.lock") if d else ""


def swap_handed_off(max_age=120.0):
    """مساعد التبديل بيشتغل دلوقتي: قفل التبديل موجود وحديث.

    القفل بيتجدّد كل 10 ثواني طول ما المساعد مستني أو بينسخ، فقفل حديث = شغل حقيقي.
    """
    p = swap_lock_path()
    if not p:
        return False
    try:
        return (time.time() - os.path.getmtime(p)) < max_age
    except OSError:
        return False


def swap_helper_alive():
    """المساعد عايش فعلًا: cmd.exe شغال على Zaynox-swap.bat.

    قفل حديث لوحده مش دليل: مساعد فشل إنه يتشغّل بيسيب قفل وراه، ولو النافذة
    خرجت على القفل ده تختفي من غير تحديث ومن غير أي رسالة — أسوأ من أي فشل.
    فبنسأل ويندوز عن العملية نفسها.
    """
    if os.name != "nt":
        return False
    try:
        ps = ("$ErrorActionPreference='SilentlyContinue'; $n=0; "
              "foreach ($x in @(Get-CimInstance Win32_Process -Filter \"Name='cmd.exe'\")) "
              "{ if ($x.CommandLine -like '*Zaynox-swap.bat*') { $n++ } }; $n")
        out = run_hidden(["powershell", "-NoProfile", "-WindowStyle", "Hidden",
                          "-Command", ps], capture_output=True, text=True, timeout=20)
        return int((out.stdout or "0").strip() or "0") > 0
    except Exception as e:
        logline("helper liveness check failed: " + str(e))
        return False


# SWAP_PROBE is true while this process is the build the swap helper started to check the
# new version. Such a build may look for updates and show them, but it must never start a
# second swap: two helpers on one install folder left the machine with no window and no
# engine at all. It ends when the helper clears the lock, and the build becomes the live one.
SWAP_PROBE = False


def swap_probe_active():
    """هل النسخة دي هي نسخة الفحص؟ القراءة من مكان واحد بس."""
    return bool(SWAP_PROBE)


def set_swap_probe(on):
    """تشغيل/إطفاء وضع الفحص. التعديل من هنا بس.

    أي دالة تانية بتقرا أو بتكتب SWAP_PROBE مباشرة بتخلي بايثون يعتبره متغير محلي
    لحظة ما تكتب فيه، وأول قراءة قبله بترمي UnboundLocalError. عشان كده الاسم
    مقفول على الدالتين دول، وفيه اختبار بيتأكد من ده.
    """
    global SWAP_PROBE
    SWAP_PROBE = bool(on)


def swap_probe_mode():
    """النسخة الجديدة اللي المساعد شغّلها عشان يتأكد إنها بتقوم.

    المساعد بيمسح القفل قبل ما يشغّلها، لكن أي قفل فاضل من محاولة قديمة كان كفاية
    إن النافذة تخرج من أول سطر، والمساعد يحسبها فاشلة ويرجع النسخة القديمة من غير
    أي عطل حقيقي. المتغير ده بيتقري مرة واحدة وبيتشال من البيئة، فالنسخة اللي بتفضل
    شغالة بعد الفحص بتتصرف عادي زي أي نسخة.
    """
    try:
        return bool(os.environ.pop("ZAYNOX_SWAP_PROBE", ""))
    except Exception:
        return False


def swap_stalled_text():
    """قفل تبديل موجود ومفيش مساعد حي: التبديل واقف، والبرنامج لازم يفضل شغال."""
    return ("المحرك قفل بس مساعد التبديل مش شغال — التبديل وقف، والنسخة الحالية شغالة زي ما هي. "
            "دوس «تحقق من التحديث» وجرّب تاني.")


# كود خروج التبديل: خروج مقصود لازم يبان للي بيشغّل العملية، مش 0 زي أي نجاح.
SWAP_EXIT_CODE = 3

# وضع التصوير (--shot / --pages): التصوير مش تسليم تبديل، فالمسار ده بيتجاهل
# منطق التبديل بالكامل. الاسم مقفول على الدالتين زي SWAP_PROBE.
SHOT_MODE = False


def shot_mode():
    return bool(SHOT_MODE)


def set_shot_mode(on):
    global SHOT_MODE
    SHOT_MODE = bool(on)


def exit_for_swap():
    """خروج فعلي للعملية عند تسليم التبديل، مش إخفاء للنافذة.

    المساعد بيستنى pid النافذة ده يقفل قبل ما يلمس أي ملف. النافذة كانت بتقفل
    نفسها بالعرض وتفضل العملية عايشة (thread خلفي مش daemon)، فالمساعد يستنى
    60 ثانية ويخرج من غير ما يلمس حاجة والتبديل ما يحصلش أبدًا. هنا بنسجّل السطر
    وبعدين بنخرج خروج صريح للعملية كلها.
    """
    logline("exiting for the swap (real handoff: fresh lock + live helper), window pid %d, exit code %d"
            % (os.getpid(), SWAP_EXIT_CODE))
    # logline بتفتح الملف وتقفله، فالسطر مكتوب على القرص خلاص. الباقي مخرجات
    # الكونسول بس، وبنفلشها عشان مفيش حاجة تضيع.
    for f in (sys.stdout, sys.stderr):
        try:
            if f is not None:
                f.flush()
        except Exception:
            pass
    HARD_EXIT(SWAP_EXIT_CODE)


def install_version():
    """النسخة المكتوبة في مجلد التثبيت.

    المساعد بيسيب .zaynox-version جنب Zaynox.exe بعد أي تبديل، فالنافذة تعرف
    النسخة اللي المفروض تكون شغالة من غير ما تسأل باك-إند ممكن يكون قديم.
    """
    # نفس مصدر مجلد التثبيت المستخدم في باقي الملف، عشان الاختبارات تقدر
    # تحوّله بدل ما تقرا نسخة الشجرة الحقيقية
    base = install_dir()
    for cand in (os.path.join(base, ".zaynox-version"),
                 os.path.join(base, "_internal", ".zaynox-version")):
        try:
            with open(cand, "r", encoding="utf-8") as f:
                v = f.read().strip()
            if v:
                return v
        except OSError:
            continue
    return ""


def expected_version():
    """النسخة اللي المفروض تكون شغالة: نسخة البناء لو موجودة، وإلا ملف التثبيت.

    155: ملف .zaynox-version ممكن يكون قديم أو ناقص، وساعتها محرك قديم بيعدي
    الفحص ويتعرض على إنه بتاعنا. نسخة البناء هي الحقيقة لأنها مطبوعة في الحزمة
    نفسها وقت ما اتبنت.
    """
    v = str(BUILD_VERSION or "").strip()
    if v:
        return v
    return install_version()


def backend_is_stale(expected, answered):
    """باكاند بيرد بنسخة غير اللي في مجلد التثبيت = باك-إند قديم معلّق على البورت."""
    expected, answered = str(expected or "").strip(), str(answered or "").strip()
    return bool(expected) and bool(answered) and expected != answered


def kill_install_backends():
    """يقفل محركات النافذة دي بس، بالـpid اللي هي شغّلتها.

    قبل كده كان بيقتل أي zaynox-backend.exe مساره بيبدأ بمجلد التثبيت. ده كان
    بيقتل محرك عملية تانية حية شغالة من نفس المجلد (سموك بيشغّل تصوير ورا
    تصوير، أو نافذتين مفتوحتين). دلوقتي كل عملية بتقتل محركاتها هي بس.
    """
    pids = [p for p in list(OUR_ENGINE_PIDS) if p]
    if not pids:
        return 0
    n = 0
    for pid in pids:
        try:
            if os.name == "nt":
                ps = ("$ErrorActionPreference='SilentlyContinue'; "
                      "Stop-Process -Id %d -Force; 'ok'" % int(pid))
                run_hidden(["powershell", "-NoProfile", "-WindowStyle", "Hidden",
                            "-Command", ps], capture_output=True, text=True, timeout=20)
            else:
                os.kill(int(pid), signal.SIGTERM)
            n += 1
        except Exception as e:
            logline("kill engine " + str(pid) + " failed: " + str(e))
        OUR_ENGINE_PIDS.discard(pid)
    return n


def shot_stop_engine():
    """يقفل المحرك اللي عملية التصوير شغّلته. بتتنادى قبل أي خروج من --shot.

    مسار التصوير كان بيخرج من غير shutdown_backend، فكل رنة كانت بتسيب محرك
    شغال وراها على بورت وعلى مجلد البيانات.
    """
    global BACKEND_PROC
    try:
        if BACKEND_PROC is not None:
            try:
                BACKEND_PROC.terminate()
            except Exception as e:
                logline("shot cleanup terminate failed: " + str(e))
            try:
                BACKEND_PROC.wait(timeout=5)
            except Exception:
                pass
    except Exception:
        pass
    BACKEND_PROC = None
    try:
        n = kill_install_backends()
        if n:
            logline("shot cleanup stopped %d engine(s)" % n)
    except Exception as e:
        logline("shot cleanup kill failed: " + str(e))


# z276: إشعارات الإقلاع اللي لازم تبان للمستخدم. قبل كده النافذة كانت بتلاقي محرك
# قديم ماسك البورت فتتخطاه وتسيب محركها على بورت تاني بهدوء، والمستخدم مش عارف
# إن فيه نسختين شغالين. دلوقتي: بنحاول نقفل القديم، ولو مقدرناش بنقوله بصراحة.
STARTUP_NOTICES = []


def add_startup_notice(msg):
    """بيسجل إشعار للمستخدم يتعرض بعد بناء النافذة (قبل كده مفيش واجهة)."""
    text = str(msg or "").strip()
    if not text:
        return
    STARTUP_NOTICES.append(text)
    logline("startup notice: " + text)


def take_startup_notices():
    out = list(STARTUP_NOTICES)
    del STARTUP_NOTICES[:]
    return out


def _long_path(p):
    """المسار الكامل بدل الشكل المختصر (RUNNER~1)، ومن غير بادئة \\?\.

    أي فشل بيرجّع المسار زي ما هو: المقارنة بتاعة المسار مش مكان تفشل فيه النافذة.
    """
    q = str(p or "").strip()
    if not q:
        return ""
    if q.startswith("\\\\?\\"):
        q = q[4:]
    if os.name != "nt":
        return q
    try:
        import ctypes
        buf = ctypes.create_unicode_buffer(32768)
        n = ctypes.windll.kernel32.GetLongPathNameW(ctypes.c_wchar_p(q), buf, 32768)
        if n and n < 32768:
            return buf.value
    except Exception:
        pass
    return q


def _norm_path(p):
    """تطبيع المسار للمقارنة: \\?\\ بتتشال، الفواصل تتوحّد، حروف صغيرة،
    والشرطة الأخيرة تتشال. مقصود إنه مايعتمدش على نظام التشغيل اللي بيتنفّذ
    عليه، عشان المنطق نفسه يتختبر في أي مكان."""
    q = _long_path(p)
    if not q:
        return ""
    q = q.replace("\\", "/")
    while "//" in q[1:]:
        q = q.replace("//", "/")
    return q.rstrip("/").lower()


def same_install_path(a, b):
    """نفس المسار؟ مقارنة غير حساسة لحالة الحروف وبعد تطبيع الشكل المختصر."""
    na, nb = _norm_path(a), _norm_path(b)
    if not na or not nb:
        return False
    return na == nb or na.startswith(nb + "/") or nb.startswith(na + "/")


def port_owner_pid(port):
    """PID اللي ماسك البورت فعلًا، أو 0."""
    try:
        if os.name == "nt":
            ps = ("$ErrorActionPreference='SilentlyContinue'; "
                  "$c=Get-NetTCPConnection -LocalPort %d -State Listen -ErrorAction SilentlyContinue | "
                  "Select-Object -First 1; if ($c) { $c.OwningProcess }" % int(port))
            out = run_hidden(["powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps],
                             capture_output=True, text=True, timeout=15).stdout
            txt = str(out or "").strip().splitlines()
            if txt:
                return int(txt[0].strip() or 0)
    except Exception:
        pass
    return 0


def process_path(pid):
    try:
        if os.name == "nt" and pid:
            ps = ("$ErrorActionPreference='SilentlyContinue'; "
                  "(Get-Process -Id %d -ErrorAction SilentlyContinue).Path" % int(pid))
            out = run_hidden(["powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps],
                             capture_output=True, text=True, timeout=15).stdout
            return str(out or "").strip()
    except Exception:
        pass
    return ""


def close_stale_engine_on_port(port):
    """بيقفل المحرك اللي ماسك البورت لو مساره جوه مجلد التثبيت.

    بيرجّع (اتقفل؟, مسار العملية). مش بيقتل عملية حد تاني: المسار لازم يكون
    جوه مجلد التثبيت بتاعنا.
    """
    pid = port_owner_pid(port)
    if not pid:
        return (False, "")
    path = process_path(pid)
    if not path:
        return (False, "")
    here = os.path.dirname(sys.executable) if getattr(sys, "frozen", False) else os.path.dirname(os.path.abspath(__file__))
    if not same_install_path(path, here):
        return (False, path)
    try:
        if os.name == "nt":
            ps = ("$ErrorActionPreference='SilentlyContinue'; Stop-Process -Id %d -Force" % int(pid))
            run_hidden(["powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps],
                       capture_output=True, text=True, timeout=20)
        else:
            os.kill(pid, 15)
        logline("closed a stale engine on port %s (pid %d, %s)" % (port, pid, path))
        return (True, path)
    except Exception as e:
        logline("could not close the stale engine on port %s: %s" % (port, e))
        return (False, path)


def backend_start_sync(bp, preferred):
    """Attach to a running engine or launch the bundled one. Returns result dict."""
    global PORT, BASE, BACKEND_PROC
    # التسليم قبل أي حاجة على الإقلاع: محرك بيقفل نفسه rc=0 بعد ما يسلّم التبديل مش عطل.
    # من غير الفحص ده النافذة كانت تفتح محرك جديد على بورت تاني وتكمّل عادي، والمساعد
    # يستنى نافذة مش ناوية تقفل.
    if swap_probe_mode():
        # المساعد شغّلها بنفسه عشان يفحصها: فحصه مش تسليم، والقفل اللي ممكن يكون
        # فاضل مش سبب إن النسخة تخرج في إيد الفحص
        set_swap_probe(True)
        logline("swap probe launch: skipping the handoff exit for the helper's check")
    elif shot_mode() and swap_handed_off():
        # التصوير مش تسليم: بنصوّر ونكمّل، ونسجّل إن فيه قفل تبديل كان موجود
        logline("shot mode: swap lock present (helper alive=%s) — shooting instead of handing off"
                % swap_helper_alive())
    elif swap_handed_off() and swap_helper_alive():
        logline("swap handoff at boot: exiting before starting any engine")
        exit_for_swap()
        return {"ok": False, "error": "swap handoff"}
    logline("backend start: bp=%s preferred=%s" % (bp, preferred))
    expected = expected_version()
    v = api("/api/version", timeout=2)
    if v is not None:
        answered = str((v or {}).get("version") or "")
        if backend_is_stale(expected, answered):
            # z276: ممنوع التخطي الصامت. بنحاول نقفل المحرك القديم لو مساره جوه
            # مجلد التثبيت (مش عملية حد تاني)، ولو اتقفل بناخد نفس البورت.
            closed, path = close_stale_engine_on_port(preferred)
            if closed:
                v2 = api("/api/version", timeout=2)
                answered2 = str((v2 or {}).get("version") or "")
                if v2 is None or not backend_is_stale(expected, answered2):
                    logline("stale engine on " + str(preferred) + " was closed; taking the port")
                    add_startup_notice(
                        "كان فيه نسخة قديمة من البرنامج شغالة على البورت " + str(preferred) +
                        " (بترد النسخة " + (answered or "؟") + ")، وقفلتها بنفسي وكملت على نفس البورت.")
                    v = v2
                    v2 = None
                else:
                    logline("the stale engine on " + str(preferred) + " is still answering after the close attempt")
            if v is not None and backend_is_stale(expected, answered):
                where = ("مسارها " + path) if path else "ومش قادر أحدد مسارها"
                add_startup_notice(
                    "فيه نسخة قديمة من البرنامج لسه شغالة وماسكة البورت " + str(preferred) +
                    " وبترد النسخة " + (answered or "؟") + " (المفروض " + (expected or "؟") + "، " + where + "). " +
                    "اقفلها من مدير المهام (Zaynox.exe و zaynox-backend.exe) وافتح البرنامج تاني. " +
                    "النسخة الجديدة هتشتغل على بورت تاني لحد ما تقفلها.")
                logline("stale engine on " + str(preferred) + ": answers " + answered +
                        ", install is " + expected + " — running on another port and telling the owner")
        else:
            logline("attach: engine already answering on " + str(preferred))
            return {"ok": True, "port": str(preferred), "attached": True}
    if not bp or not os.path.exists(bp):
        logline("no backend binary found")
        return {"ok": False, "error": "backend binary not found"}
    for port in range(int(preferred), int(preferred) + 10):
        p = str(port)
        probe = api("/api/version", timeout=1, port=p)
        if probe is not None:
            answered = str((probe or {}).get("version") or "")
            if backend_is_stale(expected, answered):
                # the kill above may have failed (protected process, or it restarted):
                # never attach to the previous install's engine, skip the port instead
                logline("port " + p + " still answered by a stale engine (" + answered +
                        " vs " + expected + ") — skipping it")
                # z276: التخطي مش صامت: المستخدم لازم يعرف إن فيه نسخة قديمة على البورت ده
                add_startup_notice(
                    "البورت " + p + " بيرد بنسخة قديمة (" + (answered or "؟") + ") مش النسخة الجديدة (" +
                    (expected or "؟") + ")، فسيبت البورت ده ومشيت على بورت تاني.")
                continue
            PORT, BASE = p, "http://127.0.0.1:" + p
            logline("attach: engine answering on " + p)
            return {"ok": True, "port": p, "attached": True}
        try:
            logf = open(LOGPATH, "a", encoding="utf-8")
            home = os.environ.get("COMPANYAPP_HOME") or os.path.join(os.environ.get("LOCALAPPDATA", os.path.expanduser("~")), "Zaynox")
            try:
                os.makedirs(home, exist_ok=True)
            except OSError:
                pass
            env = dict(os.environ, COMPANYAPP_NOBROWSER="1", COMPANYAPP_PORT=p, COMPANYAPP_HOME=home)
            if swap_probe_active():
                # a probe build checks and shows, it never installs
                env["COMPANYAPP_NO_AUTOUPDATE"] = "1"
            if expected:
                env["COMPANYAPP_SHELL_VERSION"] = expected
            proc = popen_hidden([bp], env=env, stdout=logf, stderr=subprocess.STDOUT)
        except OSError as e:
            logline("launch failed on " + p + ": " + str(e))
            continue
        PORT, BASE = p, "http://127.0.0.1:" + p
        started = False
        for _ in range(150):
            if api("/api/version", timeout=1) is not None:
                started = True
                break
            if proc.poll() is not None:
                logline("engine exited early on " + p + " rc=" + str(proc.returncode))
                # نفس القاعدة جوه الحلقة: خروج المحرك وسط تبديل = تسليم، مش سبب لبورت تاني
                if not shot_mode() and not swap_probe_active() and swap_handed_off() and swap_helper_alive():
                    logline("engine exit was a swap handoff: exiting instead of another port")
                    exit_for_swap()
                    return {"ok": False, "error": "swap handoff"}
                break
            time.sleep(0.2)
        if started:
            BACKEND_PROC = proc
            try:
                OUR_ENGINE_PIDS.add(int(proc.pid))
            except Exception:
                pass
            logline("engine started on " + p)
            # أول تشغيل على تثبيت نضيف مفيش فيه .zaynox-version: بنسجّل نسخة الباك-إند
            # اللي إحنا شغّليناه بنفسنا، فالإقلاع اللي بعده يعرف يفرّق القديم من الجديد
            if not expected:
                try:
                    here = api("/api/version", timeout=1, port=p) or {}
                    ver = str(here.get("version") or "").strip()
                    base = (os.path.dirname(sys.executable) if getattr(sys, "frozen", False)
                            else os.path.dirname(os.path.abspath(__file__)))
                    if ver and base:
                        with open(os.path.join(base, ".zaynox-version"), "w", encoding="utf-8") as f:
                            f.write(ver)
                        logline("recorded the install version: " + ver)
                except OSError as e:
                    logline("could not record the install version: " + str(e))
            return {"ok": True, "port": p, "attached": False}
        try:
            proc.terminate()
        except OSError:
            pass
    logline("engine did not start on any port")
    tail = ""
    try:
        with open(LOGPATH, "r", encoding="utf-8", errors="replace") as f:
            tail = " | ".join(f.read().strip().splitlines()[-2:])[:180]
    except OSError:
        pass
    return {"ok": False, "error": "engine did not start" + (" — " + tail if tail else "")}


def hotkey_state_text(hk):
    """سطر واحد بيقول حقيقة الاختصار العام: متاح ولا لأ، وليه.

    النص جاي من الكلاس نفسه (note) مش من تخمين هنا، فالشاشة مابتدّعيش اختصار
    شغال لو التسجيل فشل.
    """
    note = str(getattr(hk, "note", "") or "").strip() or "لسه ما اتسجّلش"
    # الملاحظة نفسها بتبدأ بـ«الاختصار العام» في بعض الحالات (لإنها بتتسجل في اللوج
    # لوحدها)، وهنا السطر أصلاً بيبدأ بنفس الكلام، فبنشيل التكرار بدل ما نكتبه مرتين.
    for pre in ("الاختصار العام (وانت في برنامج تاني) ", "الاختصار العام "):
        if note.startswith(pre):
            note = note[len(pre):].strip()
            break
    # من غير أقواس حوالين الاسم اللاتيني: في سطر عربي الأقواس بتتقلب في العرض
    # (Ctrl+Alt+J) وتبان كأنها زيادة، فالاسم مكتوب عريان.
    return "الاختصار العام Ctrl+Alt+J: " + note


class GlobalHotkey(QObject):
    """173: الاختصار العام — يفتح صندوق السؤال وانت في أي برنامج تاني، مش جوه البرنامج بس.

    ويندوز بيسجّل الاختصار على مستوى النظام بـ RegisterHotKey، وخيط لوحده بيقرا رسايل
    ويندوز ويبعت الإشارة. لو التسجيل فشل (اختصار محجوز لبرنامج تاني) أو إحنا مش على
    ويندوز، available=False و note بيقول السبب بصراحة — مفيش اختصار وهمي في الواجهة.
    الاختصار جوه البرنامج (Ctrl+J) مش بيتأثر: Ctrl+J في المتصفحات بيفتح التنزيلات،
    فالعام اختارنا له Ctrl+Alt+J عشان ما نسرقش اختصار مستخدم في كل مكان.
    """

    pressed = Signal()

    def __init__(self, seq="Ctrl+Alt+J", parent=None):
        super().__init__(parent)
        self.seq = seq
        self.available = False
        self.note = "لسه ما اتسجّلش"
        self._stop = threading.Event()
        self._thread = None
        self._id = 173

    def start(self):
        if not sys.platform.startswith("win"):
            self.note = "الاختصار العام (وانت في برنامج تاني) متاح على ويندوز بس؛ هنا Ctrl+J شغال جوه البرنامج."
            logline("173: " + self.note)
            return self
        try:
            self._thread = threading.Thread(target=self._run, name="zx-hotkey", daemon=True)
            self._thread.start()
        except Exception as e:
            self.note = "مش عارف أشغّل الاختصار العام: " + str(e)[:120]
            logline("173: " + self.note)
        return self

    def _run(self):
        try:
            import ctypes
            from ctypes import wintypes
        except Exception as e:
            self.note = "مش عارف أوصل لويندوز: " + str(e)[:120]
            logline("173: " + self.note)
            return
        try:
            user32 = ctypes.windll.user32
        except Exception as e:
            self.note = "مش عارف أوصل لويندوز: " + str(e)[:120]
            logline("173: " + self.note)
            return
        MOD_ALT, MOD_CONTROL, MOD_NOREPEAT = 0x0001, 0x0002, 0x4000
        VK_J, WM_HOTKEY, PM_REMOVE = 0x4A, 0x0312, 0x0001
        if not user32.RegisterHotKey(None, self._id, MOD_CONTROL | MOD_ALT | MOD_NOREPEAT, VK_J):
            self.note = "Ctrl+Alt+J محجوز لبرنامج تاني على الجهاز، فالسؤال السريع من بره البرنامج مش متاح دلوقتي. جوه البرنامج Ctrl+J شغال."
            logline("173: " + self.note)
            return
        self.available = True
        self.note = "شغال من أي برنامج: Ctrl+Alt+J"
        logline("173: الاختصار العام اتسجل: Ctrl+Alt+J")
        msg = wintypes.MSG()
        try:
            while not self._stop.is_set():
                if user32.PeekMessageW(ctypes.byref(msg), None, 0, 0, PM_REMOVE):
                    if msg.message == WM_HOTKEY:
                        self.pressed.emit()
                    user32.TranslateMessage(ctypes.byref(msg))
                    user32.DispatchMessageW(ctypes.byref(msg))
                else:
                    time.sleep(0.03)
        finally:
            try:
                user32.UnregisterHotKey(None, self._id)
            except Exception:
                pass
            self.available = False

    def stop(self):
        self._stop.set()


class MiniWindow(QWidget):
    """184: نافذة مصغرة فوق كل النوافذ — آخر رد، وسؤال سريع من غير ما تفتح البرنامج كله.

    Qt.WindowStaysOnTopHint هي اللي بتخليها فوق، وFramelessWindowHint بتشيل الإطار،
    وQt.Tool بتخليها متظهرش في شريط المهام. بتتفتح من Ctrl+Shift+M، وبتتقفل بالزرار أو
    بنفس الاختصار. التأكيد النهائي إنها فوق البرامج التانية لازم يكون على ويندوز حقيقي.
    """

    def __init__(self, parent=None):
        super().__init__(None, Qt.WindowStaysOnTopHint | Qt.FramelessWindowHint | Qt.Tool)
        self.setAttribute(Qt.WA_ShowWithoutActivating, True)
        self.setFixedWidth(360)
        self.setStyleSheet("background:#111a1d;border:1px solid #243036;border-radius:10px")
        lay = QVBoxLayout(self)
        lay.setContentsMargins(10, 8, 10, 10)
        head = QHBoxLayout()
        self.title = QLabel("سؤال سريع — فوق كل البرامج")
        self.title.setStyleSheet("color:#3ddc97;font-weight:700;font-size:12px")
        close = QPushButton("×")
        close.setFixedWidth(26)
        close.clicked.connect(self.hide)
        head.addWidget(self.title)
        head.addStretch(1)
        head.addWidget(close)
        lay.addLayout(head)
        self.answer = QLabel("آخر رد هيظهر هنا.")
        self.answer.setWordWrap(True)
        self.answer.setStyleSheet("color:#cfe0da;font-size:13px")
        self.answer.setMinimumHeight(60)
        lay.addWidget(self.answer)
        self.ask = QLineEdit()
        self.ask.setPlaceholderText("اكتب سؤالك واضغط Enter")
        self.ask.returnPressed.connect(self._send)
        lay.addWidget(self.ask)
        self._parent = parent

    def show_last(self, text):
        if text:
            self.answer.setText(str(text)[:1200])

    def _send(self):
        q = self.ask.text().strip()
        if not q:
            return
        self.ask.clear()
        self.answer.setText("بيسأل…")
        self._parent.quick_ask_from_mini(q)

    def toggle(self):
        if self.isVisible():
            self.hide()
        else:
            self.show()
            self.raise_()
            self.ask.setFocus()


def template_result_text(r, short=False):
    """z256: نص نتيجة القالب. لو مش جاهز بيقول السبب، ولو جاهز بيقول الخطوات
    اليدوية اللي بعد النجاح (زي توكن تليجرام)."""
    if r is None:
        return "القالب ماحصلش: الباك-إند مردّش"
    if r.get("error"):
        return "القالب ماحصلش: " + str(r.get("error"))[:300]
    msg = str(r.get("message") or "").strip()
    steps = r.get("next_steps") or []
    if short:
        return msg or ("القالب جاهز" if r.get("ready") else "القالب مش جاهز")
    lines = [msg] if msg else []
    if steps:
        lines.append("الخطوات اليدوية:")
        lines.extend("• " + str(x) for x in steps)
    return "\n".join(lines)


def keep_status(page, attr, text=None):
    """سطر حالة بيفضل ظاهر بعد أي إعادة رسم.

    النص بيتخزن على كائن الصفحة نفسها (مش على اللابل)، وrender بيرجّعه، فأي
    إعادة بناء للكارت بعد الرد مابتشيلش الرسالة. الكتابة على اللابل لوحده كانت
    بتضيع لما الصفحة تترسم تاني (زي skLbl قبل كده).
    """
    store = getattr(page, "_statusBy", None)
    if store is None:
        store = {}
        page._statusBy = store
    if text is not None:
        store[attr] = text
    txt = store.get(attr, "")
    lbl = getattr(page, attr, None)
    if lbl is not None and txt:
        lbl.setText(txt)


class UiCall(QObject):
    """بينفّذ دالة على خيط الواجهة من خيط عامل.

    QTimer.singleShot من خيط مالوش event loop مابيشتغلش، فالتحديث كان بيضيع
    والتثبيت يبان كأنه ماعملش حاجة.
    """

    fire = Signal(object)

    def __init__(self):
        super().__init__()
        self.fire.connect(self._run, Qt.QueuedConnection)

    def _run(self, fn):
        try:
            fn()
        except Exception as e:
            print("[uicall] failed: %r" % (e,))

    def call(self, fn):
        self.fire.emit(fn)


class BackendStarter(QObject):
    done = Signal(object)

    def start(self, bp, preferred):
        def work():
            self.done.emit(backend_start_sync(bp, preferred))
        threading.Thread(target=work, daemon=True).start()


# ------------------------------------------------------------- components ---
def logo_pixmap(size=40, p=None):
    """Gate mark: nothing ships until it passes the gate (check through an arch)."""
    pm = QPixmap(size, size)
    pm.fill(Qt.transparent)
    qp = QPainter(pm)
    qp.setRenderHint(QPainter.Antialiasing)
    c0 = QColor(p["accent"] if p else "#2563EB")
    c1 = QColor(p["accentHi"] if p else "#4C8DF6")
    if p and p["accent"] == "#FFD400":  # HC theme: yellow arch, white check
        gold0, gold1 = QColor("#FFFFFF"), QColor("#FFE97A")
    else:
        gold0, gold1 = QColor("#F5A623"), QColor("#D97706")
    s = size / 96.0
    qp.scale(s, s)
    g = QLinearGradient(16, 12, 80, 84)
    g.setColorAt(0, c0)
    g.setColorAt(1, c1)
    arch = QPainterPath()
    arch.moveTo(18, 84)
    arch.lineTo(18, 25)
    arch.quadTo(18, 13, 30, 13)
    arch.lineTo(66, 13)
    arch.quadTo(78, 13, 78, 25)
    arch.lineTo(78, 84)
    qp.setPen(QPen(g, 13, Qt.SolidLine, Qt.FlatCap, Qt.MiterJoin))
    qp.setBrush(Qt.NoBrush)
    qp.drawPath(arch)
    chk = QPainterPath()
    chk.moveTo(31, 57)
    chk.lineTo(44, 70)
    chk.lineTo(69, 37)
    g2 = QLinearGradient(28, 34, 72, 74)
    g2.setColorAt(0, gold0)
    g2.setColorAt(1, gold1)
    qp.setPen(QPen(g2, 9, Qt.SolidLine, Qt.RoundCap, Qt.RoundJoin))
    qp.setBrush(Qt.NoBrush)
    qp.drawPath(chk)
    qp.end()
    return pm


# 40: أرقام عربية-هندية (٠١٢…) جنب لاتينية في نفس الشاشة. قاعدة واحدة على مستوى
# البرنامج: أي نص بيتعرض بيتحوّل للاتيني، سواء جاء من السيرفر أو من الكود.
AR_DIGITS = {ord(c): str(i) for i, c in enumerate("٠١٢٣٤٥٦٧٨٩")}
AR_DIGITS.update({ord(c): str(i) for i, c in enumerate("۰۱۲۳۴۵۶۷۸۹")})


def lat_digits(t):
    return t.translate(AR_DIGITS) if isinstance(t, str) else t


def soft_urls(t):
    """39: اللينك الطويل كلمة واحدة مابتتقسمش، فبيفرض عرض أكبر من الكارت ويقصّه.

    بنحط فاصل صفري بعد / و? و& عشان يلتف في أي مكان من غير ما يتغير شكله.
    """
    if not isinstance(t, str):
        return t
    out = []
    for ch in t:
        out.append(ch)
        if ch in "/?&=":
            out.append("\u200b")
    return "".join(out)


def lat_deep(o):
    """نفس القاعدة على أي رد من السيرفر: قواميس وقوايم ونصوص."""
    if isinstance(o, str):
        return lat_digits(o)
    if isinstance(o, list):
        return [lat_deep(x) for x in o]
    if isinstance(o, dict):
        return {k: lat_deep(v) for k, v in o.items()}
    return o


class Pill(QLabel):
    def __init__(self, text, kind="ok"):
        super().__init__(text)
        self.setObjectName("pill" + {"ok": "Ok", "warn": "Warn", "err": "Err"}[kind])
        # 39: شارة بنص طويل كانت بتفرض عرض أكبر من الكارت فيطلع سكرول أفقي.
        # الكلمة الطويلة بس هي الحد الأدنى، والباقي بيلتف.
        # 68: الشارة القصيرة بتتكسر على 3 سطور في عمود ضيق. القصير على سطر واحد،
        # والطويل بس هو اللي بيلتف (زي روابط الشروط).
        short = len(text) <= 18
        self.setWordWrap(not short)
        if short:
            self.setMinimumWidth(self.fontMetrics().horizontalAdvance(text) + 26)
        else:
            self.setMinimumWidth(1)
        self.setSizePolicy(QSizePolicy.Maximum, QSizePolicy.Preferred)


# 28: القايمة في 5 مجموعات، كل مجموعة بتتفتح وتتقفل لوحدها (مفيش إقصاء).
# العدد الحقيقي 20 قسم — «16» كان رقم قديم قبل ما نضيف التوثيق/النتيجة/كل الميزات/قنوات التسويق/العدة.
# التقسيمة اللي مو وافق عليها: 7 صفحات، وكل صفحة جواها أقسام بعناوين.
# القايمة بقت 7 صفوف مسطحة، مفيش مجموعات بتتفتح وتتقفل.
NAV_GROUPS = ()
NAV_FLAT = (
    ("home", "الرئيسية"),
    ("project", "المشروع"),
    ("chat", "الشات"),
    ("run", "التشغيل"),
    ("quality", "الجودة"),
    ("marketing", "التسويق"),
    ("settings", "الإعدادات"),
)
# أقسام كل صفحة: (مفتاح الصفحة القديمة، عنوان القسم، سطر توضيحي)
NAV_SECTIONS = (
    ("home", "الرئيسية", (("home", "المشاريع", "المشاريع اللي شغالة وملخص سريع"),)),
    ("project", "المشروع", (("spec", "المواصفات", "راجع ووافق على مواصفات المشروع"),
                            ("plan", "الخطة", "خطوات الشغل اللي الشركة ماشية عليها"),
                            ("feat", "دليل الميزات", "كل ميزة في البرنامج وبتعمل إيه"),
                            ("docs", "التوثيق", "شرح التشغيل والصيانة"))),
    ("chat", "الشات", ()),
    ("run", "التشغيل", (("status", "الحالة", "فحص شامل لكل ميزة على الجهاز"),
                       ("guard", "الحارس", "مراقبة المشاريع وإصلاحها لما تبوظ"),
                       ("ops", "اللوج", "سجل التشغيل والأحداث"),
                       ("res", "النتائج والنسخ", "ملفات المشروع والنسخ المضغوطة"))),
    ("quality", "الجودة", (("gates", "الفحوصات", "فحوصات المشروع بند بند"),
                          ("score", "النتيجة", "درجة المشروع من الفحوصات"),
                          ("rules", "القواعد", "قواعد الشركة والقواعد الخاصة بالمشروع"),
                          ("err", "الأخطاء والدروس", "كل خطأ حقيقي والدرس اللي طلع منه"))),
    ("marketing", "التسويق", (("mkt", "التسويق", "تحليلات حقيقية وفحص SEO"),
                             ("mktch", "قنوات التسويق", "القنوات والمفاتيح بتاعتها"))),
    ("settings", "الإعدادات", (("models", "الموديلات", "المزودين والحسابات والمفاتيح"),
                              ("kit", "العدة والقدرات", "المهارات والأدوات وحزم المعرفة"),
                              ("owner", "المالك", "تسجيل ملكيتك للبرنامج"),
                              ("friends", "الأصدقاء", "أجهزة أصحابك الموافق عليها"),
                              ("sett", "الإعدادات", "إعدادات البرنامج والتحديث"))),
)
NAV_LABELS = NAV_FLAT


# اسم لاتيني ثابت لكل قسم في القايمة: الأتمتة (وقارئ الشاشة) بيلاقوا العنصر بالـid
# من غير ما يعتمدوا على النص العربي اللي ممكن يتغير أو يتقص.
NAV_SLUGS = {"home": "home", "project": "project", "chat": "chat", "run": "run",
             "quality": "quality", "marketing": "marketing", "settings": "settings"}


class Sidebar(QWidget):
    def __init__(self, on_nav, on_theme):
        super().__init__()
        self.setObjectName("sidebar")
        self.setFixedWidth(288)
        lay = QVBoxLayout(self)
        lay.setContentsMargins(12, 22, 12, 16)
        lay.setSpacing(8)

        head = QHBoxLayout()
        head.setSpacing(10)
        logo = QLabel()
        logo.setPixmap(logo_pixmap(40, THEMES["نهار Day"]))
        self.logoLabel = logo
        head.addWidget(logo)
        col = QVBoxLayout()
        col.setSpacing(0)
        name = QLabel("زينوكس")
        name.setObjectName("appName")
        name.setMinimumHeight(48)  # the layout may squeeze headers on short windows: Arabic ascenders must never crop
        sub = QLabel("Zaynox")
        sub.setObjectName("appSub")
        sub.setMinimumHeight(26)
        col.addWidget(name)
        col.addWidget(sub)
        self.appName = name
        self.appSub = sub
        head.addLayout(col)
        head.addStretch(1)
        lay.addLayout(head)
        lay.addSpacing(18)

        navw = QWidget()
        navw.setObjectName("navCol")
        navLay = QVBoxLayout(navw)
        navLay.setContentsMargins(0, 0, 0, 0)
        navLay.setSpacing(2)
        self.nav = {}
        self.groups = {}
        labels = dict(NAV_LABELS)
        if not NAV_GROUPS:
            # قايمة مسطحة: صفحة واحدة في كل صف، من غير مجموعات
            for _key, _label in NAV_FLAT:
                b = QPushButton(_label)
                b.setObjectName("nav-" + NAV_SLUGS.get(_key, _key))
                b.setCheckable(True)
                b.setMinimumHeight(26)
                b.setToolTip(_label)
                b.setAccessibleName(_label)
                b.setAccessibleDescription("صفحة " + _label)
                b.setProperty("navRole", "page-tab")
                b.setProperty("navKey", _key)
                b.clicked.connect(lambda _=False, k=_key: on_nav(k))
                navLay.addWidget(b)
                self.nav[_key] = b
        for gtitle, gkeys in NAV_GROUPS:
            head = QPushButton("\u25b8 " + gtitle)
            head.setObjectName("navGroup")
            head.setCheckable(True)
            head.setMinimumHeight(26)
            head.setCursor(Qt.PointingHandCursor)
            # الأتمتة بتشوف زرار واحد بس في القايمة، فكل صف لازم يبقى له اسم مقروء
            # وid لاتيني ثابت: بالشكل ده الأداة تدوس عليه وقارئ الشاشة يقول اسمه
            head.setAccessibleName(gtitle)
            head.setAccessibleDescription("مجموعة أقسام — بتفتح وتقفل")
            head.setProperty("navRole", "group")
            head.clicked.connect(lambda _=False, t=gtitle: self.toggle_group(t))
            navLay.addWidget(head)
            items = []
            for key in gkeys:
                b = QPushButton(labels[key])
                b.setObjectName("nav-" + NAV_SLUGS.get(key, key))
                b.setCheckable(True)
                b.setMinimumHeight(26)
                b.setToolTip(labels[key])  # الاسم كامل حتى لو العرض اتضيّق
                b.setAccessibleName(labels[key])
                b.setAccessibleDescription("قسم " + labels[key] + " في مجموعة " + gtitle)
                b.setProperty("navRole", "page-tab")
                b.setProperty("navKey", key)
                b.clicked.connect(lambda _=False, k=key: on_nav(k))
                b.setVisible(False)  # 28: كل المجموعات مقفولة افتراضيًا
                navLay.addWidget(b)
                self.nav[key] = b
                items.append(b)
            self.groups[gtitle] = {"head": head, "items": items, "keys": tuple(gkeys)}
        if os.environ.get("ZAYNOX_LAYOUT_DEBUG") == "1":
            # dump للنص اللي بيترسم فعلًا، حرف حرف، عشان أي علامة زيادة تبان
            lines = []
            for gtitle, g in self.groups.items():
                lines.append("HEAD %r  text=%r  len=%d" % (gtitle, g["head"].text(), len(g["head"].text())))
                for b in g["items"]:
                    t = b.text()
                    lines.append("ITEM %r  len=%d  tail=%r" % (t, len(t), t[-1:] if t else ""))
            try:
                print("[nav-dump]\n" + "\n".join(lines))
            except Exception as e:  # الكتابة على الكونسول مش سبب كافٍ لسقوط البرنامج
                print("[nav-dump] print failed: %r" % (e,))
        navLay.addStretch(1)
        # 22: من غير الحد ده QScrollArea بتضغط الأزرار بدل ما تعمل scroll، فتلات أقسام
        # بتختفي تماماً عند 900×620. الحد بيخلي القايمة تتحرك بدل ما تتقطع.
        # 28: الارتفاع بيتحسب في sync_nav من الـviewport بعد ما الثيم يتطبق
        self.scroll = scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        scroll.setFrameShape(QFrame.NoFrame)
        # لو عنوان أطول من سقف العرض، القايمة بتتحرك أفقي بدل ما تقص العنوان
        scroll.setHorizontalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        # 22/23: البار نفسه كان بيختفي لما الماوس يبعد، فالمستخدم مش شايف إن فيه
        # أقسام تحت. بقى ظاهر دايماً وبعرض يتشاف.
        # من غير الحد الصريح ده، QScrollArea بتفرض حد أدنى بارتفاع المحتوى كله
        # فالسايدبار تطلب 688 بكسل، والفوتر (الثيم) يتعصر تحت الأزرار ويتركبوا.
        scroll.setMinimumSize(1, 1)
        scroll.setVerticalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        scroll.verticalScrollBar().setFixedWidth(12)  # 12 بكسل: أقل من كده محدش بيشوفه
        scroll.setWidget(navw)
        lay.addWidget(scroll, 1)  # nav scrolls if the window is short; the header never gets squeezed

        cap = QLabel("الثيم")
        self.themeCap = cap
        cap.setObjectName("sideCaption")
        cap.setMinimumHeight(18)
        navLay.addWidget(cap)
        lay.addSpacing(2)
        self.themeBox = QComboBox()
        self.themeBox.setMinimumHeight(30)  # 23: مايتقطعش من حد النافذة
        self.themeBox.addItems(list(THEMES.keys()))
        self.themeBox.currentTextChanged.connect(on_theme)
        navLay.addWidget(self.themeBox)
        lay.addSpacing(6)
        self.verLbl = QLabel("Zaynox")
        self.verLbl.setObjectName("sideCaption")
        self.verLbl.setMinimumHeight(18)
        # كان ملزوق في الحد الشمال وبيتقص؛ بقى بيلف جوه عرض السايدبار مع حشو
        self.verLbl.setWordWrap(True)
        self.verLbl.setMinimumWidth(1)
        self.verLbl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        self.verLbl.setContentsMargins(10, 0, 10, 0)
        navLay.addWidget(self.verLbl)
        # 37: أول ما البرنامج يفتح لازم يبان اسم صفحة واحد على الأقل
        if NAV_GROUPS:
            self.toggle_group(NAV_GROUPS[0][0], force=True)
        else:
            self.nav.get("home") and self.nav["home"].setChecked(True)
        self.sync_nav()

    def dump_nav_rows(self):
        """يكتب layout-debug-nav.txt بصيغة سطر لكل صف: «الاسم y=<رقم> ok|CLIPPED».

        ده مش تشخيص بس: سموك الناشر بيتنقل بالضغط على الـy اللي في الملف، فأي صف
        ناقص أو من غير y بيوقف التنقل. عشان كده كل الصفوف بتتفتح قبل الكتابة.
        """
        if os.environ.get("ZAYNOX_LAYOUT_DEBUG") != "1":
            return ""
        win = self.window()
        lines = []
        # 7 صفحات مسطحة: مفيش مجموعات، فالصفوف هي أزرار الصفحات نفسها بترتيبها
        if self.groups:
            rows = [b for g in self.groups.values() for b in g["items"]]
        else:
            rows = [self.nav[k] for k, _lbl in NAV_FLAT if k in self.nav]
        for b in rows:
            try:
                pt = b.mapTo(win, QPoint(0, 0))
            except Exception:
                continue
            fm = b.fontMetrics()
            need = fm.horizontalAdvance(b.text()) + 24
            clipped = (b.width() < need) or (b.sizeHint().width() > b.width())
            lines.append("%s y=%d %s" % (b.text(), pt.y(), "CLIPPED" if clipped else "ok"))
        out = "\n".join(lines) + "\n"
        try:
            fn = os.path.join(os.environ.get("COMPANYAPP_HOME") or tempfile.gettempdir(), "layout-debug-nav.txt")
            with open(fn, "w", encoding="utf-8") as fh:
                fh.write(out)
            try:
                print("[nav-rows] written", fn)
                print(out)
            except Exception as e:
                print("[nav-rows] print failed: %r" % (e,))
        except Exception as e:
            print("[nav-rows] write failed", e)
        return out

    def toggle_group(self, title, force=None):
        """28: بتفتح وتقفل مجموعتها بس. مفيش مجموعة بتقفل التانية."""
        g = self.groups.get(title)
        if not g:
            return
        # الزرار checkable: الضغط بيقلب isChecked قبل ما الإشارة توصل، فالحالة
        # اللي في الإشارة هي الجديدة. قبل كده كنا بنقلبها تاني فالمجموعة تفضل مقفولة.
        want = g["head"].isChecked() if force is None else bool(force)
        g["head"].setChecked(want)
        g["head"].setText(("\u25be " if want else "\u25b8 ") + title)
        for b in g["items"]:
            b.setVisible(want)
        self.sync_nav()

    def open_admin_if_empty(self, empty):
        """حساب فاضي: «الإدارة» تتفتح لوحدها عشان «الموديلات» تبان من أول لحظة."""
        g = self.groups.get("الإدارة")
        if empty and g is not None and not g["head"].isChecked():
            self.toggle_group("الإدارة", force=True)

    def open_groups(self):
        return [t for t, g in self.groups.items() if g["head"].isChecked()]

    def _qss_font(self, px, weight):
        """نفس الخط اللي الـQSS بيرسم بيه بالظبط، عشان القياس يبقى هو الرسم.

        على ويندوز تطبيق الـstylesheet بييجي متأخر عن البناء، فأي قياس بـsizeHint
        قبل كده بيطلع أصغر من النص الحقيقي والزرار بيتقص. القياس هنا من مقاس الـQSS
        نفسه (14px للعناصر، 13px لعناوين المجموعات) فمش معتمد على ترتيب التطبيق.
        """
        f = QFont(self.font())
        f.setFamily(FONT)
        f.setPixelSize(int(px))
        f.setWeight(weight)
        return f

    def fit_width(self):
        """عرض السايدبار من أطول عنوان بالخط اللي بيرسم بيه فعلاً، مش بتقدير.

        أكبر قيمة من تلاتة: قياس نص الخط الحقيقي + حشو الزرار، وsizeHint،
        وminimumSizeHint. وكل زرار بياخد حد أدنى بعرض نصه، فمهما كان العمق أو
        الخط أو الـDPI، مفيش ellipsis ومفيش قطع من أول الكلمة. لو عنوان أطول من
        السقف، القايمة بتتحرك أفقي بدل ما تقص.
        """
        items = list(self.nav.values()) + [g["head"] for g in self.groups.values()]
        if not items:
            return
        heads = [g["head"] for g in self.groups.values()]
        nav_fm = QFontMetrics(self._qss_font(14, QFont.DemiBold))
        head_fm = QFontMetrics(self._qss_font(13, QFont.Bold))
        need = 0
        for b in items:
            fm = head_fm if b in heads else nav_fm
            # 20 = حشو الزرار يمين وشمال (10+10) من الـQSS
            # قياس الخط الفعلي بعد التطبيق كمان، لو ويندوز وقع على خط تاني أعرض
            live = QFontMetrics(b.font()).horizontalAdvance(b.text()) + 20
            want_w = max(fm.horizontalAdvance(b.text()) + 20, live,
                         b.sizeHint().width(), b.minimumSizeHint().width())
            need = max(need, want_w)
            if b.minimumWidth() < want_w:
                b.setMinimumWidth(want_w)
            if b.toolTip() != b.text():  # والاسم الكامل في tooltip كمان
                b.setToolTip(b.text())
        # 44 = شريط التمرير (12) + هوامش السايدبار (24) + هامش أمان
        # 288 حد أدنى: الأسماء العربية الطويلة («قنوات التسويق»، «العدة والقدرات») كانت
        # بتتقص من آخر حرف على خطوط ويندوز الأعرض، والعرض الزيادة أرخص من اسم مقطوع
        want = max(288, min(need + 44, 400))
        if self.minimumWidth() != want or self.maximumWidth() != want:
            self.setFixedWidth(want)

    def sync_nav(self):
        """الحد الأدنى لارتفاع القايمة من الطول الحقيقي للأزرار بعد الثيم.

        من غيرها الأزرار بتتعصر فوق بعض (كانت 216×8 تراكب لكل زرار) لأن
        sizeHint وقت البناء أصغر من الطول بعد ما الـQSS يتطبق.
        28: وطول الصف بيتحسب من ارتفاع العرض الفعلي، مش رقم ثابت.
        """
        if not self.nav:
            return
        navw = self.nav["home"].parentWidget()
        lay = navw.layout()
        if lay is None:
            return
        try:
            avail = self.scroll.viewport().height()
        except Exception:
            avail = 0
        footer = 0
        for wdg in (self.themeCap, self.themeBox, self.verLbl):
            footer += max(wdg.height(), wdg.minimumHeight())
        n_head = len(self.groups)
        n_open = sum(len(g["items"]) for g in self.groups.values() if g["head"].isChecked())
        head_h = 26
        row = 34
        spacing = 2
        if avail > 0:
            room = avail - footer - 16
            # 28: صغّر الصف (وبعده المسافات) لحد ما المفتوح كله يبان، بحد أدنى 24
            while row > 24 and n_head * head_h + n_open * row + spacing * (n_head + n_open - 1) > room:
                row -= 2
                if row <= 28:
                    spacing = 0
            navw.setStyleSheet('QPushButton[navRole="page-tab"] { padding: 4px 10px 6px; font-size: 13px; }' if row < 34 else "")
        # العرض بعد ما الخط يتحدد، لأن الخط بيغيّر عرض النص
        self.fit_width()
        lay.setSpacing(spacing)
        for g in self.groups.values():
            g["head"].setFixedHeight(head_h)
            for b in g["items"]:
                b.setFixedHeight(row)
        lay.activate()
        need = lay.sizeHint().height()
        navw.setMinimumHeight(need)

    def set_active(self, key):
        for k, b in self.nav.items():
            b.setChecked(k == key)
        # 37 + D28: التنقل بيفتح مجموعة الصفحة اللي المستخدم فيها ويقفل الباقي،
        # عشان العمود يفضل قصير وكل حاجة توصّل في 900×620. الفتح والقفل اليدوي
        # لكل مجموعة لسه مستقل.
        target = None
        for title, g in self.groups.items():
            if key in g["keys"]:
                target = title
                break
        if target:
            for title in self.groups:
                self.toggle_group(title, force=(title == target))


def unscroll(page):
    """بيشيل سكرول الصفحة القديمة: المحتوى بيتحط مكانه مباشرة.

    السكرول جوه سكرول بيعمل شريطين وبيقطع المحتوى، فكل صفحة قديمة بقت محتوى
    عادي جوه سكرول الصفحة الجديدة.
    """
    for sc in list(page.findChildren(QScrollArea)):
        try:
            body = sc.widget()
            parent = sc.parentWidget()
            lay = parent.layout() if parent is not None else None
            if body is None or lay is None:
                continue
            idx = lay.indexOf(sc)
            if idx < 0:
                continue
            body.setParent(parent)
            # جسم السكرول كان متظبط على إن السكرول هو اللي بيمدّه، فبعد ما السكرول
            # بيتشال لازم يقول ارتفاعه الحقيقي بدل ما يفضل صفر
            body.setSizePolicy(QSizePolicy.Expanding, QSizePolicy.Minimum)
            body.setMinimumHeight(0)
            lay.removeWidget(sc)
            lay.insertWidget(idx, body)
            sc.setParent(None)
            sc.deleteLater()
        except RuntimeError:
            continue


def _fit_retry(win):
    """إعادة حساب محدودة بعد ما المحتوى يتحط: مرتين بالكتير لكل رندر."""
    try:
        win._fitRetry = int(getattr(win, "_fitRetry", 0)) + 1
        _fit_sections(win)
    except Exception:
        pass


def _fit_sections(win):
    """بعد كل رندر: كل قسم بياخد ارتفاعه الحقيقي جوه السكرول.

    جسم السكرول القديم كان بياخد ارتفاعه من السكرول نفسه؛ بعد ما اتشال، ارتفاعه
    بيفضل صفر والمحتوى بيركب على القسم اللي بعده. هنا بنفعّل layout كل قسم
    وبنحسب ارتفاعه من عناصره، فالتراكب بيختفي.
    """
    for wrap in list(getattr(win, "nav_pages", {}).values()):
        body = getattr(wrap, "body", None)
        if body is None:
            continue
        try:
            lay = body.layout()
            if lay is None:
                continue
            # قاعدة واحدة لكل الأقسام: أي سكرول جوه القسم بيتفتح على قد محتواه
            # بالكامل وباره بيتقفل، فسكرول الصفحة يبقى السكرول الوحيد. قبل كده
            # كان فيه سقف 620 بيسيب محتوى أطول منه مقفول بلا بار.
            for _sc in body.findChildren(QScrollArea):
                try:
                    _b = _sc.widget()
                    if _b is None:
                        continue
                    _bl = _b.layout()
                    if _bl is not None:
                        _bl.activate()
                    _h = _b.sizeHint().height()
                    if _bl is not None:
                        _h = max(_h, _bl.sizeHint().height(), _bl.minimumSize().height())
                    if _h > 0:
                        _sc.setVerticalScrollBarPolicy(Qt.ScrollBarAlwaysOff)
                        _sc.setFixedHeight(int(_h) + 16)
                        # سكرول مقفول وباره مخفي معناه آخر صف مش بيتوصل: بنكبر
                        # الارتفاع بنفس فرق المحتوى لحد ما الفرق يبقى صفر
                        for _ in range(4):
                            _vb = _sc.verticalScrollBar()
                            _gap = int(_vb.maximum()) - int(_vb.minimum())
                            if _gap <= 0:
                                break
                            _sc.setFixedHeight(_sc.height() + _gap + 6)
                            if _bl is not None:
                                _bl.activate()
                except Exception:
                    continue
            for i in range(lay.count()):
                w = lay.itemAt(i).widget()
                if w is None:
                    continue
                wl = w.layout()
                if wl is None:
                    continue
                # السكرولات اللي جوه القسم بتتفتح على قد محتواها الحالي: الجدول
                # بيمتد مع سكرول الصفحة بدل ما يبقى صندوق بسكرول داخلي
                for _sc in w.findChildren(QScrollArea):
                    try:
                        _b = _sc.widget()
                        if _b is None:
                            continue
                        _bl = _b.layout()
                        _h = _b.sizeHint().height()
                        if _bl is not None:
                            _h = max(_h, _bl.sizeHint().height(), _bl.minimumSize().height())
                        if _h > 0:
                            _sc.setVerticalScrollBarPolicy(Qt.ScrollBarAlwaysOff)
                            _sc.setFixedHeight(int(_h) + 8)
                    except Exception:
                        continue
                wl.activate()
                inner = w.widget() if isinstance(w, QScrollArea) else None
                if inner is not None:
                    # الصفحة القديمة نفسها سكرول: ارتفاعها من محتواها مش من
                    # حجم السكرول، وإلا آخر صف بيتقطع
                    il = inner.layout()
                    h = max(inner.sizeHint().height(), inner.minimumSizeHint().height())
                    if il is not None:
                        h = max(h, il.sizeHint().height(), il.minimumSize().height())
                    # هامش صغير: آخر صف في الجدول كان بيتقطع بكام بكسل
                    h += 28
                else:
                    # +8 هامش صغير: زيادة كانت بتعمل فراغ ميت تحت كل قسم
                    h = max(wl.sizeHint().height(), wl.minimumSize().height()) + 8
                if h > 0:
                    # حد أدنى من sizeHint مش ارتفاع ثابت: القسم يكبر مع محتواه
                    # بدل ما يكبسه لما المحتوى يزيد بعد الحساب
                    w.setMaximumHeight(16777215)
                    w.setMinimumHeight(int(h))
            lay.activate()
            body.adjustSize()
            # الحارس الأخير: أي سكرول جوه الصفحة لسه عنده محتوى أطول من ارتفاعه
            # بياخد بار ظاهر (مسموح للسكرول إنه يتحرك) بدل ما يبقى مقفول
            # الكروت المتداخلة (مش أبناء مباشرين للـbody): حد أدنى من sizeHint
            # بتاع الـlayout، عشان القسم يكبر مع محتواه بدل ما يكبسه
            for _c in body.findChildren(QWidget):
                # 154: أي حاوية مسماة، مش الكروت بس. شريط الموديلات مثلاً حاوية
                # عادية وكان بيتقص 16 بكسل على ويندوز.
                # 160: أي حاوية ليها layout، مسماة أو لأ. على ويندوز فضل
                # specInner ناقص 6 بكسل وحاوية QWidget ناقص 11، والاتنين
                # كانوا بيتخطّوا هنا (spec بالاسم والحاوية من غير اسم).
                if _c.objectName() == "qt_scrollarea_viewport":
                    continue
                if not isinstance(_c, QFrame) and not _c.objectName() and _c.layout() is None:
                    continue
                _cl = _c.layout()
                if _cl is None:
                    continue
                _cl.activate()
                _need = max(_cl.sizeHint().height(), _cl.minimumSize().height(),
                            _c.sizeHint().height())
                if _need > _c.minimumHeight():
                    _c.setMaximumHeight(16777215)
                    _c.setMinimumHeight(int(_need))
            lay.activate()
            # بعد ما الكروت خدت حدها الأدنى: أي سكرول جوه الصفحة بيتظبط تاني
            # على المحتوى الجديد بدل ما يفضل على ارتفاع قديم
            for _sc3 in body.findChildren(QScrollArea):
                try:
                    _b3 = _sc3.widget()
                    if _b3 is None or _b3.layout() is None:
                        continue
                    _b3.layout().activate()
                    _need3 = max(_b3.layout().sizeHint().height(),
                                 _b3.layout().minimumSize().height(),
                                 _b3.sizeHint().height())
                    if _need3 > 0 and _sc3.height() < _need3 + 8:
                        _sc3.setFixedHeight(int(_need3) + 8)
                except Exception:
                    continue
            lay.activate()
            # إعادة حساب واحدة بعد ما المحتوى يستقر (محدودة: مرتين بالكتير)
            try:
                _bad = 0
                for _i in range(lay.count()):
                    _w = lay.itemAt(_i).widget()
                    if _w is None or _w.layout() is None:
                        continue
                    if _w.layout().sizeHint().height() - _w.height() > 3:
                        _bad += 1
                if _bad and int(getattr(win, "_fitRetry", 0)) < 2:
                    QTimer.singleShot(0, lambda: _fit_retry(win))
                else:
                    win._fitRetry = 0
            except Exception:
                pass
            for _sc2 in body.findChildren(QScrollArea):
                try:
                    _v2 = _sc2.verticalScrollBar()
                    if int(_v2.maximum()) > int(_v2.minimum()) and _sc2.verticalScrollBarPolicy() == Qt.ScrollBarAlwaysOff:
                        _sc2.setVerticalScrollBarPolicy(Qt.ScrollBarAsNeeded)
                except Exception:
                    continue
        except Exception:
            pass


def dedupe_project_pickers(wrap):
    """قايمة «اختار مشروع» مرة واحدة بس في الصفحة: أول واحدة تفضل والباقي بيتشال."""
    first = None
    for cb in wrap.findChildren(QComboBox):
        try:
            ph = cb.placeholderText()
        except Exception:
            continue
        if ph != "اختار مشروع":
            continue
        if first is None:
            first = cb
            continue
        cb.hide()


def make_section(page, sec_title=""):
    """الصفحة القديمة بتبقى قسم: عنوانها بيتشال، وارتفاعها على قد محتواها.

    السكرول الداخلي بيفضل مكانه بارتفاع محدود (قايمة اللوج مثلًا)، فاللي بيتحرك
    هو سكرول الصفحة بس، ومفيش سكرول جوه سكرول بيقطع المحتوى.
    """
    for lbl in page.findChildren(QLabel):
        if lbl.objectName() in ("pageTitle", "pageSub"):
            lbl.hide()
        elif sec_title and lbl.objectName() == "section" and lbl.text().strip() == sec_title.strip():
            # عنوان القسم موجود فوق أصلاً: مفيش داعي يتكتب مرتين
            lbl.hide()
    for sc in page.findChildren(QScrollArea):
        try:
            body = sc.widget()
            hint = body.sizeHint().height() if body is not None else 0
            if body is not None and body.layout() is not None:
                hint = max(int(hint), body.layout().minimumSize().height())
            # +8 هامش: آخر صف في الجدول كان بيتقطع
            sc.setFixedHeight(min(max(int(hint) + 8, 300), 620))
            sc.setFrameShape(QFrame.NoFrame)
        except Exception:
            continue
    if isinstance(page, QScrollArea):
        page.setVerticalScrollBarPolicy(Qt.ScrollBarAlwaysOff)
        page.setHorizontalScrollBarPolicy(Qt.ScrollBarAlwaysOff)
        page.setFrameShape(QFrame.NoFrame)
    page.setSizePolicy(QSizePolicy.Preferred, QSizePolicy.Fixed)
    lay = page.layout()
    if lay is not None:
        lay.setContentsMargins(0, 0, 0, 0)
        lay.setSpacing(10)
    return page


class SectionPage(QWidget):
    """صفحة من السبع: عنوان ثابت فوق، وتحته سكرول واحد فيه الأقسام.

    العنوان مايتحركش مع السكرول ومايتقصّش من فوق، والقفز على قسم بيحصل جوه
    مساحة الأقسام بس.
    """

    def __init__(self, title, sub=""):
        super().__init__()
        self.setLayoutDirection(Qt.RightToLeft)
        outer = QVBoxLayout(self)
        outer.setContentsMargins(0, 0, 0, 0)
        outer.setSpacing(0)
        head = QWidget()
        head.setObjectName("pageHead")
        try:
            head.setStyleSheet("background: transparent;")
        except Exception:
            pass
        hl = QVBoxLayout(head)
        hl.setContentsMargins(30, 24, 30, 6)
        hl.setSpacing(2)
        self.titleLbl = QLabel(title)
        self.titleLbl.setObjectName("pageTitle")
        hl.addWidget(self.titleLbl)
        self.subLbl = None
        if sub:
            self.subLbl = QLabel(sub)
            self.subLbl.setObjectName("pageSub")
            self.subLbl.setWordWrap(True)
            hl.addWidget(self.subLbl)
        outer.addWidget(head)
        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.scroll.setFrameShape(QFrame.NoFrame)
        # المحتوى مبيتقصّش أبدًا: لو الجدول أعرض من المساحة بيظهر سكرول أفقي واضح
        self.scroll.setHorizontalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        self.scroll.setVerticalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        self.scroll.setLayoutDirection(Qt.RightToLeft)
        body = QWidget()
        body.setObjectName("specInner")
        body.setLayoutDirection(Qt.RightToLeft)
        self.bodyLay = QVBoxLayout(body)
        self.bodyLay.setContentsMargins(30, 8, 30, 24)
        self.bodyLay.setSpacing(16)
        self.scroll.setWidget(body)
        # 213: السكرول مش محطة تركيز — كان بياخد وقفة من غير أي إشارة بصرية،
        # فالمستخدم يضغط Tab ومفيش حاجة بتتغير على الشاشة. التمرير بالعجلة ومسطرة
        # السكرول شغالين زي ما هما.
        self.scroll.setFocusPolicy(Qt.NoFocus)
        outer.addWidget(self.scroll, 1)
        self.body = body
        self.sections = {}

    def add_section(self, title, sub, widget):
        head = QWidget()
        head.setStyleSheet("background: transparent;")
        hl = QVBoxLayout(head)
        hl.setContentsMargins(0, 8, 0, 0)
        hl.setSpacing(2)
        t = QLabel(title)
        t.setObjectName("section")
        hl.addWidget(t)
        if sub:
            d = QLabel(sub)
            d.setObjectName("projMeta")
            d.setWordWrap(True)
            hl.addWidget(d)
        self.bodyLay.addWidget(head)
        self.bodyLay.addWidget(widget)
        self.sections[title] = widget

    def finish(self):
        self.bodyLay.addStretch(1)


class EmptyState(QFrame):
    """حالة فاضية مصممة: عنوان + سطر واحد يقول تعمل إيه + زرار أساسي واحد.

    مكان واحد لكل الصفحات بدل سطر رمادي في الكورنر، وشكل واحد بيتكرر فيبقى
    مفهوم من أول مرة.
    """

    def __init__(self, title, line, btn_text=None, on_click=None):
        super().__init__()
        self.setObjectName("emptyCard")
        # عرض واحد لكل الحالات الفاضية في كل الصفحات، عشان الشكل يبقى متسق
        self.setMaximumWidth(560)
        lay = QVBoxLayout(self)
        lay.setContentsMargins(26, 24, 26, 24)
        lay.setSpacing(10)
        t = QLabel(title)
        t.setObjectName("emptyTitle")
        t.setAlignment(Qt.AlignCenter)
        t.setWordWrap(True)
        lay.addWidget(t)
        if line:
            l = QLabel(line)
            l.setObjectName("emptySub")
            l.setAlignment(Qt.AlignCenter)
            l.setWordWrap(True)
            lay.addWidget(l)
        self.btn = None
        if btn_text:
            self.btn = QPushButton(btn_text)
            # الزرار اللي جوه كارت الحالة الفاضية بإطار مش أساسي: الأساسي واحد
            # بس في شريط القسم، وده بيخلي الشكل أهدى وأوضح
            self.btn.setObjectName("ghostBtn")
            self.btn.setAccessibleName(" ".join(btn_text.split()))
            if on_click is not None:
                self.btn.clicked.connect(lambda: on_click())
            lay.addWidget(self.btn, 0, Qt.AlignHCenter)
        self._wrapLbls = [w for w in (t, l if line else None) if w is not None]

    def resizeEvent(self, e):
        """النص الملتف لازم يقول ارتفاعه الحقيقي، وإلا آخر سطر بيتقطع."""
        super().resizeEvent(e)
        for w in getattr(self, "_wrapLbls", []):
            try:
                h = w.heightForWidth(max(1, w.width()))
                if h > w.minimumHeight():
                    w.setMinimumHeight(h)
            except Exception:
                continue


def empty_state(lay, title, line="", btn_text=None, on_click=None):
    """حالة فاضية في نص المساحة: بيتحط فوق وفوقه فراغ، فاللي تحته فراغ تاني."""
    card = EmptyState(title, line, btn_text, on_click)
    lay.insertWidget(0, card, 0, Qt.AlignHCenter)
    return card


def empty_block(lay, title, line="", btn_text=None, on_click=None):
    """نفس الحالة الفاضية من غير كارت، جوه كارت موجود أصلاً.

    من غير stretch: الفراغ الكبير فوق النص كان بيعمل مسافة ميتة في كل صفحة.
    """

    t = QLabel(title)
    t.setObjectName("emptyTitle")
    t.setAlignment(Qt.AlignCenter)
    t.setWordWrap(True)
    lay.insertWidget(1, t)
    n = 2
    if line:
        l = QLabel(line)
        l.setObjectName("emptySub")
        l.setAlignment(Qt.AlignCenter)
        l.setWordWrap(True)
        lay.insertWidget(n, l)
        n += 1
    if btn_text:
        b = QPushButton(btn_text)
        # بإطار مش أساسي: الأساسي واحد بس في شريط القسم
        b.setObjectName("ghostBtn")
        b.setAccessibleName(" ".join(btn_text.split()))
        if on_click is not None:
            b.clicked.connect(lambda: on_click())
        lay.insertWidget(n, b, 0, Qt.AlignHCenter)
    return t


# 202 (بند 55): حركة خفيفة في الانتقالات ومؤشر شغل، وبتقف بالكامل لما النظام يطلب
# تقليل الحركة.
MOTION_MS = 180          # مدة انتقال الصفحة
MOTION_PULSE_MS = 900    # دورة نبضة مؤشر الشغل


def reduce_motion():
    """«تقليل الحركة»: متغير البيئة، أو إعداد النظام اللي Qt بيوصّله.

    الترتيب: ZAYNOX_REDUCE_MOTION (1/true/yes) بيغلب أي حاجة، وبعده سؤال Qt عن
    تأثيرات الرسوم. اللي بيقرأ الخاصية دي بس هو اللي بيحرّك حاجة في الواجهة.
    """
    v = str(os.environ.get("ZAYNOX_REDUCE_MOTION", "")).strip().lower()
    if v in ("1", "true", "yes", "on"):
        return True
    try:
        # offscreen/minimal مش منصة سطح مكتب حقيقية: Qt بيقفل فيها كل التأثيرات
        # افتراضيًا، وده مش طلب من المستخدم، فمش بنعتبره «تقليل حركة».
        if QApplication.platformName() in ("offscreen", "minimal"):
            return False
        return not QApplication.isEffectEnabled(Qt.UI_AnimateCombo)
    except Exception:
        return False


def motion_ms(ms):
    """مدة الحركة الفعلية: صفر لما تقليل الحركة مطلوب."""
    return 0 if reduce_motion() else int(ms)


def fade_in(w, ms=MOTION_MS):
    """تلاشي خفيف للصفحة اللي بتتفتح. بيرجّع الأنيميشن أو None لو الحركة متقفلة."""
    dur = motion_ms(ms)
    if w is None or dur <= 0:
        try:
            if w is not None:
                w.setGraphicsEffect(None)
        except Exception:
            pass
        return None
    try:
        eff = QGraphicsOpacityEffect(w)
        w.setGraphicsEffect(eff)
        a = QPropertyAnimation(eff, b"opacity", w)
        a.setDuration(dur)
        a.setStartValue(0.0)
        a.setEndValue(1.0)
        a.setEasingCurve(QEasingCurve.OutCubic)
        a.finished.connect(lambda: _clear_effect(w))
        a.start()
        return a
    except Exception:
        return None


def pulse(w, ms=MOTION_PULSE_MS, loops=3):
    """نبضة مؤشر شغل: شفافية بتتردد، وبتقف خالص مع «تقليل الحركة»."""
    dur = motion_ms(ms)
    if w is None or dur <= 0:
        return None
    try:
        eff = QGraphicsOpacityEffect(w)
        w.setGraphicsEffect(eff)
        a = QPropertyAnimation(eff, b"opacity", w)
        a.setDuration(dur)
        a.setStartValue(1.0)
        a.setKeyValueAt(0.5, 0.45)
        a.setEndValue(1.0)
        a.setLoopCount(int(loops))
        a.finished.connect(lambda: _clear_effect(w))
        a.start()
        return a
    except Exception:
        return None


def _clear_effect(w):
    try:
        w.setGraphicsEffect(None)
    except Exception:
        pass


def sug_status_ar(st):
    """202: حالة الاقتراح بالعربي، نفس الترجمة في الرئيسية وصفحة الموديلات."""
    _st = str(st or "")
    return {"ok": "متظبط", "ready": "متظبط", "installed": "متظبط", "missing": "مش متظبط",
            "not_installed": "مش متظبط", "idle": "مستني", "done": "خلص",
            "failed": "فشل", "error": "خطأ"}.get(_st, _st)


class HomePage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(14)

        t = QLabel("أهلاً بيك")
        t.setObjectName("pageTitle")
        s = QLabel("دي لوحة المتابعة بتاعتك")
        s.setObjectName("pageSub")
        lay.addWidget(t)
        lay.addWidget(s)
        lay.addSpacing(6)

        row = QHBoxLayout()
        row.setSpacing(12)
        self.chips = {}
        for key, lbl in (("status", "الحالة"), ("version", "الإصدار"),
                         ("projects", "المشاريع"), ("done", "المهام المنجزة")):
            chip = QFrame()
            chip.setObjectName("chip")
            cl = QVBoxLayout(chip)
            cl.setContentsMargins(16, 12, 16, 12)
            cl.setSpacing(8)
            v = QLabel("—")
            v.setObjectName("chipVal")
            l = QLabel(lbl)
            l.setObjectName("chipLbl")
            cl.addWidget(v)
            cl.addWidget(l)
            row.addWidget(chip, 1)
            self.chips[key] = v
        lay.addLayout(row)
        # ملاحظة الحالة سطر تحت الشرائح: الشريحة كلمة قصيرة، والشرح بيتكتب هنا.
        # قبل كده الشرح الطويل كان بيتحط جوه الشريحة فيطلع منها ويتراكب مع اللي جنبها.
        self.noteLbl = QLabel("")
        self.noteLbl.setObjectName("projMeta")
        self.noteLbl.setWordWrap(True)
        self.noteLbl.setMinimumWidth(1)
        self.noteLbl.hide()
        lay.addWidget(self.noteLbl)
        lay.addSpacing(8)

        head = QHBoxLayout()
        sec = QLabel("المشاريع")
        sec.setObjectName("section")
        head.addWidget(sec)
        self.newBtn = QPushButton("مشروع جديد +")
        self.newBtn.setObjectName("primaryBtn")
        # الزرار الأساسي على اليمين زي باقي الصفحات، والفراغ بعده
        head.addWidget(self.newBtn)
        # 158 / 156 / 160: استيراد فولدر، مقارنة مشروعين، وأفكار — كلهم على الرئيسية
        self.impBtn = QPushButton("استورد فولدر")
        self.impBtn.setObjectName("ghostBtn")
        self.impBtn.setToolTip("تستورد فولدر موجود على جهازك كمشروع (ملفات المفاتيح ومجلدات البناء مابتتستوردش)")
        head.addWidget(self.impBtn)
        self.cmpBtn = QPushButton("قارن مشروعين")
        self.cmpBtn.setObjectName("ghostBtn")
        self.cmpBtn.setToolTip("مقارنة أرقام التشغيل بين مشروعين")
        head.addWidget(self.cmpBtn)
        self.ideaBtn = QPushButton("اقترح أفكار")
        self.ideaBtn.setObjectName("ghostBtn")
        self.ideaBtn.setToolTip("أفكار مشاريع من الموديل المجاني — مكالمة واحدة، ومفيش حفظ تلقائي")
        head.addWidget(self.ideaBtn)
        head.addStretch(1)
        lay.addLayout(head)

        # 202 (بند 189): «ناقصك إيه» — نفس اقتراحات صفحة الموديلات، على الرئيسية.
        # الكارت بيتخبى لو مفيش اقتراحات، فمابياخدش مساحة من غير سبب.
        self.sugCard = QFrame()
        # 213: ممنوع كارت جوه كارت. الصفحة نفسها جوه كارت القسم، فالبلوك ده مسطح
        # وبيفصل بعنوانه وبمسافة، مش بإطار تاني حواليه.
        self.sugCard.setObjectName("flatBlock")
        self.sugCard.setStyleSheet("QFrame#flatBlock{background: transparent; border: none;}")
        self.sugLay = QVBoxLayout(self.sugCard)
        self.sugLay.setContentsMargins(16, 16, 16, 16)
        self.sugLay.setSpacing(8)
        self.sugTitle = QLabel("ناقصك إيه")
        self.sugTitle.setObjectName("cardTitle")
        self.sugLay.addWidget(self.sugTitle)
        self.sugRows = QWidget()
        self.sugRowsLay = QVBoxLayout(self.sugRows)
        self.sugRowsLay.setContentsMargins(0, 0, 0, 0)
        self.sugRowsLay.setSpacing(8)
        self.sugLay.addWidget(self.sugRows)
        self.sugGo = QPushButton("افتح صفحة الموديلات")
        self.sugGo.setObjectName("ghostBtn")
        self.sugLay.addWidget(self.sugGo)
        self.sugCard.hide()
        lay.addWidget(self.sugCard)

        self.msg = QLabel("")
        self.msg.setObjectName("projMeta")
        self.msg.setWordWrap(True)
        self.msg.setMinimumWidth(1)
        lay.addWidget(self.msg)

        # القايمة نفسها مش سكرول لوحدها: الصفحة كلها بتتسكرول مرة واحدة،
        # وإلا بيبقى فيه شريطين تمرير جنب بعض
        self.listBox = QWidget()
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(10)
        self.listLay.addStretch(1)
        lay.addWidget(self.listBox, 1)

        # 145: قيمة الشغل بالفلوس — تقدير معلن، مش فاتورة
        self.costCard = QFrame()
        self.costCard.setObjectName("card")
        _cl = QVBoxLayout(self.costCard)
        _cl.setContentsMargins(16, 16, 16, 16)
        _cl.setSpacing(4)
        _ct = QLabel("قيمة الشغل بالفلوس")
        _ct.setObjectName("cardTitle")
        _cl.addWidget(_ct)
        self.costVal = QLabel("—")
        self.costVal.setObjectName("chipVal")
        _cl.addWidget(self.costVal)
        self.costNote = QLabel("تقدير من اللوجات، مش فاتورة")
        self.costNote.setObjectName("projMeta")
        self.costNote.setWordWrap(True)
        self.costNote.setMinimumWidth(1)
        _cl.addWidget(self.costNote)
        lay.addWidget(self.costCard)

        # 167: كارت الإنتاجية تحت قايمة المشاريع، من /api/d/productivity
        self.prodCard = QFrame()
        self.prodCard.setObjectName("card")
        _pl = QVBoxLayout(self.prodCard)
        _pl.setContentsMargins(16, 16, 16, 16)
        _pl.setSpacing(8)
        _pt = QLabel("إنتاجيتك عبر الزمن")
        _pt.setObjectName("cardTitle")
        _pl.addWidget(_pt)
        self.prodSub = QLabel("أرقام من لوجات الطلبات الحقيقية")
        self.prodSub.setObjectName("projMeta")
        self.prodSub.setWordWrap(True)
        self.prodSub.setMinimumWidth(1)
        _pl.addWidget(self.prodSub)
        self.prodBody = QVBoxLayout()
        self.prodBody.setSpacing(4)
        _pl.addLayout(self.prodBody)
        lay.addWidget(self.prodCard)

        self.on_open = None
        self.on_create = None
        self.on_import = None
        self.on_clone = None
        self.on_compare = None
        self.on_ideas = None
        self.newBtn.clicked.connect(self._create)
        self.impBtn.clicked.connect(lambda: self.on_import and self.on_import())
        self.cmpBtn.clicked.connect(lambda: self.on_compare and self.on_compare())
        self.ideaBtn.clicked.connect(lambda: self.on_ideas and self.on_ideas())

    def _create(self):
        if self.on_create:
            self.on_create()

    def render_cost(self, cost):
        """145: قيمة الشغل تقديريًا — الرقم من السيرفر، والافتراضات مكتوبة جنبه."""
        cost = cost or {}
        tot = cost.get("total") or {}
        if not cost.get("models"):
            self.costVal.setText("—")
            self.costNote.setText(cost.get("hint") or "مفيش طلبات في اللوجات للفترة دي لسه.")
            return
        usd = float(tot.get("est_usd") or 0)
        # رقم الطلبات على الصفحة واحد بس (كارت الإنتاجية)، عشان رقمين مختلفين
        # لنفس الكلمة يبانوا تناقض. التكلفة تقدير بالدولار وافتراضاته مكتوبة.
        self.costVal.setText("%.2f دولار تقديري · %s tokens" % (usd, "{:,}".format(int(tot.get("est_tokens") or 0))))
        a = cost.get("assumptions") or {}
        self.costNote.setText("%s الافتراضات: %s token داخل و%s خارج للطلب، بسعر %s و%s دولار لكل مليون." % (
            cost.get("note") or "", a.get("AvgIn") or a.get("avg_in") or "—", a.get("AvgOut") or a.get("avg_out") or "—",
            a.get("PriceIn") or a.get("price_in") or "—", a.get("PriceOut") or a.get("price_out") or "—"))

    def render_productivity(self, prod):
        """167: لوحة الإنتاجية — عمود لكل يوم، والأرقام من السيرفر مش من تقدير."""
        while self.prodBody.count():
            it = self.prodBody.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.deleteLater()
        days = (prod or {}).get("days") or []
        if not days:
            self.prodSub.setText((prod or {}).get("note") or "مفيش أرقام لسه. أول ما الموديل يشتغل هتظهر هنا.")
            return
        mx = max([int(d.get("requests") or 0) for d in days] or [0]) or 1
        tot = sum(int(d.get("requests") or 0) for d in days)
        self.prodSub.setText("آخر %d يوم · %d طلب · من لوجات الطلبات الحقيقية" % (len(days), tot))
        for d in days:
            row = QWidget()
            rl = QHBoxLayout(row)
            rl.setContentsMargins(0, 0, 0, 0)
            rl.setSpacing(8)
            dl = QLabel(str(d.get("day") or ""))
            dl.setObjectName("projMeta")
            dl.setMinimumWidth(86)
            rl.addWidget(dl)
            bar = QFrame()
            bar.setFixedHeight(12)
            bar.setStyleSheet("QFrame{background:#4a7dff;border-radius:3px;}")
            bar.setFixedWidth(max(3, int(200 * (int(d.get("requests") or 0) / mx))))
            rl.addWidget(bar)
            rl.addStretch(1)
            cnt = QLabel("%d طلب · %d فشل · %s" % (int(d.get("requests") or 0), int(d.get("failed") or 0),
                                                    d.get("busiest_hour") or d.get("busiest") or "—"))
            cnt.setObjectName("projMeta")
            rl.addWidget(cnt)
            self.prodBody.addWidget(row)

    def render_suggest(self, items):
        """202: بيرسم «ناقصك إيه» من نفس قايمة /api/suggest اللي صفحة الموديلات بتعرضها."""
        while self.sugRowsLay.count():
            it = self.sugRowsLay.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.setParent(None)
                w.deleteLater()
        items = list(items or [])[:4]
        self.sugCard.setVisible(bool(items))
        if not items:
            return
        for it in items:
            row = QWidget()
            # 213: الصف مابيتوسّعش رأسيًا — كان بياخد مساحة الصفحة الفاضية والكلام
            # بيتفرّق بمسافات كبيرة بين السطور.
            row.setSizePolicy(QSizePolicy.Preferred, QSizePolicy.Maximum)
            rl = QHBoxLayout(row)
            rl.setContentsMargins(0, 0, 0, 0)
            rl.setSpacing(8)
            col = QVBoxLayout()
            col.setSpacing(2)
            nm = QLabel(str(it.get("name", "")) + "  ·  " + str(it.get("kind", "")))
            nm.setObjectName("cellText")
            nm.setWordWrap(True)
            nm.setMinimumWidth(240)
            col.addWidget(nm)
            if it.get("how"):
                hw = QLabel(str(it["how"]))
                hw.setObjectName("projMeta")
                hw.setWordWrap(True)
                hw.setMinimumWidth(1)
                hw.setMinimumWidth(240)
                col.addWidget(hw)
            st = sug_status_ar(it.get("status"))
            # 213: الشارة كانت بتاخد نص طويل فتنضغط في عمود رأسي والكلام يتقطع.
            # الشارة كلمة قصيرة، والنص الكامل سطر في العمود اللي بيلف.
            if st:
                stl = QLabel(st)
                stl.setObjectName("projMeta")
                stl.setWordWrap(True)
                stl.setMinimumWidth(1)
                stl.setMinimumWidth(240)
                col.addWidget(stl)
            col.addStretch(1)
            rl.addLayout(col, 1)
            rl.addWidget(Pill("متظبط" if st == "متظبط" else "ناقص",
                              "ok" if st == "متظبط" else "warn"), 0, Qt.AlignTop)
            self.sugRowsLay.addWidget(row)
        self.sugRowsLay.addStretch(1)

    def render(self, projects, online, version, note=""):
        # D08: الحالة عربي بس، من غير الكلمة الإنجليزية جنبها
        # الشريحة كلمة واحدة قصيرة بس؛ الشرح كله في السطر اللي تحتها
        short = "شغال" if online else ("بيجهز" if "بيجهز" in (note or "") else "واقف")
        self.chips["status"].setText(short)
        self.noteLbl.setText(note or "")
        self.noteLbl.setVisible(bool((note or "").strip()))
        self.chips["version"].setText(version or "—")
        self.chips["projects"].setText(str(len(projects)))
        acc = sum(p.get("accepted", 0) for p in projects)
        tot = sum(p.get("total", 0) for p in projects)
        self.chips["done"].setText(f"{acc}/{tot}")
        # 202 (بند 55): مؤشر شغل حي — نبضة على شريحة الحالة طول ما فيه مشروع شغال
        running = any(str(p.get("status", "")) in ("running", "working") for p in projects)
        if running:
            self._pulse_anim = pulse(self.chips["status"])
        else:
            self._pulse_anim = None
            try:
                self.chips["status"].setGraphicsEffect(None)
            except Exception:
                pass

        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()

        if not projects:
            # D17: المستخدم الجديد لازم يعرف إن الشركة محتاجة مفتاح API قبل أي حاجة
            empty_state(self.listLay, "لسه مفيش مشاريع",
                        "دوس «مشروع جديد» أو ابعت رسالة في الشات، وأول مشروع هيظهر هنا. "
                        "ولو لسه ماعندكش مفتاح API ضيفه من صفحة الموديلات، من غيره الشركة مش هتقدر ترد.")
            return

        for i, p in enumerate(projects):
            card = QFrame()
            card.setObjectName("card")
            cl = QVBoxLayout(card)
            cl.setContentsMargins(16, 16, 16, 16)
            cl.setSpacing(8)
            top = QHBoxLayout()
            name = QLabel(p.get("name", ""))
            name.setObjectName("projName")
            top.addWidget(name)
            top.addStretch(1)
            st = p.get("status", "idle")
            kind = "ok" if st in ("running", "working", "done") else ("warn" if st in ("idle", "pending", "waiting") else "err")
            # D08: الشارة كانت بتكتب «مستني idle» — عربي وجنبه الحالة الخام بالإنجليزي.
            # الحالة عربي بس، وكل حالات السيرفر لها مقابل عربي.
            ar = {"running": "شغال", "working": "شغال", "done": "خلص", "idle": "مستني", "pending": "مستني",
                  "waiting": "مستني", "failed": "فشل", "error": "خطأ", "stopped": "متوقف",
                  "paused": "واقف مؤقت", "blocked": "معلّق محتاج قرار"}.get(st, "حالة غير معروفة")
            top.addWidget(Pill(ar, kind))
            if p.get("spec"):
                top.addWidget(Pill("SPEC جاهزة" if p.get("approved") else "SPEC مستنية موافقتك", "ok" if p.get("approved") else "warn"))
            cl.addLayout(top)
            barRow = QHBoxLayout()
            barRow.setSpacing(10)
            tot = p.get("total", 0)
            pct = QLabel(f"{p.get('accepted', 0)}/{tot}")
            pct.setObjectName("projMeta")
            pct.setFixedWidth(44)
            bar = QProgressBar()
            bar.setRange(0, max(tot, 1))
            bar.setValue(p.get("accepted", 0))
            bar.setTextVisible(False)
            barRow.addWidget(pct)
            barRow.addWidget(bar, 1)
            cl.addLayout(barRow)
            meta = QLabel("دوس عشان تفتح الشات بتاع المشروع")
            meta.setObjectName("projMeta")
            cl.addWidget(meta)
            # 181: نسخة من المشروع باسم تاني
            actRow = QHBoxLayout()
            actRow.setSpacing(8)
            cloneB = QPushButton("انسخ")
            cloneB.setObjectName("ghostBtn")
            cloneB.setToolTip("نسخة كاملة من المشروع باسم تاني")
            cloneB.clicked.connect(lambda _=False, n=p.get("name", ""): self.on_clone and self.on_clone(n))
            actRow.addWidget(cloneB)
            actRow.addStretch(1)
            cl.addLayout(actRow)
            card.mouseReleaseEvent = lambda _e, n=p.get("name", ""): self.on_open and self.on_open(n)
            self.listLay.insertWidget(i, card)


class WrapRow(QWidget):
    """صف أزرار بيلف لسطر تحت التاني لما العرض ما يكفيش.

    152: صف «احفظ وافحص دلوقتي / ارجع للنسخة القديمة / نزّل تقرير التشخيص»
    أدنى عرض ليه 507 بكسل، فكان بيكبّر محتوى صفحة الإعدادات عن الـviewport عند
    860×560. بدل ما الأزرار تتقص، بتترتب تحت بعض.
    """

    def __init__(self, spacing=10, parent=None):
        super().__init__(parent)
        self._spacing = spacing
        self._items = []
        self._grid = QGridLayout(self)
        self._grid.setContentsMargins(0, 0, 0, 0)
        self._grid.setSpacing(spacing)
        self._vertical = None

    def addWidget(self, w, *a):
        self._items.append(w)
        self._grid.addWidget(w, 0, len(self._items))
        return w

    def addStretch(self, *a):
        return None

    def clear(self):
        """بيشيل كل العناصر من الشبكة والقايمة (الصف بيتبني من جديد كل رندر)."""
        for w in list(self._items):
            try:
                self._grid.removeWidget(w)
            except Exception:
                pass
        self._items = []
        self._vertical = None

    def _visible(self):
        return [w for w in self._items if not w.isHidden()]

    def _need(self):
        # 154: اللف بيتقرر بالحد الأدنى للعرض بتاع كل عنصر، مش بالحجم المريح
        # (sizeHint). الحجم المريح بيسيب الأزرار تتضغط تحت أدنى عرضها وتطلع
        # بره الصفحة، وده اللي عمل زرار «ضيف حساب +» على x=-16 على ويندوز.
        vis = self._visible()
        if not vis:
            return 0
        return sum(max(w.minimumWidth(), w.minimumSizeHint().width())
                   for w in vis) + self._spacing * (len(vis) - 1)

    def _reflow(self):
        vis = self._visible()
        vert = self._need() > max(self.width(), 1)
        if vert == self._vertical:
            return
        self._vertical = vert
        for w in self._items:
            try:
                self._grid.removeWidget(w)
            except Exception:
                pass
        for i, w in enumerate(vis):
            if vert:
                self._grid.addWidget(w, i, 0, Qt.AlignRight)
            else:
                self._grid.addWidget(w, 0, i)
        # 162: العناصر بتترص على حد الصف اليمين (بداية القراءة في RTL)، والفراغ
        # بيبقى على الشمال. قبل كده كان العكس: الفراغ يمين والعناصر على الشمال،
        # فلما محتوى الصفحة يبقى أعرض من الـviewport بـ16 بكسل كان أول زرار يطلع
        # على x=-16 على ويندوز وهو مش شايفه حد.
        for c in range(0, len(self._items) + 2):
            self._grid.setColumnStretch(c, 1 if (not vert and c == len(vis)) else 0)

    def minimumSizeHint(self):
        # الصف لازم يقدر يضيق، وإلا الـlayout بيفرض عليه عرض الأزرار كلها مع بعض
        # وبعدين مفيش لف. الارتفاع بييجي من الـgrid نفسه.
        vis = self._visible()
        if not vis:
            return QSize(0, 0)
        return QSize(max(w.minimumSizeHint().width() for w in vis),
                     max(w.minimumSizeHint().height() for w in vis))

    def showEvent(self, e):
        super().showEvent(e)
        QTimer.singleShot(0, self._reflow)

    def resizeEvent(self, e):
        super().resizeEvent(e)
        self._reflow()


class ChatPage(QWidget):
    def __init__(self):
        super().__init__()
        # تصميم (ب): عمود الشات + لوحة سياق المشروع على الجنب (بتختفي تحت 1000 بكسل)
        outer = QHBoxLayout(self)
        outer.setContentsMargins(0, 0, 0, 0)
        outer.setSpacing(0)
        mainCol = QWidget()
        outer.addWidget(mainCol, 1)
        lay = QVBoxLayout(mainCol)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("الشات")
        t.setObjectName("pageTitle")
        # العنوان على الشمال زي الست صفحات التانية: الفراغ الأول وبعده العنوان
        head.addStretch(1)
        head.addWidget(t)
        sub = QLabel("كلم الشركة مباشرة")
        sub.setObjectName("pageSub")
        sub.setWordWrap(True)
        ctl = QHBoxLayout()
        ctl.setSpacing(8)
        ctl.addStretch(1)
        self.searchIn = QLineEdit()
        self.searchIn.setPlaceholderText("دوّر في المحادثة…")
        self.searchIn.setAccessibleName("البحث في المحادثة")
        self.searchIn.setMinimumWidth(120)
        self.searchIn.textChanged.connect(self._research)
        ctl.addWidget(self.searchIn)
        expBtn = QPushButton("صدّر المحادثة")
        expBtn.setObjectName("ghostBtn")
        # الزرار ده بيكتب نتيجته بنفسه (مكان الملف أو سبب الفشل) في سطر الصفحة،
        # فسطر «جاري التنفيذ» بتاع الغلاف كان بيقعد جنبها ويقول حاجتين متضادتين
        expBtn.setProperty("zxSelfStatus", True)
        expBtn.clicked.connect(lambda: self.on_export and self.on_export())
        ctl.addWidget(expBtn)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        ctl.addWidget(self.projBox)
        lay.addLayout(head)
        sub.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
        lay.addWidget(sub)   # العنوان الفرعي تحت العنوان، زي باقي الصفحات
        lay.addLayout(ctl)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.msgBox = QWidget()
        self.msgLay = QVBoxLayout(self.msgBox)
        self.msgLay.setContentsMargins(2, 6, 2, 6)
        self.msgLay.setSpacing(10)
        self.msgLay.addStretch(1)
        self.scroll.setWidget(self.msgBox)
        lay.addWidget(self.scroll, 1)

        comp = QFrame()
        comp.setObjectName("composer")
        cvl = QVBoxLayout(comp)
        cvl.setContentsMargins(8, 8, 8, 8)
        cvl.setSpacing(4)
        rateRow = QHBoxLayout()
        rateRow.setSpacing(8)
        rlbl = QLabel("قيّم آخر رد:")
        rlbl.setObjectName("projMeta")
        self.rateLbl = rlbl
        self.rateBox = QComboBox()
        self.rateBox.addItems(["5", "4", "3", "2", "1"])
        self.rateBox.setFixedWidth(56)
        self.rateNote = QLineEdit()
        self.rateNote.setPlaceholderText("ملاحظة (اختياري)…")
        self.rateBtn = QPushButton("سجّل التقييم")
        self.rateBtn.setObjectName("ghostBtn")
        self.rateMsg = QLabel("")
        self.rateMsg.setObjectName("projMeta")
        # سطر الحالة كان بيتقطع في نص الكلمة (عرضه 206 والنص محتاج 969)، فالنص
        # بيتلف بدل ما يتقص، والارتفاع بيتظبط لوحده.
        self.rateMsg.setWordWrap(True)
        self.rateMsg.setMinimumHeight(18)
        rateRow.addWidget(rlbl)
        rateRow.addWidget(self.rateBox)
        rateRow.addWidget(self.rateNote, 1)
        rateRow.addWidget(self.rateBtn)
        cvl.addLayout(rateRow)
        # 202 (بند 47 و122): فحص الرد اللي قدامك من جوه الشات، مش أداة مدفونة في العدّة
        checkRow = QHBoxLayout()
        checkRow.setSpacing(8)
        self.srcBtn = QPushButton("افحص المصادر واللينكات")
        self.srcBtn.setObjectName("ghostBtn")
        self.srcBtn.setToolTip("بيقرا اللينكات اللي في آخر رد وبيقول كل واحد بيفتح ولا لأ، وكل جملة مصدرها إيه")
        self.srcBtn.clicked.connect(lambda: self._check_reply("sources"))
        self.hallBtn = QPushButton("كشف الهلوسة")
        self.hallBtn.setObjectName("ghostBtn")
        self.hallBtn.setToolTip("بيقارن مسارات الملفات وأسماء الحزم اللي في آخر رد بالمشروع الفعلي")
        self.hallBtn.clicked.connect(lambda: self._check_reply("halluc"))
        checkRow.addWidget(self.srcBtn)
        checkRow.addWidget(self.hallBtn)
        checkRow.addStretch(1)
        cvl.addLayout(checkRow)
        # 202: كل سطر لابل لوحده. لابل واحد متعدد السطور جوه الصف ده كان بيطلع
        # ارتفاعه أصغر من نصه، فالسطور تتراكب فوق بعضها.
        self.checkMsg = QWidget()
        self.checkLay = QVBoxLayout(self.checkMsg)
        self.checkLay.setContentsMargins(0, 0, 0, 0)
        self.checkLay.setSpacing(2)
        self.checkMsg.hide()
        cvl.addWidget(self.checkMsg)
        self._last_check = ""
        # سطر الحالة تحت السطر ده، مش جواه: لما كان جواه كان بيزنق «قيّم آخر رد»
        # لحد ما الكلمة تتقص عند حد الكارت.
        cvl.addWidget(self.rateMsg)
        # 12: مكان واحد ثابت للأخطاء والحالة، تحت خانة الكتابة. الـplaceholder للـhint بس،
        # لأن أي نص فيه بيختفي أول ما المستخدم يكتب حرف.
        self.errLine = QLabel("")
        self.errLine.setObjectName("composerStatus")
        self.errLine.setWordWrap(True)
        # الرسالة الطويلة كانت بتفضل سطر واحد وتعمل سكرول أفقي، فآخر السبب
        # والخطوة الجاية كانوا بره الشاشة. السياسة دي بتخليها تلف على عرض المكان.
        self.errLine.setMinimumWidth(1)
        self.errLine.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        self.errLine.hide()
        cvl.addWidget(self.errLine)

        cl = QHBoxLayout()
        cl.setSpacing(8)
        self.input = QLineEdit()
        self.input.setObjectName("composerInput")
        self.input.setPlaceholderText("اكتب رسالتك هنا…")
        self.input.returnPressed.connect(self._send)
        # 20: الزرار كان سهم لوحده من غير كلمة ولا tooltip. الكلمة والتلميح بيقولوا وظيفته
        # والاختصار، والاسم المقروء بيساعد قارئ الشاشة.
        send = QPushButton("ابعت")
        send.setObjectName("sendBtn")
        send.setToolTip("ابعت الرسالة (Enter)")
        send.setAccessibleName("ابعت الرسالة")
        send.setMinimumWidth(send.fontMetrics().horizontalAdvance("ابعت") + 34)
        send.clicked.connect(self._send)
        # 144: زرار المايك ظاهر دايماً، ولو الميزة مش مدعومة في النافذة الأصلية بيقولها
        # بصراحة بدل ما يختفي
        # الرمز (emoji) مش موجود في خط ويندوز، فكان بيطلع مربع فاضي — كلمة لوحدها أوضح
        self.micBtn = QPushButton("مايك")
        self.micBtn.setObjectName("ghostBtn")
        self.micBtn.setFixedWidth(78)
        self.micBtn.setToolTip("كلام بصوتك — لو الميزة مش مدعومة هنا هيقولك")
        self.micBtn.clicked.connect(self.mic_press)
        cl.addWidget(self.input, 1)
        cl.addWidget(self.micBtn)
        self._audio_src = None
        self._audio_io = None
        self._audio_buf = bytearray()
        self._pending = None
        cl.addWidget(send)
        cvl.addLayout(cl)
        lay.addWidget(comp)

        self._build_context()
        # لوحة السياق كانت لازقة في حد الشاشة من الشمال ومن فوق
        ctxWrap = QWidget()
        ctxWrap.setStyleSheet("background: transparent;")
        cwl = QVBoxLayout(ctxWrap)
        cwl.setContentsMargins(24, 22, 0, 22)
        cwl.setSpacing(0)
        cwl.addWidget(self.ctx)
        outer.addWidget(ctxWrap)

        self.on_send = None
        self.on_rate = None
        self.rateBtn.clicked.connect(lambda: self.on_rate and self.on_rate(int(self.rateBox.currentText()), self.rateNote.text().strip()))
        self.on_project = None
        self.on_export = None
        self._all_msgs = []
        self.on_speak = None
        self.on_branch = None
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def _build_context(self):
        """لوحة سياق المشروع: المرحلة، آخر فحص، المهام المفتوحة، وملفات المشروع.

        كل قيمة فيها جاية من نفس اللي الصفحات التانية بتقراه — مفيش رقم بيتحسب هنا.
        """
        self.ctx = QFrame()
        self.ctx.setObjectName("card")
        self.ctx.setFixedWidth(252)
        v = QVBoxLayout(self.ctx)
        v.setContentsMargins(16, 14, 16, 14)
        v.setSpacing(8)
        t = QLabel("سياق المشروع")
        t.setObjectName("cardTitle")
        v.addWidget(t)
        self.ctxRows = QVBoxLayout()
        self.ctxRows.setSpacing(8)
        v.addLayout(self.ctxRows)
        ft = QLabel("ملفات المشروع")
        ft.setObjectName("cardTitle")
        v.addWidget(ft)
        self.ctxFiles = QLabel("—")
        self.ctxFiles.setObjectName("projMeta")
        self.ctxFiles.setWordWrap(True)
        self.ctxFiles.setMinimumWidth(1)
        self.ctxFiles.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        self.ctxFiles.setAlignment(Qt.AlignRight | Qt.AlignTop)
        self.ctxFiles.setTextInteractionFlags(Qt.TextSelectableByMouse)
        v.addWidget(self.ctxFiles)
        v.addStretch(1)
        go = QPushButton("افتح الخطة")
        go.setObjectName("ghostBtn")
        go.clicked.connect(lambda: self.on_open_plan and self.on_open_plan())
        v.addWidget(go)
        self.on_open_plan = None
        self._ctx_project = ""
        self.ctx.setVisible(False)  # لحد ما العرض يتحدد في resizeEvent

    def render_context(self, project, ledger, files, gates_ran, gates_total):
        """تحديث اللوحة من بيانات موجودة أصلاً في صفحات الخطة والفحص والملفات."""
        self._ctx_project = project or ""
        while self.ctxRows.count():
            it = self.ctxRows.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.setParent(None)
        phase = "—"
        open_tasks = 0
        for it in (ledger or []):
            st = str(it.get("status") or "")
            if st in ("done", "completed", "مقبول"):
                phase = str(it.get("phase") or phase)
            elif st:
                # 149/وكيل المصفوفة: «مستنية» مفتوحة. العنوان بيقول «المهام المفتوحة»،
                # وكانت بتستثنيها فالصفحة تقول 0 والمشروع فيه نقطتين.
                open_tasks += 1
        pairs = [("المرحلة", phase),
                 ("آخر فحص", ("%d بوابة" % gates_total) if gates_ran else "لسه مفيش فحص"),
                 ("المهام المفتوحة", str(open_tasks))]
        for cap, val in pairs:
            # سطر واحد على اليمين: الاسم والقيمة كانوا ملزوقين في الحد الشمال
            line = QLabel("%s: %s" % (cap, val))
            line.setObjectName("projName")
            line.setWordWrap(True)
            line.setMinimumWidth(1)
            line.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            line.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
            self.ctxRows.addWidget(line)
        # ملفات المشروع بتيجي dict من الـAPI، وبتيجي نص من مشروع مستورد — الاتنين بيتعرضوا
        names = [str((f.get("path") or f.get("name") or "") if isinstance(f, dict) else f)
                 for f in (files or [])][:8]
        self.ctxFiles.setText("\n".join([n for n in names if n]) or "—")

    def resizeEvent(self, e):
        super().resizeEvent(e)
        # تحت 1000 بكسل (عرض النافذة، مش عرض الصفحة اللي السايدبار بياكل منه) اللوحة
        # بتختفي والنافذة ترجع لتصميم (أ) زي ما هي
        win = self.window()
        w = win.width() if win is not None else self.width()
        self.ctx.setVisible(w >= 1000)

    def _research(self):
        self.render(self._all_msgs, True)

    def _mic_hint(self, msg):
        self.rateMsg.setText(msg)

    def _mic_clear(self):
        """شغال؟ مفيش سطر أصلاً: الصمت أحسن من جملة قديمة."""
        self.rateMsg.setText("")

    def _ensure_offline_model(self, sup):
        """ينزّل الموديل الأوفلاين لوحده أول مرة، من غير ما يوقف الواجهة."""
        off = ((sup or {}).get("offline") or {})
        if off.get("model"):
            return
        if not off.get("binary"):
            return  # المحرك مش جوه النسخة، فالتنزيل لوحده مش هيفيد
        if not off.get("downloading"):
            try:
                api("/api/speech/model", {}, timeout=10)
            except Exception:
                return
        self._watch_model()

    def _watch_model(self):
        t = getattr(self, "_modelTimer", None)
        if t is None:
            t = QTimer(self)
            t.timeout.connect(self._poll_model)
            self._modelTimer = t
        if not t.isActive():
            t.start(1500)

    def _poll_model(self):
        try:
            st = api("/api/speech/model", timeout=5) or {}
        except Exception:
            return
        if st.get("ready"):
            self._modelTimer.stop()
            self._mic_clear()  # بقى شغال: مفيش سطر
        elif st.get("downloading"):
            pct = st.get("percent")
            self._mic_hint(("الموديل بينزل… %d%%" % int(pct)) if isinstance(pct, (int, float)) else "الموديل بينزل…")
        elif st.get("error"):
            self._modelTimer.stop()
            self._mic_hint(str(st.get("error")))
        else:
            self._modelTimer.stop()

    def mic_press(self):
        """144: الكلام بصوتك جوه النافذة الأصلية.

        بيسجل 16kHz مونو من المايك، وبيرفع الملف لـengine، والتعرف بيحصل على الجهاز
        بمحرك ويندوز. لو مفيش محرك صوت في الباندل أو مفيش مايك، الزرار بيقول السبب
        بالحرف بدل ما يبان شغال وهو مش شغال.
        """
        if not HAVE_AUDIO:
            r = api("/api/speech/support") or {}
            self._mic_hint((r.get("note") or "محرك الصوت مش موجود في النسخة دي").strip())
            return
        # من غير مفتاح ومن غير موديل أوفلاين: سطر واحد واضح، والتنزيل يبدأ لوحده.
        sup = api("/api/speech/support") or {}
        if not sup.get("micReady"):
            self._mic_hint(SPEECH_NO_KEY_HINT)
            self._ensure_offline_model(sup)
            return
        if self._audio_src is not None:
            self._rec_stop()
            return
        self._rec_start()

    def _rec_start(self):
        try:
            dev = QMediaDevices.defaultAudioInput()
        except Exception:
            dev = None
        if dev is None or dev.isNull():
            self._mic_hint("ويندوز مش شايف مايك. وصّل مايك أو اختار واحد من إعدادات الصوت.")
            return
        fmt = QAudioFormat()
        fmt.setSampleRate(16000)
        fmt.setChannelCount(1)
        fmt.setSampleFormat(QAudioFormat.Int16)
        try:
            src = QAudioSource(dev, fmt, self)
            io = src.start()
        except Exception as e:
            self._mic_hint("مقدرتش أفتح المايك: " + str(e))
            return
        if io is None:
            self._mic_hint("المايك مفتحش. السبب: ويندوز مانع تطبيقات سطح المكتب من المايك. الخطوة الجاية: Settings > Privacy & security > Microphone واسمح لتطبيقات سطح المكتب، وبعدين دوس المايك تاني.")
            return
        self._audio_src, self._audio_io, self._audio_buf = src, io, bytearray()
        io.readyRead.connect(self._rec_chunk)
        self.micBtn.setText("⏹ وقف")
        self._mic_hint("بسمع... اتكلم وبعدين دوس وقف")

    def _rec_chunk(self):
        io = self._audio_io
        if io is None:
            return
        try:
            self._audio_buf.extend(bytes(io.readAll()))
        except Exception:
            pass

    def _rec_stop(self):
        src, io = self._audio_src, self._audio_io
        self._audio_src = None
        self.micBtn.setText("🎤 مايك")
        try:
            if io is not None:
                self._audio_buf.extend(bytes(io.readAll()))
        except Exception:
            pass
        try:
            if src is not None:
                src.stop()
        except Exception:
            pass
        self._audio_io = None
        data = bytes(self._audio_buf or b"")
        self._audio_buf = bytearray()
        if len(data) < 3200:
            self._mic_hint("التسجيل قصير جداً. دوس مايك، اتكلم، وبعدين وقف.")
            return
        self._mic_hint("بفرّغ الكلام...")
        threading.Thread(target=self._rec_send, args=(data,), daemon=True).start()

    def _rec_send(self, data):
        text, err = "", ""
        try:
            req = urllib.request.Request(BASE + "/api/speech/transcribe", data=_wav_bytes(data, 16000, 1),
                                         headers={"Content-Type": "audio/wav"}, method="POST")
            with urllib.request.urlopen(req, timeout=90) as resp:
                out = json.loads(resp.read().decode("utf-8", "replace") or "{}")
            text = (out.get("text") or "").strip()
            if not out.get("available"):
                err = (out.get("reason") or "التعرف على الكلام مش متاح على الجهاز ده").strip()
        except Exception as e:
            err = "مشكلة في الاتصال بالengine: " + str(e)
        QTimer.singleShot(0, lambda: self._rec_done(text, err))

    def _rec_done(self, text, err):
        if err:
            self._mic_hint(err)
            return
        if not text:
            self._mic_hint("ماسمعتش كلام واضح. قرّب من المايك واتكلم بصوت أعلى شوية، وبعدين دوس المايك تاني.")
            return
        cur = self.input.text().strip()
        self.input.setText((cur + " " + text).strip() if cur else text)
        self.input.setFocus()
        self._mic_hint("اتكتب في الخانة. راجعه قبل ما تبعته.")

    def show_error(self, msg, kind="error"):
        """رسالة الحالة/الخطأ في مكانها الثابت. kind=info بيستخدم للنجاح والملاحظات."""
        text = str(msg or "").strip()
        if not text:
            return
        self.errLine.setText(("⚠ " if kind == "error" else "✓ ") + text)
        emoji_safe(self.errLine)
        self.errLine.setProperty("kind", kind)
        self.errLine.style().unpolish(self.errLine)
        self.errLine.style().polish(self.errLine)
        self.errLine.show()

    def show_note(self, msg):
        """سطر واحد عادي تحت الشات (مش خطأ ومش نجاح): إشعار واحد وقت الإرسال."""
        text = str(msg or "").strip()
        if not text:
            return
        self.errLine.setText(text)
        emoji_safe(self.errLine)
        self.errLine.setProperty("kind", "info")
        self.errLine.style().unpolish(self.errLine)
        self.errLine.style().polish(self.errLine)
        self.errLine.show()

    def clear_error(self):
        self.errLine.setText("")
        self.errLine.hide()

    def _no_prov_widgets(self):
        """كل فقاعات «مفيش مزود» الموجودة فعلًا، متتبعة أو لا.

        153: التنضيف كان بيعتمد على _noProv بس. أي فقاعة اتعملت من غير ما تتخزن
        في المرجع كانت تفضل في الـlayout للأبد وتتراكب مع اللي بعدها. المالك
        بيتعرف من خاصية على الـwidget نفسه، مش من مرجع في الذاكرة.
        """
        return [lb for lb in self.findChildren(QLabel) if lb.property("znNoProv")]

    def clear_no_provider(self):
        for lbl in self._no_prov_widgets():
            try:
                self.msgLay.removeWidget(lbl)
            except Exception:
                pass
            try:
                lbl.hide()
                lbl.setParent(None)
                lbl.deleteLater()
            except Exception:
                pass
        self._noProv = None

    def show_no_provider(self):
        """R01: «مفيش مزود» تظهر كفقاعة عربي واضحة في الشات، مش كسطر خطأ."""
        # مالك واحد ومكان واحد: أي فقاعة قديمة تتشال الأول، وبعدها واحدة جديدة
        self.clear_no_provider()
        lbl = QLabel("مفيش مفتاح متظبط لسه. الشركة بترد على الأسئلة البسيطة من مزود "
                     "مجاني، وضيف مفتاح من صفحة الموديلات لو عايز موديل أقوى.")
        lbl.setObjectName("bubbleBot")
        lbl.setProperty("znNoProv", True)
        lbl.setWordWrap(True)
        emoji_safe(lbl)
        self.msgLay.addWidget(lbl)
        self._noProv = lbl

    def stream_begin(self):
        """فقاعة الشركة بتبدأ فاضية وتكبر مع الأجزاء."""
        if getattr(self, "_streamLab", None) is not None:
            return self._streamLab
        lbl = QLabel("✍️ بيكتب…")  # the first thing the owner sees, before any piece
        lbl.setObjectName("bubbleBot")
        lbl.setWordWrap(True)
        emoji_safe(lbl)
        self.msgLay.addWidget(lbl)
        self._streamLab = lbl
        self._streamBuf = ""
        self._streamTyping = True
        return lbl

    def stream_add(self, piece):
        """كل جزء بيزوّد على الفقاعة الموجودة، والرسم محدود بـ50 مللي عشان ماترعشش."""
        lbl = self.stream_begin()
        self._streamBuf = (getattr(self, "_streamBuf", "") or "") + str(piece)
        now = time.monotonic()
        last = getattr(self, "_streamPainted", 0.0) or 0.0
        if (now - last) < 0.05:
            return
        self._streamPainted = now
        self._streamTyping = False
        lbl.setText(self._streamBuf)
        lbl.repaint()

    def stream_end(self):
        """الفقاعة بتفضل مكانها بالنص الكامل: ممنوع تتمسح وتتبدل بواحدة تنقص الطول."""
        lbl = getattr(self, "_streamLab", None)
        self._streamLab = None
        if lbl is not None:
            try:
                txt = getattr(self, "_streamBuf", "") or ""
                if txt:
                    lbl.setText(txt)
                    self._streamKeep = (lbl, txt)
                else:
                    # 157: مفيش نص = الطلب فشل أو اتوقف. فقاعة «✍️ بيكتب…» الفاضية
                    # بتتفصل خالص، مش تفضل فقاعة رد بيضا تحت رسالة الخطأ.
                    self.msgLay.removeWidget(lbl)
                    lbl.hide()
                    lbl.setParent(None)
                    lbl.deleteLater()
            except Exception:
                pass
        self._streamPainted = 0.0

    def show_pending(self, text):
        """رسالتك تظهر فوراً، وتحتها سطر «بيفكر…» بدل شاشة ساكتة."""
        self.input.clear()
        if self._pending is not None:
            return
        lbl = QLabel("⏳ بيفكر… النافذة شغالة، تقدر تتنقل عادي")
        lbl.setObjectName("bubbleMeta")
        lbl.setWordWrap(True)
        self.msgLay.addWidget(lbl)
        self._pending = lbl

    def clear_pending(self):
        lbl = self._pending
        self._pending = None
        if lbl is not None:
            try:
                self.msgLay.removeWidget(lbl)
                lbl.deleteLater()
            except Exception:
                pass

    def _send(self):
        text = self.input.text().strip()
        if text and self.on_send:
            self.input.clear()
            self.on_send(text)

    def last_reply_text(self):
        """202: آخر رد للشركة، سواء كان لسه بيتكتب (stream) أو خلص ورجع في القايمة."""
        keep = getattr(self, "_streamKeep", None)
        if keep and str(keep[1] or "").strip():
            return str(keep[1])
        for m in reversed(getattr(self, "_all_msgs", []) or []):
            if str(m.get("role")) == "assistant" and str(m.get("text") or "").strip():
                return str(m["text"])
        return ""

    def _add_note(self, txt):
        """202: نتيجة الفحص بتتحط في المحادثة نفسها كسطر نظام، مش في سطر مضغوط تحت.

        فقاعات المحادثة بترسم النص متعدد السطور صح، فمفيش تراكب ولا قص.
        """
        card = QFrame()
        card.setObjectName("card")
        cl = QVBoxLayout(card)
        cl.setContentsMargins(12, 10, 12, 10)
        cl.setSpacing(2)
        for ln in str(txt or "").split("\n"):
            l = QLabel(ln)
            l.setObjectName("projMeta")
            l.setWordWrap(True)
            l.setMinimumWidth(1)
            cl.addWidget(l)
        self.msgLay.insertWidget(max(0, self.msgLay.count() - 1), card)
        try:
            self.scroll.verticalScrollBar().setValue(self.scroll.verticalScrollBar().maximum())
        except Exception:
            pass

    def _set_check(self, txt):
        """202: نتيجة الفحص بتترسم سطر لكل لابل، فالارتفاع بيتظبط لوحده."""
        while self.checkLay.count():
            it = self.checkLay.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.setParent(None)
                w.deleteLater()
        for ln in str(txt or "").split("\n"):
            l = QLabel(ln)
            l.setObjectName("projMeta")
            l.setWordWrap(True)
            l.setMinimumWidth(1)
            self.checkLay.addWidget(l)
        self._last_check = str(txt or "")
        self.checkMsg.setVisible(False)
        try:
            self.checkMsg.updateGeometry()
            self.layout().activate()
        except Exception:
            pass

    def _check_reply(self, kind):
        """202 (بند 47 و122): بيشغّل فحص المصادر أو كشف الهلوسة على آخر رد ويعرض النتيجة في الشات."""
        txt = self.last_reply_text()
        if not txt:
            self._set_check("مفيش رد لسه تفحصه. ابعت رسالة الأول وبعدها افحص.")
            return
        self._set_check("بيفحص آخر رد…")
        try:
            self.checkMsg.repaint()
        except Exception:
            pass
        proj = ""
        try:
            proj = self.projBox.currentData() or self.projBox.currentText() or ""
        except Exception:
            proj = ""
        if kind == "sources":
            res = api("/api/sources/check", {"text": txt, "project": proj}, timeout=90) or {}
            if res.get("error"):
                self._set_check("فحص المصادر مكملش: " + str(res.get("error")))
                return
            srcs = res.get("sources") or []
            cnt = res.get("counts") or {}
            up = sum(1 for x in srcs if x.get("ok"))
            down = len(srcs) - up
            lines = ["المصادر: %d لينك بيفتح، %d مش بيفتح" % (up, down)]
            for x in srcs[:4]:
                lines.append(("✓ " if x.get("ok") else "✗ ") + str(x.get("url", "")))
            lines.append("مصدر الجمل: %d لينك، %d ملف في المشروع، %d دماغ الموديل" % (
                int(cnt.get("link") or 0), int(cnt.get("project") or 0), int(cnt.get("model") or 0)))
            self._set_check("\n".join(lines))
            self._add_note("فحص المصادر:\n" + "\n".join(lines))
            return
        res = api("/api/check/halluc", {"text": txt, "project": proj}, timeout=90) or {}
        if res.get("error"):
            self._set_check("كشف الهلوسة مكملش: " + str(res.get("error")))
            return
        lines = ["فحصت %d ادعاء: %d موجود في المشروع، %d مش موجود" % (
            int(res.get("checked") or 0), int(res.get("found") or 0), int(res.get("missing") or 0))]
        bad = [c for c in (res.get("claims") or []) if not c.get("ok")]
        for c in bad[:4]:
            lines.append("✗ " + str(c.get("text", "")))
        if not bad and res.get("note"):
            lines.append(str(res["note"]))
        self._set_check("\n".join(lines))
        self._add_note("كشف الهلوسة:\n" + "\n".join(lines))

    def render(self, msgs, online):
        self._all_msgs = msgs
        # 153: سطر «قيّم آخر رد» مايظهرش في شات فاضي: مفيش رد يتقيّم
        # سطر الحالة (rateMsg) مش جزء من سطر التقييم: بيفضل ظاهر دايمًا
        for _w in (getattr(self, "rateLbl", None), getattr(self, "rateBox", None),
                   getattr(self, "rateNote", None), getattr(self, "rateBtn", None),
                   getattr(self, "srcBtn", None), getattr(self, "hallBtn", None)):
            if _w is not None:
                _w.setVisible(bool(msgs))
        q = self.searchIn.text().strip() if hasattr(self, "searchIn") else ""
        if q:
            msgs = [m for m in msgs if q in str(m.get("text", ""))]
        # 152: مراجع الفقاعات القديمة بتتفضى مع الـwidgets. قبل كده _noProv
        # كان بيفضل شايل لابل متمسوح، فshow_no_provider كان بيرجع بدري والفقاعة
        # القديمة كانت تفضل في الـlayout وتتراكب مع الجديدة.
        # 153: فقاعات «مفيش مزود» بتتشال بالخاصية مش بالمرجع، فمفيش واحدة تتسيب
        self.clear_no_provider()
        _stale = [x for x in (getattr(self, "_streamLab", None),) if x is not None]
        self._streamLab = None
        for _s in _stale:
            try:
                self.msgLay.removeWidget(_s)
                _s.hide()
                _s.setParent(None)
                _s.deleteLater()
            except Exception:
                pass
        while self.msgLay.count() > 1:
            it = self.msgLay.takeAt(0)
            if it.widget():
                w = it.widget()
                w.hide()
                w.setParent(None)  # من غير كده النسخة القديمة تفضل مرئية لحد deleteLater
                w.deleteLater()
            elif it.layout():
                sub = it.layout()
                while sub.count():
                    sit = sub.takeAt(0)
                    if sit.widget():
                        sw = sit.widget()
                        sw.hide()
                        sw.setParent(None)
                        sw.deleteLater()

        if not msgs:
            box = QVBoxLayout()
            a = QLabel("ابدأ الكلام مع شركتك")
            a.setObjectName("emptyTitle")
            a.setAlignment(Qt.AlignCenter)
            b = QLabel("اكتب أول رسالة تحت، والشركة هترد عليك هنا")
            b.setObjectName("emptySub")
            b.setAlignment(Qt.AlignCenter)
            box.addStretch(1)
            box.addWidget(a)
            box.addWidget(b)
            box.addStretch(1)
            holder = QWidget()
            holder.setLayout(box)
            self.msgLay.insertWidget(0, holder)
            return

        for idx, m in enumerate(msgs[-60:]):
            who, text, ts = m.get("who", ""), m.get("text", ""), m.get("ts", "")[11:16]
            user = who in ("user", "owner")
            wrap = QVBoxLayout()
            wrap.setSpacing(2)
            meta = QLabel(("أنت" if user else "الشركة") + ("  ·  " + ts if ts else ""))
            meta.setObjectName("bubbleMeta")
            bub = QLabel(text)
            bub.setWordWrap(True)
            bub.setMaximumWidth(560)
            bub.setSizePolicy(QSizePolicy.Maximum, QSizePolicy.Preferred)
            bub.setObjectName("bubbleUser" if user else "bubbleBot")
            emoji_safe(bub)
            # في RTL أول عنصر في الصف بيقع على اليمين: «أنت» يمين والشركة شمال
            row = QHBoxLayout()
            if user:
                row.addWidget(meta)
                row.addStretch(1)
            else:
                row.addStretch(1)
                row.addWidget(meta)
            wrap.addLayout(row)
            row2 = QHBoxLayout()
            if user:
                row2.addWidget(bub)
                row2.addStretch(1)
            else:
                row2.addStretch(1)
                row2.addWidget(bub)
            wrap.addLayout(row2)
            # z273: الرد المقطوع بيتعلّم تحته بسطر واضح. السطر لابل لوحده
            # لأن اللابل الملتف جوه صف مش بيقول طوله الحقيقي.
            _note = str(m.get("trunc_note") or "").strip()
            if (not user) and _note:
                note = QLabel("⚠ " + _note)
                note.setObjectName("bubbleMeta")
                note.setWordWrap(True)
                note.setMinimumWidth(240)
                note.setMaximumWidth(560)
                note.setProperty("znTrunc", True)
                row3 = QHBoxLayout()
                if user:
                    row3.addWidget(note)
                    row3.addStretch(1)
                else:
                    row3.addStretch(1)
                    row3.addWidget(note)
                wrap.addLayout(row3)
            # 144 + 141: على كل رد «اسمع»، وعلى كل رسالة «فرّع»
            acts = QHBoxLayout()
            acts.setSpacing(8)
            if not user:
                sp = QPushButton("اسمع")
                sp.setObjectName("ghostBtn")
                sp.setToolTip("يقرا الرد ده بصوت عالي بصوت الجهاز")
                sp.clicked.connect(lambda _=False, t=text: self.on_speak and self.on_speak(t))
                acts.addWidget(sp)
            br = QPushButton("فرّع")
            br.setObjectName("ghostBtn")
            br.setToolTip("يعمل مشروع جديد من المحادثة لحد الرسالة دي")
            br.clicked.connect(lambda _=False, mid=m.get("id"): self.on_branch and self.on_branch(mid))
            acts.addWidget(br)
            acts.addStretch(1)
            wrap.addLayout(acts)
            holder = QWidget()
            holder.setLayout(wrap)
            self.msgLay.insertWidget(idx, holder)
        sb = self.scroll.verticalScrollBar()
        sb.setValue(sb.maximum())


class SpecsPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("المواصفات")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("راجع ووافق على مواصفات المشروع — review and approve the SPEC")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        # A112: «اللي ممكن يكون منسي» — من ملفات المشروع نفسها، من غير طلب موديل
        fcard = QFrame()
        fcard.setObjectName("card")
        fl = QVBoxLayout(fcard)
        fl.setContentsMargins(16, 16, 16, 16)
        fl.setSpacing(8)
        ftitle = QLabel("اللي ممكن يكون منسي")
        ftitle.setObjectName("cardTitle")
        fl.addWidget(ftitle)
        frow = QHBoxLayout()
        frow.setSpacing(8)
        self.forgotBtn = QPushButton("افحص المشروع")
        self.forgotBtn.setObjectName("ghostBtn")
        self.forgotBtn.setToolTip("README، تستات، .gitignore، مثال متغيرات، SPEC، أسطر شكلها مفتاح سري، TODO — كلها من ملفات المشروع")
        self.forgotBtn.clicked.connect(self._check_forgotten)
        frow.addWidget(self.forgotBtn)
        frow.addStretch(1)
        fl.addLayout(frow)
        self.forgotMsg = QWidget()
        self.forgotMsg.setStyleSheet("background: transparent;")
        self.forgotLay = QVBoxLayout(self.forgotMsg)
        self.forgotLay.setContentsMargins(0, 0, 0, 0)
        self.forgotLay.setSpacing(2)
        self.forgotMsg.hide()
        self._forgotText = ""
        fl.addWidget(self.forgotMsg)
        lay.addWidget(fcard)

        self.statusRow = QHBoxLayout()
        self.statusRow.addStretch(1)
        lay.addLayout(self.statusRow)

        card = QFrame()
        card.setObjectName("card")
        cl = QVBoxLayout(card)
        cl.setContentsMargins(20, 16, 20, 16)
        sc = QScrollArea()
        sc.setWidgetResizable(True)
        inner = QWidget()
        inner.setObjectName("specInner")
        self.linesLay = QVBoxLayout(inner)
        self.linesLay.setContentsMargins(0, 0, 0, 0)
        self.linesLay.setSpacing(4)
        self.linesLay.addStretch(1)
        sc.setWidget(inner)
        cl.addWidget(sc)
        lay.addWidget(card, 1)

        row = QHBoxLayout()
        row.setSpacing(10)
        self.genBtn = QPushButton("توليد SPEC")
        self.genBtn.setObjectName("primaryBtn")
        self.approveBtn = QPushButton("موافقة على المواصفات ✓")
        self.approveBtn.setObjectName("ghostBtn")
        self.planBtn = QPushButton("توليد الخطة Plan")
        self.planBtn.setObjectName("ghostBtn")
        row.addWidget(self.genBtn)
        row.addWidget(self.approveBtn)
        row.addWidget(self.planBtn)
        row.addStretch(1)
        lay.addLayout(row)
        self.actMsg = QLabel("")
        self.actMsg.setObjectName("projMeta")
        self.actMsg.setWordWrap(True)
        lay.addWidget(self.actMsg)

        self.on_generate = None
        self.on_approve = None
        self.on_plan = None
        self.on_project = None
        self.genBtn.clicked.connect(lambda: self.on_generate and self.on_generate())
        self.approveBtn.clicked.connect(lambda: self.on_approve and self.on_approve())
        self.planBtn.clicked.connect(lambda: self.on_plan and self.on_plan())
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def _set_forgot(self, txt):
        """A112: سطر لكل لابل، والارتفاع على قد النص."""
        while self.forgotLay.count():
            it = self.forgotLay.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.setParent(None)
                w.deleteLater()
        self._forgotText = str(txt or "")
        for ln in self._forgotText.split("\n"):
            l = QLabel(ln)
            l.setObjectName("projMeta")
            l.setWordWrap(True)
            l.setMinimumWidth(1)
            l.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Maximum)
            self.forgotLay.addWidget(l)
        self.forgotLay.addStretch(1)
        self.forgotMsg.setVisible(bool(self._forgotText.strip()))

    def _check_forgotten(self):
        """A112: بينادي /api/project/forgotten ويعرض اللي ناقص في المشروع."""
        proj = self.projBox.currentData() or self.projBox.currentText() or ""
        if not proj:
            self._set_forgot("اختار مشروع الأول.")
            return
        res = api("/api/project/forgotten?project=" + urllib.parse.quote(str(proj)), timeout=45) or {}
        if res.get("error"):
            self._set_forgot("الفحص مكملش: " + str(res.get("error")))
            return
        items = res.get("items") or []
        if not items:
            self._set_forgot("مفيش حاجة ناقصة باينة في المشروع ده.")
            return
        lines = ["%d حاجة ممكن تكون منسية:" % len(items)]
        for it in items[:8]:
            lines.append("• " + str(it.get("title", "")) + (" — " + str(it["why"]) if it.get("why") else ""))
        self._set_forgot("\n".join(lines))

    def render(self, data, project):
        while self.statusRow.count() > 1:
            it = self.statusRow.takeAt(0)
            if it.widget():
                w = it.widget()
                w.hide()
                w.setParent(None)
                w.deleteLater()
        if not project:
            self._fill_lines([])
            empty_block(self.linesLay, "لسه مفيش مشروع",
                        "اعمل مشروع من الرئيسية الأول، وبعدها «توليد SPEC» هيكتب المواصفات من كلامكم في الشات.",
                        "روح للرئيسية", lambda: self.on_goto and self.on_goto("home"))
            self.approveBtn.setEnabled(False)
            self.planBtn.setEnabled(False)
            return
        exists = data.get("exists")
        approved = data.get("approved")
        pill = Pill("SPEC متوافق عليها ✓" if approved else ("مستنية موافقتك" if exists else "لسه مفيش SPEC"),
                    "ok" if approved else "warn")
        self.statusRow.insertWidget(0, pill)
        spec_txt = data.get("spec") or ""
        if spec_txt:
            pretty = []
            for ln in spec_txt.splitlines():
                stripped = ln.lstrip("#").strip() if ln.lstrip().startswith("#") else ln
                pretty.append(stripped)
        else:
            pretty = ["لسه مفيش مواصفات للمشروع ده.", "", "دوس «توليد SPEC» والشركة هتكتبها من كلامكم في الشات."]
        self._fill_lines(pretty)
        self.approveBtn.setEnabled(bool(exists) and not approved)
        self.planBtn.setEnabled(bool(approved))

    def _fill_lines(self, lines):
        while self.linesLay.count() > 1:
            it = self.linesLay.takeAt(0)
            if it.widget():
                w = it.widget()
                w.hide()
                w.setParent(None)
                w.deleteLater()
        import re as _re
        for i, ln in enumerate(lines):
            m = _re.match(r'^\s*-\s+(.*)$', ln)
            if m:
                ln = "• " + m.group(1)
            has_ar = any('\u0600' <= c <= '\u06ff' for c in ln)
            has_lat = any(c.isascii() and c.isalpha() for c in ln)
            r = ln.rstrip()
            if (has_ar and has_lat and r and r[-1] in ".,;:!?"
                    and len(r) > 1 and r[-2].isascii() and r[-2].isalpha()):
                ln = r + "\u200e"  # LRM: keep trailing punctuation with the Latin run
            lbl = QLabel(ln if ln.strip() else " ")
            lbl.setWordWrap(True)
            lbl.setTextInteractionFlags(Qt.TextSelectableByMouse)
            first = next((c for c in ln if c.isalpha()), "")
            rtl = bool(first) and _re.match(r"[\u0600-\u06FF]", first) is not None
            lbl.setAlignment(Qt.AlignRight if rtl else Qt.AlignLeft)
            self.linesLay.insertWidget(i, lbl)


class PlanPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("الخطة")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("مهام المشروع وحالة كل واحدة — plan items and their status")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        barRow = QHBoxLayout()
        barRow.setSpacing(10)
        self.pct = QLabel("0/0")
        self.estLbl = QLabel("")
        self.estLbl.setObjectName("projMeta")
        self.estLbl.setWordWrap(True)
        self.estLbl.hide()
        self.pct.setObjectName("projMeta")
        self.pct.setFixedWidth(88)
        self.bar = QProgressBar()
        self.bar.setTextVisible(False)
        self.bar.setRange(0, 1)
        self.bar.setValue(0)
        barRow.addWidget(self.pct)
        barRow.addWidget(self.bar, 1)
        lay.addLayout(barRow)
        lay.addWidget(self.estLbl)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(8)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)
        lay.addWidget(self.scroll, 1)

        self.board = QWidget()
        self.boardLay = QHBoxLayout(self.board)
        self.boardLay.setContentsMargins(0, 0, 0, 0)
        self.boardLay.setSpacing(10)
        # الأعمدة عريضة ثابتة وبسكرول أفقي: العمود الضيق بيعصر النص فوق بعضه
        self.boardScroll = QScrollArea()
        self.boardScroll.setWidgetResizable(True)
        self.boardScroll.setFrameShape(QFrame.NoFrame)
        self.boardScroll.setHorizontalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        self.boardScroll.setVerticalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        self.boardScroll.setWidget(self.board)
        self.boardScroll.setMinimumHeight(380)
        self.boardScroll.hide()
        lay.addWidget(self.boardScroll, 1)

        # الطريق المسدود: الصفحة كانت بتقول «وافق على المواصفات ودوس توليد الخطة» ومفيش
        # زرار واحد يعمل أي واحدة منهم. الزرارين دول بيعملوا الاتنين بنفسهم.
        actRow = QHBoxLayout()
        actRow.setSpacing(8)
        self.genBtn = QPushButton("ولّد الخطة")
        self.genBtn.clicked.connect(lambda: self.on_gen and self.on_gen())
        self.specBtn = QPushButton("روح للمواصفات")
        self.specBtn.setObjectName("ghostBtn")
        self.specBtn.clicked.connect(lambda: self.on_spec and self.on_spec())
        actRow.addWidget(self.genBtn)
        actRow.addWidget(self.specBtn)
        # 159: لوحة كانبان — نفس بيانات الخطة، عرض بالأعمدة، قراءة فقط
        self.boardBtn = QPushButton("لوحة كانبان")
        self.boardBtn.setObjectName("ghostBtn")
        self.boardBtn.setCheckable(True)
        self.boardBtn.setToolTip("نفس مهام الخطة بس بالأعمدة: مستنية / شغالة / خلصت / فشلت")
        self.boardBtn.toggled.connect(self._toggle_board)
        actRow.addWidget(self.boardBtn)
        actRow.addStretch(1)
        lay.addLayout(actRow)
        self.msg = QLabel("")
        self.msg.setObjectName("projMeta")
        self.msg.setWordWrap(True)
        lay.addWidget(self.msg)

        self.on_project = None
        self.on_gen = None
        self.on_spec = None
        self.on_retry = None
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def _toggle_board(self, on):
        """159: تبديل بين القايمة واللوحة، والاتنين من نفس البيانات."""
        self.boardScroll.setVisible(bool(on))
        self.scroll.setVisible(not on)
        self.boardBtn.setText("عرض قايمة" if on else "لوحة كانبان")
        if on:
            self._fill_board()
        # الارتفاع بيتقاس بعد التبديل، وإلا القسم بيفضل على ارتفاع القايمة ويقص اللوحة
        try:
            _fit_sections(self.window())
        except Exception:
            pass

    def _fill_board(self):
        while self.boardLay.count():
            it = self.boardLay.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.deleteLater()
        items = getattr(self, "_items", []) or []
        if not items:
            # لوحة فاضية: رسالة واحدة بدل ما تترسم مرة في كل عمود فوق بعض
            ep = QLabel("مفيش مهام هنا")
            ep.setObjectName("projMeta")
            ep.setWordWrap(True)
            ep.setMinimumWidth(1)
            self.boardLay.addWidget(ep)
            return
        cols = (("مستنية", ("pending",), "warn"), ("شغالة", ("running",), "ok"),
                ("خلصت", ("accepted", "done"), "ok"), ("فشلت", ("failed", "error", "skipped", "stopped"), "err"))
        for title, states, kind in cols:
            box = QFrame()
            box.setObjectName("card")
            bl = QVBoxLayout(box)
            bl.setContentsMargins(12, 10, 12, 10)
            bl.setSpacing(8)
            mine = [p for p in items if (p.get("status") or "pending") in states]
            th = QHBoxLayout()
            tl = QLabel(title)
            tl.setObjectName("cardTitle")
            th.addWidget(tl)
            th.addStretch(1)
            th.addWidget(Pill(str(len(mine)), kind))
            bl.addLayout(th)
            if not mine:
                none = QLabel("مفيش مهام هنا")
                none.setObjectName("projMeta")
                none.setWordWrap(True)
                none.setMinimumWidth(1)
                bl.addWidget(none)
            for p in mine:
                c = QFrame()
                c.setStyleSheet("QFrame{background:%s;border:1px solid %s;border-radius:8px;}" % (zn_card_bg(), zn_card_border()))
                cl2 = QVBoxLayout(c)
                cl2.setContentsMargins(10, 8, 10, 8)
                cl2.setSpacing(2)
                _num = ("%s. " % p.get("num")) if p.get("num") else ""
                _txt = str(p.get("text") or "")
                _ph = " — ".join(x for x in (p.get("phase", ""), p.get("step", "")) if x)
                # نص واحد بـHTML: سطر المهمة وسطر المرحلة، فالكارت بياخد ارتفاعه الحقيقي
                _html = "%s%s" % (_num, _txt)
                if _ph:
                    _html += "<br><span style='font-size:11px;opacity:0.75'>%s</span>" % _ph
                t2 = QLabel(_html)
                t2.setObjectName("cellText")
                t2.setTextFormat(Qt.RichText)
                t2.setWordWrap(True)
                t2.setMinimumWidth(1)
                cl2.addWidget(t2)
                bl.addWidget(c)
            bl.addStretch(1)
            box.setFixedWidth(238)
            self.boardLay.addWidget(box)

    def render(self, items, estimate=None):
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()
            elif it.layout():
                sub = it.layout()
                while sub.count():
                    sit = sub.takeAt(0)
                    if sit.widget():
                        sw = sit.widget()
                        sw.hide()
                        sw.setParent(None)
                        sw.deleteLater()
        self._items = list(items or [])
        if getattr(self, "boardScroll", None) is not None and self.boardScroll.isVisible():
            self._fill_board()
        # البار بيعد المهام اللي خلصت فعلًا (مقبولة أو منفذة)، زي عمود «خلصت» في اللوحة
        # بالظبط — رقمين مختلفين على نفس الشاشة أسوأ من رقم واحد واضح
        acc = sum(1 for p in items if p.get("status") in ("accepted", "done"))
        tot = len(items)
        self.pct.setText(f"{acc}/{tot} خلصت")
        self.bar.setRange(0, max(tot, 1))
        self.bar.setValue(acc)
        est_note = (estimate or {}).get("note", "")
        self.estLbl.setText(est_note)
        self.estLbl.setVisible(bool(est_note))
        if not items:
            empty_state(self.listLay, "لسه مفيش خطة",
                        "الخطة بتتولّد من المواصفات المتوافق عليها. لو المواصفات جاهزة دوس «ولّد الخطة»، ولو مش جاهزة ابدأ من المواصفات.",
                        "ولّد الخطة", self.genBtn.click)
            return
        kind = {"accepted": "ok", "done": "ok", "pending": "warn", "skipped": "err", "failed": "err", "running": "ok"}
        ar = {"accepted": "متقبلة", "done": "خلصت", "pending": "مستنية", "skipped": "اتخطّت", "failed": "فشلت", "running": "شغالة"}
        for i, p in enumerate(items):
            card = QFrame()
            card.setObjectName("card")
            cl = QHBoxLayout(card)
            cl.setContentsMargins(16, 10, 16, 10)
            cl.setSpacing(12)
            num = QLabel(str(p.get("num", "")))
            num.setObjectName("chipLbl")
            num.setFixedWidth(30)
            num.setAlignment(Qt.AlignCenter)
            cl.addWidget(num)
            col = QVBoxLayout()
            col.setSpacing(2)
            txt = QLabel(p.get("text", ""))
            txt.setObjectName("projName")
            txt.setWordWrap(True)
            col.addWidget(txt)
            if p.get("phase") or p.get("step"):
                meta = QLabel(" — ".join(x for x in (p.get("phase", ""), p.get("step", "")) if x))
                meta.setObjectName("projMeta")
                col.addWidget(meta)
            cl.addLayout(col, 1)
            st = p.get("status", "pending")
            # D08: الشارة كانت بتطبع الحالة الخام بالإنجليزي جنب العربي
            ar_all = dict(ar)
            ar_all.update({"failed": "فشل", "error": "خطأ", "stopped": "متوقف",
                           "paused": "واقف مؤقت", "blocked": "معلّق محتاج قرار"})
            cl.addWidget(Pill(ar_all.get(st, "حالة غير معروفة"), kind.get(st, "warn")))
            # 152: النقطة اللي فشلت ترجع مستنية بتوضيح من المالك
            if st in ("failed", "rejected", "error"):
                rb = QPushButton("حاول تاني بتوضيح")
                rb.setObjectName("ghostBtn")
                rb.setToolTip("ترجّع النقطة دي مستنية، والتوضيح بتاعك بيتحط جواها")
                rb.clicked.connect(lambda _=False, n=p.get("num"): self.on_retry and self.on_retry(n))
                cl.addWidget(rb)
            self.listLay.insertWidget(i, card)


class ModelsPage(QWidget):
    # 193: نتيجة الاكتشاف بترجع من خيط تاني، فبترجع بإشارة (Qt بيسلّمها لخيط الواجهة)
    discDone = Signal(str)

    def render_key_note(self, st):
        """حالة مفتاح التشفير من السيرفر: محمي بالجهاز ولا لأ، وليه اتولد من جديد."""
        st = st or {}
        reason = str(st.get("reason") or "").strip()
        if reason:
            self.keyNote.setText(reason)
            self.keyNote.show()
            return
        if st.get("dpapi") and not st.get("protected"):
            self.keyNote.setText("المفاتيح متخزنة على الجهاز من غير حماية ويندوز. لو الفولدر اتنسخ على جهاز تاني، المفاتيح هتنفع هناك.")
            self.keyNote.show()
            return
        self.keyNote.setText("")
        self.keyNote.hide()

    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        # الحشو بقى جوه المحتوى نفسه، فشريط التمرير بيطلع على حرف النافذة مش جوه هامش
        lay.setContentsMargins(0, 26, 0, 0)
        lay.setSpacing(12)

        t = QLabel("الموديلات والحسابات")
        t.setObjectName("pageTitle")
        s = QLabel("المزود (provider) هو مصدر الموديلات — زي OpenCode على جهازك. ضيف مفتاح API تحت والبرنامج هيفحص الموديلات ويظهر الشغال منها هنا.")
        s.setObjectName("pageSub")
        head = QWidget()
        hl = QVBoxLayout(head)
        hl.setContentsMargins(30, 0, 30, 0)
        hl.setSpacing(4)
        hl.addWidget(t)
        hl.addWidget(s)
        # 195: الزر والنتيجة مابقوش في الهيدر. الهيدر مابيتحسبش ارتفاعه تاني بعد
        # ما النتيجة تكبر، فالنص كان بيترسم فوق قسم المزودين. بقوا كارت جوه جسم
        # الصفحة فوق المزودين، والكارت نفسه بيفضل موجود عبر الرندر والنص محفوظ
        # في حالة الصفحة (self._discTxt).
        lay.addWidget(head)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        # 39: مفيش سكرول أفقي في صفحة الموديلات؛ أي نص طويل يلتف جوه الكارت
        # أسماء المزودين الطويلة كانت بتتقص ومفيش سكرول أفقي: سكرول أفقي واضح بدلها
        self.scroll.setHorizontalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        # الشريط الرأسي ظاهر دايماً: من غيره الصف اللي بيتقطع عند حد الكارت بيبان كأنه عيب
        self.scroll.setVerticalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        self.scroll.verticalScrollBar().setFixedWidth(12)
        body = QWidget()
        body.setObjectName("specInner")
        self.bodyLay = QVBoxLayout(body)
        self.bodyLay.setContentsMargins(30, 0, 30, 0)
        self.bodyLay.setSpacing(16)
        self._discTxt = ""
        self._discBusy = False
        self.bodyLay.addWidget(self._make_disc_card())
        # 38: الصفحة مايصحّش تبقى مساحة فاضية قبل أول رد من المحرك
        load = QFrame()
        load.setObjectName("card")
        ll = QVBoxLayout(load)
        ll.setContentsMargins(18, 16, 18, 16)
        self.loadLbl = QLabel("بيتحمّل… بنجيب المزودين والحسابات من المحرك.")
        self.loadLbl.setObjectName("projMeta")
        self.loadLbl.setWordWrap(True)
        ll.addWidget(self.loadLbl)
        self.bodyLay.addWidget(load)
        self.scroll.setWidget(body)
        lay.addWidget(self.scroll, 1)

        # add-account form: fixed at the bottom, NEVER rebuilt by render(), so a
        # background refresh can never wipe a half-typed key (that silent wipe is
        # why adding an account looked broken)
        addCard = QFrame()
        addCard.setObjectName("card")
        al = QVBoxLayout(addCard)
        al.setContentsMargins(16, 16, 16, 16)
        al.setSpacing(8)
        at = QLabel("ضيف حساب جديد")
        at.setObjectName("section")
        titleRow = QHBoxLayout()
        titleRow.setSpacing(8)
        titleRow.addWidget(at)
        titleRow.addStretch(1)
        self.addToggle = QPushButton("افتح")
        self.addToggle.setObjectName("ghostBtn")
        self.addToggle.setToolTip("افتح/اقفل خانة إضافة الحساب — الفورم مش بيتمسح، بيتخبى بس")
        self.addToggle.clicked.connect(self._toggle_add)
        titleRow.addWidget(self.addToggle)
        al.addLayout(titleRow)
        # جسم الفورم في ودجت لوحده عشان يتخبى من غير ما يتمسح (مفتاح نص مكتوب ما يضيعش)
        self.addBody = QWidget()
        self.addBody.setVisible(False)  # مقفول لحد ما المستخدم يطلبه
        bl = QVBoxLayout(self.addBody)
        bl.setContentsMargins(0, 0, 0, 0)
        bl.setSpacing(8)
        al.addWidget(self.addBody)
        self._add_touched = False
        self.stepsLbl = QLabel("")
        self.stepsLbl.setObjectName("projMeta")
        self.stepsLbl.setWordWrap(True)
        self.stepsLbl.setMinimumWidth(1)
        self.stepsLbl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        bl.addWidget(self.stepsLbl)
        self.provBox = QComboBox()
        bl.addWidget(self.provBox)
        self.labelIn = QLineEdit()
        self.labelIn.setPlaceholderText("اسم الحساب (اختياري)")
        bl.addWidget(self.labelIn)
        self.keyIn = QLineEdit()
        self.keyIn.setEchoMode(QLineEdit.Password)
        self.keyIn.setPlaceholderText("مفتاح الـ API — API key")
        bl.addWidget(self.keyIn)
        self.extraIn = QLineEdit()
        self.extraIn.hide()
        bl.addWidget(self.extraIn)
        # 162: كان QHBoxLayout مع addStretch، فلو المجموع مش داخل الحاوية الزرار
        # بيتزحزح لبره الشاشة (x=-16 على ويندوز). WrapRow بيدي كل زرار حده الأدنى
        # من نصه بعد الستايل، ولو مش داخل بيلف بدل ما يخرج.
        abrow = WrapRow(spacing=10)
        addBtn = QPushButton("ضيف حساب +")
        addBtn.setObjectName("primaryBtn")
        addBtn.clicked.connect(self._add)
        abrow.addWidget(addBtn)
        testBtn = QPushButton("جرّب المفتاح الأول")
        testBtn.setObjectName("ghostBtn")
        testBtn.clicked.connect(self._test)
        abrow.addWidget(testBtn)
        bl.addWidget(abrow)
        self.addMsg = QLabel("")
        self.addMsg.setObjectName("projMeta")
        self.addMsg.setWordWrap(True)
        self.guessLbl = QLabel("")
        self.guessLbl.setObjectName("projMeta")
        self.guessLbl.setWordWrap(True)
        self.guessLbl.setMinimumWidth(1)
        bl.addWidget(self.guessLbl)
        bl.addWidget(self.addMsg)
        # z245: سطر حالة مفتاح التشفير. بيظهر بس لما يكون فيه حاجة تقال (مفاتيح
        # اترمت أو محمية بالجهاز)، مش دايماً.
        self.keyNote = QLabel("")
        self.keyNote.setObjectName("projMeta")
        self.keyNote.setWordWrap(True)
        self.keyNote.setMinimumWidth(1)
        self.keyNote.hide()
        bl.addWidget(self.keyNote)
        self.addCard = addCard
        self.addTitle = at
        # كارت الإضافة مش ثابت تحت الصفحة: كان بيغطي آخر صف في الجدول ويبقى زرارين
        # لنفس الحاجة. بقى بيفتح من شريط الأدوات لوحده.
        self.addWrap = _pad(addCard, 0, 0, 0, 0)
        self.addWrap.hide()
        self.addDlg = None
        # تقسيمة الصفحة: 0 = الحالية (كل حاجة تحت بعض). 1 = عمودين، 2 = شريط أدوات
        # فوق والجدول على العرض كله، 3 = تبويبات جوه الصفحة. نفس المحتوى ونفس
        # الوظايف في التلاتة، الفرق في التقسيمة بس.
        # الشكل اللي مو اختاره: شريط أدوات فوق وجدول على عرض الصفحة
        self.variant = int(os.environ.get("ZAYNOX_MODELS_LAYOUT", "2") or 0)
        # D18: القايمة بتعرض اسم المزود، والـid بيتخزن جوه العنصر نفسه
        self.provBox.currentIndexChanged.connect(lambda _i: self._prov_changed(self.provBox.currentData() or ""))

        # 162: نفس السبب — صف بزرارين وaddStretch كان ممكن يخرج بره الحاوية.
        row2 = WrapRow(spacing=10)
        discBtn = QPushButton("اكتشف المجاني من OpenRouter")
        discBtn.setObjectName("ghostBtn")
        discBtn.clicked.connect(lambda: self.on_discover and self.on_discover())
        row2.addWidget(discBtn)
        chkBtn = QPushButton("افحص كل الحسابات")
        chkBtn.setObjectName("ghostBtn")
        chkBtn.clicked.connect(lambda: self.on_check_all and self.on_check_all())
        row2.addWidget(chkBtn)
        al.addWidget(row2)

        self._prov_data = []
        self._discover = None
        self._check_all = None
        self.on_add = None
        self.on_delete = None
        self.on_toggle = None
        self.on_rotate = None
        self.on_probe = None
        self.on_refresh = None
        self.on_test = None
        self.on_discover = None
        self.on_check_all = None
        self.suggest_data = []
        self.keyIn.textChanged.connect(self._guess_provider)

    def _take_add_card(self):
        w = getattr(self, "addWrap", None)
        if w is None:
            return QWidget()
        lay = self.layout()
        if lay is not None and lay.indexOf(w) >= 0:
            lay.removeWidget(w)
        w.setVisible(True)
        return w

    @staticmethod
    def _clear_bg(w):
        """QWidget العادي بياخد خلفية النافذة من الـQSS، فبيبان كمستطيل بلون الصفحة
        جوه كارت أبيض. الغلاف لازم يبقى شفاف."""
        try:
            w.setStyleSheet("background: transparent;")
            w.setAttribute(Qt.WA_TranslucentBackground, True)
        except Exception:
            pass
        return w

    def _sec_head(self, title, sub=""):
        """رأس قسم: عنوان بوزن تقيل وسطر توضيحي أفتح، عشان الصفحة يبقى لها هرمية."""
        w = QWidget()
        lay = QVBoxLayout(w)
        lay.setContentsMargins(2, 4, 2, 2)
        lay.setSpacing(2)
        self._clear_bg(w)
        t = QLabel(title)
        t.setObjectName("section")
        # عنوان القسم بيتلف بدل ما يوسّع الصفحة: النص الطويل كان بيفرض حد أدنى
        # على عرض الكارت، فالصفحة تطلع أوسع من النافذة والزرار يقع بره الشاشة.
        t.setWordWrap(True)
        t.setMinimumWidth(1)
        lay.addWidget(t)
        if sub:
            d = QLabel(sub)
            d.setObjectName("projMeta")
            d.setWordWrap(True)
            lay.addWidget(d)
        return w

    def _vline(self):
        f = QFrame()
        f.setFrameShape(QFrame.VLine)
        f.setFixedWidth(1)
        try:
            f.setStyleSheet("QFrame{background:%s;}" % zn_card_border())
        except Exception:
            pass
        return f

    def _variant_containers(self):
        """يبني حاويات التقسيمة قبل أي بلوك، فالترتيب بيتحسب مرة واحدة صح.

        مفيش إعادة ترتيب بعد الرندر: البلوكات بتتضاف على مكانها من الأول، فمفيش
        جغرافيا قديمة ولا تراكب.
        """
        v = int(getattr(self, "variant", 0) or 0)
        self._vz = {}
        self._vbar = None
        self._vlate = []
        if v == 1:
            self.bodyLay.setContentsMargins(16, 0, 16, 0)
        if v == 1:
            wrap = QWidget()
            wrap.setProperty("modelsVariant", 1)
            hl = QHBoxLayout(wrap)
            hl.setContentsMargins(0, 0, 0, 0)
            hl.setSpacing(16)
            main = QWidget()
            main.setSizePolicy(QSizePolicy.Expanding, QSizePolicy.Preferred)
            ml = QVBoxLayout(main)
            ml.setContentsMargins(0, 0, 0, 0)
            ml.setSpacing(12)
            ml.addWidget(self._sec_head("المزودين", "كل مزود وحالته وعدد الحسابات والموديلات بتاعته"))
            side = QWidget()
            side.setFixedWidth(200)
            sl = QVBoxLayout(side)
            sl.setContentsMargins(0, 0, 0, 0)
            sl.setSpacing(10)
            sl.addWidget(self._sec_head("نظرة سريعة", "الأرقام اللي بتفرق"))
            hl.addWidget(main, 1)
            hl.addWidget(side, 0)
            self.bodyLay.addWidget(wrap)
            self._vz = {"providers": ml, "accounts": ml, "overview": sl}
            self._vside = sl
        elif v == 2:
            # عنوان القسم والزرارين على سطر واحد، والأرقام سطر رفيع تحته:
            # مفيش كارت فوق الجدول بياخد مساحة ولا بيغطي أول صف
            bar = QWidget()
            # شفاف ومقيّد بالغلاف: قاعدة شفافة على الأب بتتسرّب للأزرار جواه
            # فتمسح لون الزرار الأساسي
            bar.setObjectName("modelsBar")
            bar.setAttribute(Qt.WA_TranslucentBackground, True)
            bar.setStyleSheet("QWidget#modelsBar{background: transparent;}")
            # 154: على ويندوز الأزرار كانت بتطلع 16 بكسل بره الشمال لأن عنوان
            # القسم ماكانش يقدر يضيق. الصف بقى WrapRow: يلف تحت بعضه لما المتاح
            # مايكفيش، والحد الأدنى بقى أوسع عنصر مش مجموع الصف.
            # 156: الهيدر ثابت على كل عرض: سطر العنوان والوصف، وتحته سطر الزراير.
            # مفيش WrapRow ولا حساب عرض ديناميكي: أي حساب بيسيب الهيدر على الحد
            # بالظبط، فأي فرق خط (ويندوز، رانر، جهاز تاني) يقلبه سطرين أو يزق
            # الزرار بره الشاشة. ترتيب ثابت ما بيتغيّرش مهما كانت الخطوط.
            _barlay = QVBoxLayout(bar)
            _barlay.setContentsMargins(0, 6, 0, 0)
            _barlay.setSpacing(8)
            _head = self._sec_head("المزودين", "الحالة والحسابات والموديلات لكل مزود")
            for _lb in _head.findChildren(QLabel):
                _lb.setWordWrap(True)
            _barlay.addWidget(_head)
            # 160: صف الزراير WrapRow بيلف لما مجموع الحد الأدنى للعرض ما يكفيش.
            # قبل كده كان QHBoxLayout بمحاذاة يمين: لما المساحة تقل عن مجموع
            # الزراير، المحاذاة بتزحزحهم لبره الشمال (x=-16 على ويندوز) بدل ما
            # الصف يلف. الحاوية بتاخد sizeHint الزرار بعد الستايل، فالزرار بيبقى
            # جوه حدود النافذة بالكامل.
            btnbox = WrapRow(spacing=8)
            btnbox.setObjectName("btnBox")
            btnbox.setAttribute(Qt.WA_TranslucentBackground, True)
            btnbox.setStyleSheet("QWidget#btnBox{background: transparent;}")
            _barlay.addWidget(btnbox)
            self.bodyLay.addWidget(bar)
            self._vbar = btnbox
            self._vnums = QLabel("")
            self._vnums.setObjectName("projMeta")
            self._vnums.setWordWrap(True)
            self._vnums.setMinimumWidth(1)
            self.bodyLay.addWidget(self._vnums)
            self._vz = {}
        elif v == 3:
            tabs = QTabWidget()
            tabs.setProperty("modelsVariant", 3)
            tabs.setObjectName("modelsTabs")
            tabs.setDocumentMode(True)
            vz = {}
            for title, zone, sub in (("نظرة عامة", "overview", "الأرقام والفحص الذاتي والاستخدام"),
                                     ("المزودين", "providers", "كل مزود وحالته والموديلات المتاحة منه"),
                                     ("الحسابات", "accounts", "المفاتيح المحفوظة وإضافة حساب جديد")):
                page = QWidget()
                outer = QVBoxLayout(page)
                outer.setContentsMargins(4, 14, 4, 4)
                outer.setSpacing(0)
                inner = QWidget()
                # الارتفاع على قد المحتوى: من غير كده الكارت الأول بيتمدد ويبقى
                # فراغ جواه بدل ما الصفحة تبان مصممة
                inner.setSizePolicy(QSizePolicy.Preferred, QSizePolicy.Maximum)
                pl = QVBoxLayout(inner)
                pl.setContentsMargins(0, 0, 0, 0)
                pl.setSpacing(12)
                pl.addWidget(self._sec_head(title, sub))
                outer.addWidget(inner)
                vz[zone] = pl
                tabs.addTab(page, title)
            self.bodyLay.addWidget(tabs)
            self._vz = vz
        # الفورم بتاع الإضافة بيتحط في العمود الجانبي أو تبويب الحسابات
        if v == 1 and getattr(self, "_vside", None) is not None:
            # الفورم بيفضل تحت الصفحة بعرضه الكامل: عمود 200 بكسل بيقصّ خانه المفتاح
            self._vside.addStretch(1)
        elif v == 3 and self._vz.get("accounts") is not None:
            self._vz["accounts"].addWidget(self._take_add_card())

    def _upd_bulk_cnt(self, *_):
        """195: عدّاد المحدد بيتحدّث مع كل صندوق، ومفيش حالة مخفية."""
        n = len([1 for c in (getattr(self, "_accChecks", {}) or {}).values() if c.isChecked()])
        lbl = getattr(self, "_bulkCnt", None)
        if lbl is not None:
            lbl.setText(("%d حساب متحدد" % n) if n else "مفيش حساب متحدد")

    def _bulk(self, enabled):
        """195: طلب واحد للسيرفر بكل المحدد، زي المسار اللي الويب بيستخدمه."""
        ids = [i for i, c in (getattr(self, "_accChecks", {}) or {}).items() if c.isChecked()]
        lbl = getattr(self, "_bulkCnt", None)
        if not ids:
            if lbl is not None:
                lbl.setText("اختار حساب واحد على الأقل من الصناديق")
            return
        r = api("/api/accounts/toggle-bulk", {"ids": ids, "enabled": bool(enabled)})
        if isinstance(r, dict) and r.get("ok"):
            if lbl is not None:
                lbl.setText(r.get("message") or "اتغيّرت حالة الحسابات")
            self._last_refresh_sig = None
            if callable(getattr(self, "on_refresh", None)):
                self.on_refresh()
        elif lbl is not None:
            lbl.setText((LAST_ERROR or {}).get("text") or "مش عارف أعدّل الحسابات دلوقتي")

    def _save_meta(self, aid, tags, color, note):
        """179 + 180: بيحفظ الوسوم واللون والملاحظة للحساب، والمفتاح نفسه مايتلمسش."""
        tg = [t.strip() for t in (tags or "").split(",") if t.strip()]
        r = api("/api/accounts/meta/set", {"id": aid, "tags": tg, "color": color or "", "note": note or ""})
        if r is None:
            self._metaMsg = api_fail_text("/api/accounts/meta/set")
        else:
            self._metaMsg = "اتحفظ"
        data = getattr(self, "_lastData", None)
        if data:
            self.render(data[0], data[1], data[2])

    def _on_search(self, text):
        """185: الفلتر بيعيد رسم نفس القايمة على البيانات المحمّلة، من غير أي نداء."""
        self._searchText = (text or "").strip()
        data = getattr(self, "_lastData", None)
        if not data:
            return
        self.render(data[0], data[1], data[2])

        # ارتفاع الكارت بيتحسب على عدد الصفوف الظاهرة، فلازم يتقاس تاني بعد الفلترة
        try:
            _fit_sections(self.window())
        except Exception:
            pass

    def _fill_bar(self, strip):
        """الأرقام سطر رفيع جنب عنوان القسم، والزرارين في نفس السطر.

        قبل كده كان كارت أرقام فوق الجدول بياخد مساحة وبيدفع الجدول لتحت؛
        دلوقتي الأرقام سطر واحد ملوّن بالباهت والجدول بيبدأ فوراً تحته.
        """
        nums = list(getattr(self, "_nums", []) or [])
        try:
            self._vnums.setText(" · ".join("%s %s" % (n, c) for n, c in nums))
        except Exception:
            pass
        bl = self._vbar
        if bl is not None:
            # الزرارين بيتعادوا كل رندر: القديم بيتشال عشان مايتكررش
            if hasattr(bl, "clear") and not hasattr(bl, "takeAt"):
                bl.clear()
            else:
                while bl.count():
                    it = bl.takeAt(0)
                    if it.widget() is not None:
                        it.widget().setParent(None)
        chk = getattr(self, "_chkBtn", None)
        if chk is not None and bl is not None:
            chk.setParent(None)
            chk.setMinimumHeight(32)
            chk.setObjectName("ghostBtn")
            bl.addWidget(chk)
            # 157: القياس بعد ما الزرار يبقى جوه الشجرة، فالستايل والخط مطبّقين
            _fit_btn_text(chk)
        addb = QPushButton("ضيف حساب +")
        addb.setObjectName("primaryBtn")
        addb.setMinimumHeight(32)
        addb.clicked.connect(lambda _=False: self._focus_add())
        if bl is not None:
            bl.addWidget(addb)
            _fit_btn_text(addb)
        # الكارت الأصلية بتتشال خالص: لو فضلت مخفية في مكانها القديم بتبان خلف السطر
        strip.setVisible(False)
        strip.setParent(None)
        strip.deleteLater()
        self._strip = None
        self._statCards = []

    def _avail_width(self):
        """العرض المتاح فعلًا للجدول جوه صفحة الإعدادات (مش عرض النافذة).

        السايدبار + هامش الصفحة بياخدوا 360px من عرض النافذة، والباقي هو اللي
        الجدول بيتحسب عليه. القياس ده ثابت قبل وبعد ما النافذة تترسم، عكس
        عرض الـviewport اللي بيكون لسه قديم أول مرة.
        """
        try:
            w = int(self.window().width() or 0)
        except Exception:
            w = 0
        if w <= 0:
            return 0
        return max(200, w - 360)

    def _add_block(self, w, zone):
        """يضيف بلوك للصفحة وهو عارف منطقه: overview / providers / accounts.

        المناطق دي هي اللي التقسيمات التانية بتعيد ترتيبها، فمفيش نسخة تانية من
        نفس الكود لكل تقسيمة.
        """
        try:
            w.setProperty("modelsZone", zone)
        except Exception:
            pass
        v = int(getattr(self, "variant", 0) or 0)
        if v == 2 and zone == "overview":
            if w is getattr(self, "_strip", None):
                self._fill_bar(w)
            else:
                # شريط الأدوات لازم يبقى فوق الجدول على طول: البلوكات دي بتتأجل
                # لبعد الجدول بدل ما تقف بينه وبين الشريط
                self._vlate.append(w)
            return w
        if v == 1 and zone == "overview" and w is getattr(self, "_strip", None):
            sl = getattr(self, "_vside", None)
            if sl is not None:
                for c in list(getattr(self, "_statCards", [])):
                    c.setParent(None)
                    sl.addWidget(c)
                chk = getattr(self, "_chkBtn", None)
                if chk is not None:
                    chk.setParent(None)
                    chk.setMinimumHeight(44)
                    sl.addWidget(chk)
                w.hide()
                return w
        lay = (getattr(self, "_vz", {}) or {}).get(zone)
        if lay is None:
            lay = self.bodyLay
        lay.addWidget(w)
        return w

    def _make_disc_card(self):
        """195: كارت الاكتشاف: عنوان، ثم صف للزر لوحده، ثم سطر النتيجة كامل العرض.

        الكارت بيتبني مرة واحدة ويفضل عبر إعادة الرسم، فالنص مش بيضيع مع أي
        تحديث ولا بيرسم فوق قسم المزودين.
        """
        card = QFrame()
        card.setObjectName("card")
        cl = QVBoxLayout(card)
        cl.setContentsMargins(16, 16, 16, 16)
        cl.setSpacing(8)
        t = QLabel("اكتشاف المجاني")
        t.setObjectName("section")
        cl.addWidget(t)
        dRow = QHBoxLayout()
        dRow.setSpacing(10)
        self.discBtn = QPushButton("ابحث عن مزودين وموديلات مجانية")
        self.discBtn.setObjectName("ghostBtn")
        self.discBtn.setToolTip("بيقرا كتالوج عام، ويجرب كل موديل مجاني عند المزودين اللي عندك مفاتيحهم، ومابيضيفش غير اللي بيرد")
        self.discBtn.clicked.connect(self._discover_free)
        dRow.addWidget(self.discBtn)
        dRow.addStretch(1)
        cl.addLayout(dRow)
        self.discLbl = QLabel(self._discTxt or "لسه مفيش بحث. الزر بيدور على موديلات مجانية جديدة عند المزودين اللي عندك.")
        self.discLbl.setObjectName("projMeta")
        self.discLbl.setWordWrap(True)
        self.discLbl.setMinimumWidth(1)
        self.discLbl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        self.discLbl.setVisible(bool(self._discTxt))
        cl.addWidget(self.discLbl)
        self.discCard = card
        return card

    def _disc_fit(self):
        """195: ارتفاع سطر النتيجة بيتحسب من النص نفسه ومن عرض الكارت.

        QLabel بـwordWrap جوه كارت في سكرول مابيديش ارتفاعه الحقيقي قبل ما
        يتعرض، فالنص كان بيترسم بره الكارت فوق القسم اللي تحته.
        """
        lbl = getattr(self, "discLbl", None)
        if lbl is None:
            return
        if not self._discTxt:
            lbl.setMinimumHeight(0)
            return
        w = lbl.width() or (getattr(self, "discCard", None).width() - 40 if getattr(self, "discCard", None) else 0) or 600
        w = max(120, int(w))
        try:
            br = lbl.fontMetrics().boundingRect(QRect(0, 0, w, 10000), int(Qt.TextWordWrap), self._discTxt)
            lbl.setMinimumHeight(int(br.height()) + 4)
        except Exception:
            lbl.setMinimumHeight(0)
        # الكارت لازم يعيد حساب ارتفاعه قبل أي رسم، وإلا النص بيطلع بره حدوده
        try:
            lbl.updateGeometry()
            card = getattr(self, "discCard", None)
            if card is not None and card.layout() is not None:
                card.layout().activate()
                card.updateGeometry()
            body = self.scroll.widget() if getattr(self, "scroll", None) is not None else None
            if body is not None:
                body.updateGeometry()
            self.bodyLay.activate()
        except Exception:
            pass

    def _disc_set(self, txt, busy=None):
        """النص بيتحفظ في حالة الصفحة قبل أي رسم، فالرندر يقدر يعيده زي ما هو."""
        self._discTxt = txt or ""
        if busy is not None:
            self._discBusy = bool(busy)
        lbl = getattr(self, "discLbl", None)
        if lbl is not None:
            lbl.setText(self._discTxt or "لسه مفيش بحث. الزر بيدور على موديلات مجانية جديدة عند المزودين اللي عندك.")
            lbl.setVisible(bool(self._discTxt))
            lbl.updateGeometry()
        btn = getattr(self, "discBtn", None)
        if btn is not None:
            btn.setEnabled(not self._discBusy)
        self._disc_fit()
        try:
            QTimer.singleShot(0, self._disc_fit)
        except Exception:
            pass

    def _discover_free(self):
        """193: بيشغّل الاكتشاف ويعرض النتيجة بشكل مفهوم. النداء على خيط تاني عشان
        الشاشة ماتتجمّدش، والكتابة في اللابل بترجع على خيط الواجهة."""
        self._disc_set("بيدور على موديلات مجانية جديدة ويجرب كل واحد…", busy=True)

        def work():
            res = api("/api/models/discover-free", payload={}, timeout=180) or {}
            if res.get("error") or res.get("note"):
                txt = "الاكتشاف مكملش: " + str(res.get("error") or res.get("note"))
            else:
                lines = ["اتطابق %d مزود من %d في الكتالوج" % (int(res.get("matched") or 0), int(res.get("catalog_providers") or 0)),
                         "موديلات جديدة اتجربت: %d" % int(res.get("candidates") or 0),
                         "اتضاف وشغال: %d" % len(res.get("working") or []),
                         "اتقفل: %d" % len(res.get("failed") or [])]
                for w in (res.get("working") or [])[:6]:
                    lines.append("+ " + str(w))
                for f in (res.get("failed") or [])[:6]:
                    lines.append("- " + str(f))
                txt = "\n".join(lines)
            try:
                self.discDone.emit(txt)
            except Exception:
                pass

        self.discDone.connect(self._on_disc_done)
        threading.Thread(target=work, daemon=True).start()

    def _on_disc_done(self, txt):
        # 195: النتيجة بتتحفظ في حالة الصفحة والكارت بيعيد رسمها، فمفيش أي
        # قياس ارتفاع يدوي ولا تراكب مع قسم المزودين.
        self._disc_set(txt, busy=False)

    def _toggle_add(self):
        self._add_touched = True
        show = not self.addBody.isVisible()
        self.addBody.setVisible(show)
        self.addToggle.setText("اقفل" if show else "افتح")

    def resizeEvent(self, e):
        super().resizeEvent(e)
        # الفورم بيفضل مقفول لحد ما المستخدم يطلبه بنفسه. قبل كده كان بيفتح لوحده على
        # أي شاشة 700 بكسل أو أطول، فيغطي الجدول من أول ما الصفحة تفتح.
        if not getattr(self, "_add_touched", False) and self.addBody.isVisible():
            self.addBody.setVisible(False)
            self.addToggle.setText("افتح")

    def _focus_add(self, pid=None):
        """لوحة «ضيف حساب» بتفتح جوه الصفحة نفسها، فوق الجدول، وسكرول الصفحة بيوديك لها.

        قبل كده كانت QDialog في نافذة تانية، فالزرار اللي المستخدم بيدوس عليه
        بيفتح أزرار مكانها مش مكان الدوس. دلوقتي هي جزء من الصفحة: بتظهر أول
        حاجة تحت شريط الأدوات، وسكرول الصفحة (الظاهر) هو اللي بيوصّلها.
        """
        self._addTrigger = self.window().focusWidget() if self.window() is not None else None
        lay = self.layout()
        if lay is not None and lay.indexOf(self.addWrap) < 0:
            try:
                lay.insertWidget(0, self.addWrap)
            except Exception:
                pass
        self.addWrap.show()
        self.addBody.setVisible(True)
        self._add_touched = True
        try:
            if pid:
                for i, pd in enumerate(getattr(self, "_prov_data", []) or []):
                    if pd.get("id") == pid:
                        self.provBox.setCurrentIndex(i)
                        break
        except Exception:
            pass
        # الصفحة تتظبط ارتفاعها، والسكرول ينزل على اللوحة
        try:
            win = self.window()
            if win is not None:
                _fit_sections(win)
                wrap = getattr(win, "nav_pages", {}).get("settings")
                if wrap is not None:
                    wrap.scroll.ensureWidgetVisible(self.addWrap, 8, 8)
        except Exception:
            pass
        self.keyIn.setFocus()

    def _close_add(self):
        """إغلاق لوحة الإضافة: تختفي، والتركيز يرجع للزرار اللي فتحها."""
        w = getattr(self, "addWrap", None)
        if w is not None:
            w.hide()
        t = getattr(self, "_addTrigger", None)
        if t is not None:
            try:
                t.setFocus()
            except Exception:
                pass
        self._addTrigger = None

    def _close_add(self):
        """إغلاق لوحة الإضافة: تختفي، والتركيز يرجع للزرار اللي فتحها."""
        ovl = getattr(self, "_ovl", None)
        if ovl is not None:
            ovl.hide()
        t = getattr(self, "_addTrigger", None)
        if t is not None:
            try:
                t.setFocus()
            except Exception:
                pass
        self._addTrigger = None

    def render(self, data, probe=None, suggest=None):
        if suggest is not None:
            self.suggest_data = suggest
        # 185: الفلتر محلي على نفس البيانات المعروضة، مفيش مسار جديد
        self._lastData = (data, probe, suggest)
        disc = getattr(self, "discCard", None)
        while self.bodyLay.count():
            it = self.bodyLay.takeAt(0)
            w = it.widget()
            if w is not None and w is disc:
                # كارت الاكتشاف بيفضل: بيتشال من اللستة بس مش بيتمسح
                continue
            if w:
                w.hide()
                w.setParent(None)
                w.deleteLater()
            elif it.layout():
                sub = it.layout()
                while sub.count():
                    sit = sub.takeAt(0)
                    if sit.widget():
                        sw = sit.widget()
                        sw.hide()
                        sw.setParent(None)
                        sw.deleteLater()

        self._variant_containers()
        if disc is not None:
            self.bodyLay.addWidget(disc)
            disc.show()
            try:
                QTimer.singleShot(0, self._disc_fit)
            except Exception:
                pass
        provs = data.get("providers", [])
        accs = data.get("accounts", [])
        if not accs:
            invite = QFrame()
            invite.setObjectName("card")
            il = QVBoxLayout(invite)
            il.setContentsMargins(16, 16, 16, 16)
            il.setSpacing(8)
            it1 = QLabel("مفيش حسابات لسه")
            it1.setObjectName("emptyTitle")
            it2 = QLabel("اضغط «افتح» في خانة «ضيف حساب جديد» تحت، وحط مفتاح أول مزود. البرنامج هيفحص الموديلات لوحده بعد كده.")
            it2.setObjectName("emptySub")
            it2.setWordWrap(True)
            it2.setMinimumWidth(1)
            il.addWidget(it1)
            il.addWidget(it2)
            self._add_block(invite, "overview")

        # تصميم (ب): شريط ملخص + جدول واحد للمزودين، بدل كروت متفرقة
        def _accs_of(pid):
            return [a for a in accs if a.get("Provider", a.get("provider")) == pid]

        def _live(a):
            return a.get("Enabled", True) and not a.get("Invalid") and not a.get("CooldownUntil")

        live = [p for p in provs if any(_live(a) for a in _accs_of(p.get("id", "")))]
        ready = [p for p in provs if p.get("keyless")]  # works with no account and no key
        need_key = [p for p in provs if not _accs_of(p.get("id", "")) and not p.get("keyless")]
        stopped = [p for p in provs if p not in live and p not in need_key]

        strip = QFrame()
        strip.setObjectName("card")
        sl = QHBoxLayout(strip)
        sl.setContentsMargins(18, 12, 18, 12)
        sl.setSpacing(26)
        # تلات كروت بنفس العرض بالظبط: كل واحد بياخد نفس الـstretch، والمحتوى في نصّه
        cards = QHBoxLayout()
        cards.setSpacing(12)
        self._nums = []
        self._statCards = []
        for num, cap in (("%d / %d" % (len(live) + len(ready), len(provs)), "مزودين متصلين"),
                         (str(len(accs)), "حسابات محفوظة"),
                         (str(len(need_key)), "محتاجين مفتاح")):
            card = QFrame()
            card.setObjectName("statCard")
            cv = QVBoxLayout(card)
            cv.setContentsMargins(14, 12, 14, 12)
            cv.setSpacing(4)
            n = QLabel(num)
            n.setObjectName("bigStat")
            n.setAlignment(Qt.AlignCenter)
            c = QLabel(cap)
            c.setObjectName("projMeta")
            c.setAlignment(Qt.AlignCenter)
            cv.addWidget(n)
            cv.addWidget(c)
            cards.addWidget(card, 1)
            self._nums.append((num, cap))
            self._statCards.append(card)
        sl.addLayout(cards, 1)
        chk = QPushButton("افحص المفاتيح")
        chk.setObjectName("ghostBtn")
        chk.setToolTip("بيجرب كل حساب ويوريك مين شغال ومين واقع")
        chk.clicked.connect(lambda _=False: self._check_all and self._check_all())
        chk.setMinimumHeight(72)  # نفس ارتفاع الكروت، مش طاير فوقهم
        sl.addWidget(chk, 0)
        self._strip = strip
        self._chkBtn = chk
        self._add_block(strip, "overview")

        # 213: كارت الاكتشاف كان بلوك overview فبيتأجل لآخر الصفحة، فيبقى بعيد عن
        # خانة البحث بفراغ كبير. مكانه الطبيعي فوق خانة البحث على طول.
        # 185: بحث في قايمة المزودين — بيفلتر بالاسم أو الـid
        srow = QHBoxLayout()
        srow.setSpacing(8)
        sbox = QLineEdit(getattr(self, "_searchText", ""))
        sbox.setPlaceholderText("ابحث عن مزود بالاسم…")
        sbox.setAccessibleName("البحث عن مزود")
        sbox.setClearButtonEnabled(True)
        sbox.textChanged.connect(self._on_search)
        self._searchBox = sbox
        srow.addWidget(sbox, 1)
        self._searchCount = QLabel("")
        self._searchCount.setObjectName("projMeta")
        srow.addWidget(self._searchCount)
        _sroww = QWidget()
        # 213: الهوامش الافتراضية للّاي أوت (9 من كل ناحية) كانت بتضيف ~18 بكسل فوق
        # الـ16 بتاعة الأقسام، فالفراغ بين كارت الاكتشاف وخانة البحث يبان كبير.
        srow.setContentsMargins(0, 0, 0, 0)
        _sroww.setLayout(srow)
        self._add_block(_sroww, "providers")

        table = QFrame()
        table.setObjectName("card")
        tl = QVBoxLayout(table)
        tl.setContentsMargins(18, 12, 18, 12)
        tl.setSpacing(0)
        head = QHBoxLayout()
        head.setSpacing(8)
        # في تقسيمة العمودين الجدول بياخد عمود أضيق، فالأرقام بتتحول لسطر تحت اسم
        # المزود بدل عمودين كاملين: نفس المعلومة على عرض أقل
        # الجدول بيضيق جوه صفحة الإعدادات (سايدبار + تاب داخلي)، فبنختار الأعمدة
        # على العرض المتاح فعلًا مش على عرض النافذة، وإلا اسم المزود بيتقص
        # العرض المتاح جوه الصفحة هو اللي بيحدد الأعمدة، مش عرض النافذة
        compact = int(getattr(self, "variant", 0) or 0) == 1 or self._avail_width() < 600
        self._colw = (96, 104) if compact else (104, 112, 132)
        heads = (("المزود", 0), ("الحالة", 96), ("", 104)) if compact else \
                (("المزود", 0), ("الحالة", 104), ("الحسابات · الموديلات", 112), ("", 132))
        for txt, wd in heads:
            h = QLabel(txt)
            h.setObjectName("tableHead")
            if wd:
                h.setFixedWidth(wd)
                head.addWidget(h)
            else:
                head.addWidget(h, 1)
        tl.addLayout(head)
        if not provs:
            ep = QLabel("لسه مفيش مزودين متظبطين — البرنامج بيدور على OpenCode تلقائي أول ما يتثبت على جهازك، ولو عندك مفتاح API ضيفه تحت.")
            ep.setObjectName("emptyTitle")
            ep.setAlignment(Qt.AlignCenter)
            ep.setWordWrap(True)
            tl.addWidget(ep)
        _q = (getattr(self, "_searchText", "") or "").strip().lower()
        _shown = 0
        for p in provs:
            if _q and _q not in (str(p.get("name") or "") + " " + str(p.get("id") or "")).lower():
                continue
            _shown += 1
            pid = p.get("id", "")
            mine = _accs_of(pid)
            row = QFrame()
            row.setStyleSheet("QFrame{border-bottom:1px solid %s;}" % zn_card_border())
            # أقل ارتفاع للصف، والصف بيكبر لو الاسم احتاج سطرين كاملين. قبل كده
            # كان ارتفاع ثابت، فالسطر التاني من الاسم كان بيتقص ويتراكب مع اللي تحته.
            row.setMinimumHeight(56 if compact else 64)
            rowLay = QVBoxLayout(row)
            rowLay.setContentsMargins(0, 6, 0, 6)
            rowLay.setSpacing(4)
            rl = QHBoxLayout()
            rowLay.addLayout(rl)
            rl.setSpacing(8)
            nm = QHBoxLayout()
            nm.setSpacing(8)
            nm.addWidget(provider_dot(pid, p.get("name") or pid))
            _nm = provider_name(p.get("name") or pid)
            if len(_nm) > 34:
                _nm = _nm[:33].rstrip() + "…"
            name = QLabel(_nm)
            name.setObjectName("projName")
            name.setWordWrap(True)
            name.setMinimumWidth(1 if compact else 150)
            # الاسم بيلف على سطرين والصف بيكبر معاه. قبل كده كان فيه سقف ارتفاع
            # ثابت، فعند 900×620 السطر التاني كان بيتقص في نصه ويتراكب مع الصف اللي تحته.
            name.setMinimumHeight(0)
            name.setMaximumHeight(16777215)
            name.setToolTip(provider_name(p.get("name") or pid))
            name.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            if compact:
                ncol = QVBoxLayout()
                ncol.setSpacing(1)
                ncol.addWidget(name)
                sub = QLabel("%d حسابات · %d موديل" % (len(mine), int(p.get("model_count", p.get("ModelCount", 0)) or len(p.get("static_models") or []))))
                sub.setObjectName("projMeta")
                sub.setWordWrap(True)
                ncol.addWidget(sub)
                nm.addLayout(ncol, 1)
            else:
                nm.addWidget(name, 1)
            rl.addLayout(nm, 1)
            if p.get("keyless"):
                st = Pill("جاهز", "ok")
            elif p in live:
                st = Pill("متصل", "ok")
            elif mine:
                st = Pill("متوقف", "err")
            else:
                st = Pill("محتاج مفتاح", "warn")
            st.setFixedWidth(96 if compact else 104)
            rl.addWidget(st, 0, Qt.AlignRight)
            if compact:
                cnt = mc = None
            else:
                # عمود واحد للاتنين: «1 حساب · 12 موديل» بدل عمودين بياكلوا عرض الاسم
                _mcn = int(p.get("model_count", p.get("ModelCount", 0)) or len(p.get("static_models") or []))
                cnt = QLabel("%d حساب · %d موديل" % (len(mine), _mcn))
                cnt.setObjectName("projMeta")
                cnt.setFixedWidth(112)
                cnt.setAlignment(Qt.AlignCenter)
                cnt.setWordWrap(True)
                rl.addWidget(cnt)
            if mine:
                rot = QPushButton("التبديل مقفول" if not p.get("rotate_accounts") else "بيبدّل بين الحسابات")
                rot.setObjectName("ghostBtn")
                rot.setToolTip("لما يبقى مفتوح، البرنامج بيوزّع الطلبات على حسابات المزود ده بدل ما يفضل على واحد")
                rot.clicked.connect(lambda _=False, i=pid: self.on_rotate and self.on_rotate(i))
                rr = QHBoxLayout()
                rr.addStretch(1)
                rr.addWidget(rot)
                rowLay.addLayout(rr)
            act = QWidget()
            act.setFixedWidth(self._colw[-1])
            al2 = QHBoxLayout(act)
            al2.setContentsMargins(0, 0, 0, 0)
            if not mine:
                b = QPushButton("اربط حساب")
                b.setObjectName("ghostBtn")
                b.clicked.connect(lambda _=False, i=pid: self._focus_add(i))
            elif p in live:
                b = QPushButton("اختبر")
                b.setObjectName("ghostBtn")
                b.clicked.connect(lambda _=False: self._check_all and self._check_all())
            else:
                b = QPushButton("شغّله")
                b.setObjectName("ghostBtn")
                first = mine[0].get("ID", mine[0].get("id", ""))
                b.clicked.connect(lambda _=False, i=first: self.on_toggle and self.on_toggle(i))
            b.setObjectName("rowBtn")
            b.setFixedWidth(self._colw[-1])
            b.setMinimumHeight(30)
            b.setMaximumHeight(30)
            al2.addWidget(b)
            rl.addWidget(act)
            tl.addWidget(row)
        if getattr(self, "_searchCount", None) is not None:
            _txt = ("%d من %d مزود" % (_shown, len(provs))) if _q else ""
            self._searchCount.setText(_txt)
            # 213: عمود فاضي بياخد مساحة من خانة البحث فيبقى عرضها أقل من الكروت.
            # بيظهر بس لما يكون فيه نص.
            self._searchCount.setVisible(bool(_txt))
        self._add_block(table, "providers")

        sec2 = QLabel("الحسابات")
        sec2.setObjectName("section")
        self._add_block(sec2, "accounts")
        # 195: تشغيل/تعطيل مجموعة حسابات مرة واحدة
        self._accChecks = {}
        if accs:
            bb = QFrame()
            bb.setObjectName("card")
            # 150: العنوان والزرين في صف واحد كانوا بيفرضوا 426 بكسل على الكارت،
            # فصفحة الإعدادات تطلع أوسع من النافذة على 800. الزرين بقوا في صف
            # بيلف لوحده تحت العنوان.
            bbl = QVBoxLayout(bb)
            bbl.setContentsMargins(18, 10, 18, 10)
            bbl.setSpacing(8)
            _brow = QHBoxLayout()
            _brow.setSpacing(8)
            bt = QLabel("تشغيل أو تعطيل مجموعة")
            bt.setObjectName("cardTitle")
            _brow.addWidget(bt)
            self._bulkCnt = QLabel("مفيش حساب متحدد")
            self._bulkCnt.setObjectName("projMeta")
            self._bulkCnt.setWordWrap(True)
            self._bulkCnt.setMinimumWidth(1)
            _brow.addWidget(self._bulkCnt, 1)
            bbl.addLayout(_brow)
            _bbtns = WrapRow(spacing=8)
            _bbtns.setAttribute(Qt.WA_TranslucentBackground, True)
            for _en, _lbl in ((True, "فعّل المختار"), (False, "وقّف المختار")):
                _b = QPushButton(_lbl)
                _b.setObjectName("ghostBtn")
                _b.clicked.connect(lambda _=False, e=_en: self._bulk(e))
                _bbtns.addWidget(_b)
            bbl.addWidget(_bbtns)
            self._add_block(bb, "accounts")
        if not accs:
            a = QLabel("لسه مفيش حسابات — ضيف مفتاح API تحت")
            a.setObjectName("emptyTitle")
            a.setAlignment(Qt.AlignCenter)
            self._add_block(a, "accounts")
        for a in accs:
            card = QFrame()
            card.setObjectName("card")
            # افصل تعريف الحساب، حقول الملاحظات، والأزرار عشان الكارت يضيق من غير قص.
            cl = QVBoxLayout(card)
            cl.setContentsMargins(18, 12, 18, 12)
            cl.setSpacing(8)
            top = QHBoxLayout()
            top.setSpacing(8)
            col = QVBoxLayout()
            col.setSpacing(2)
            # اسم الحساب وسطر الميتا بيلفّوا: قبل كده النص الطويل كان بيفرض عرض
            # أكبر من مساحة الصفحة، فبار الموديلات كان يتزحزح بره النافذة عند 900
            lab = QLabel(a.get("Label", a.get("label", "")) or a.get("ID", a.get("id", "")))
            lab.setObjectName("projName")
            lab.setWordWrap(True)
            lab.setMinimumWidth(1)
            col.addWidget(lab)
            meta = QLabel(f"{provider_name(a.get('Provider', a.get('provider', '')))} · {a.get('KeyMask', a.get('key_mask', ''))} · {a.get('Requests', a.get('requests', 0))} طلب")
            meta.setObjectName("projMeta")
            meta.setWordWrap(True)
            meta.setMinimumWidth(1)
            col.addWidget(meta)
            if a.get("LastError"):
                err = QLabel(a["LastError"])
                err.setObjectName("projMeta")
                err.setWordWrap(True)
                err.setMinimumWidth(1)
                col.addWidget(err)
            top.addLayout(col, 1)
            if a.get("Invalid"):
                top.addWidget(Pill("مفتاح بايظ", "err"))
            elif not a.get("Enabled", True):
                top.addWidget(Pill("متوقف", "warn"))
            elif a.get("Verified"):
                # علامة «شغال» معناها إن المزود نفسه قبل المفتاح في فحص حقيقي
                top.addWidget(Pill("متأكد ✓", "ok"))
            else:
                top.addWidget(Pill("متضاف — مش متحقق", "warn"))
            if a.get("CooldownUntil"):
                cu = QLabel("موقوف لحد " + str(a["CooldownUntil"]).replace("T", " ")[:16])
                cu.setObjectName("projMeta")
                cu.setWordWrap(True)
                cu.setMinimumWidth(1)
                top.addWidget(cu)
            aid = a.get("ID", a.get("id", ""))
            _ck = QCheckBox()
            _ck.setToolTip("اختار الحساب ده للتشغيل أو التعطيل الجماعي")
            _ck.toggled.connect(self._upd_bulk_cnt)
            top.insertWidget(0, _ck)
            cl.addLayout(top)
            if isinstance(getattr(self, "_accChecks", None), dict):
                self._accChecks[aid] = _ck
            # 179 + 180: لون ووسوم وملاحظة على الحساب، محفوظة في /api/accounts/meta
            _meta = ((data.get("_meta") or {}).get(aid) or {})
            _colors = data.get("_meta_colors") or {}
            mrow = QHBoxLayout()
            mrow.setSpacing(8)
            cbox = QComboBox()
            cbox.setMinimumWidth(120)
            cbox.addItem("بدون لون", "")
            for _cn, _ch in (_colors or {}).items():
                cbox.addItem(_cn, _ch)
            _cur = _meta.get("color") or ""
            for _i in range(cbox.count()):
                if cbox.itemData(_i) == _cur:
                    cbox.setCurrentIndex(_i)
            mrow.addWidget(cbox)
            tagsIn = QLineEdit(", ".join(_meta.get("tags") or []))
            tagsIn.setPlaceholderText("وسوم، مفصولة بفاصلة")
            tagsIn.setMinimumWidth(60)
            tagsIn.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Fixed)
            mrow.addWidget(tagsIn, 1)
            noteIn = QLineEdit(_meta.get("note") or "")
            noteIn.setPlaceholderText("ملاحظة على الحساب")
            noteIn.setMinimumWidth(60)
            noteIn.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Fixed)
            mrow.addWidget(noteIn, 1)
            cl.addLayout(mrow)
            # 162: تلات زراير وaddStretch — بقت WrapRow عشان ما تخرجش بره الكارت.
            actions = WrapRow(spacing=6)
            saveMeta = QPushButton("حفظ")
            saveMeta.setObjectName("ghostBtn")
            saveMeta.clicked.connect(lambda _=False, i=aid, t=tagsIn, n=noteIn, c=cbox: self._save_meta(i, t.text(), c.currentData(), n.text()))
            actions.addWidget(saveMeta)
            togBtn = QPushButton("وقّفه" if a.get("Enabled", True) else "شغّله")
            togBtn.setObjectName("ghostBtn")
            togBtn.setToolTip("بتوقّف الحساب من غير ما تمسح مفتاحه، وتشغّله تاني في أي وقت")
            togBtn.clicked.connect(lambda _=False, i=aid: self.on_toggle and self.on_toggle(i))
            actions.addWidget(togBtn)
            delBtn = QPushButton("مسح")
            delBtn.setObjectName("ghostBtn")
            delBtn.clicked.connect(lambda _=False, i=aid: self.on_delete and self.on_delete(i))
            actions.addWidget(delBtn)
            cl.addWidget(actions)
            self.bodyLay.addWidget(card)

        sec3 = QLabel("نتيجة فحص الموديلات")
        sec3.setObjectName("section")
        self._add_block(sec3, "providers")
        pcard = QFrame()
        pcard.setObjectName("card")
        pl = QVBoxLayout(pcard)
        pl.setContentsMargins(16, 16, 16, 16)
        pl.setSpacing(8)
        probe = probe or {}
        working = probe.get("working") or []
        failures = probe.get("failures") or []
        if probe.get("running"):
            stl = QLabel("الفحص شغال دلوقتي… " + str(probe.get("done", 0)) + "/" + str(probe.get("total", 0)))
            stl.setObjectName("projMeta")
            pl.addWidget(stl)
        elif not working and not failures:
            stl = QLabel("لسه مفيش نتيجة فحص — دوس «افحص الموديلات دلوقتي» والبرنامج هيجرب كل موديل ويوريك الشغال منه بالاسم.")
            stl.setObjectName("projMeta")
            stl.setWordWrap(True)
            pl.addWidget(stl)
        else:
            stl = QLabel("شغال " + str(probe.get("ok", 0) + probe.get("limited", 0)) + " · واقع " + str(probe.get("failed", 0)))
            stl.setObjectName("projMeta")
            pl.addWidget(stl)
            for m in working:
                row = QHBoxLayout()
                nm = QLabel(str(m))
                nm.setObjectName("cellText")
                row.addWidget(nm)
                row.addStretch(1)
                row.addWidget(Pill("شغال ✓", "ok"))
                pl.addLayout(row)
            for f in failures:
                row = QHBoxLayout()
                col = QVBoxLayout()
                col.setSpacing(2)
                nm = QLabel(str(f.get("model", "")))
                nm.setObjectName("cellText")
                col.addWidget(nm)
                if f.get("reason"):
                    rs = QLabel(str(f["reason"]))
                    rs.setObjectName("projMeta")
                    col.addWidget(rs)
                row.addLayout(col, 1)
                row.addWidget(Pill("واقع", "err"))
                pl.addLayout(row)
        pbtn = QPushButton("افحص الموديلات دلوقتي")
        self.probeBtn = pbtn  # مقفول وهو بيفحص، فالدوسة بتبان فورًا
        pbtn.setObjectName("ghostBtn")
        pbtn.clicked.connect(lambda: self.on_probe and self.on_probe())
        pl.addWidget(pbtn)
        self._add_block(pcard, "overview")

        # today's request counter (parsed from today's real gateway log)
        ut = data.get("_usage_today") or {}
        if ut:
            ucard = QFrame()
            ucard.setObjectName("card")
            ul = QVBoxLayout(ucard)
            ul.setContentsMargins(16, 16, 16, 16)
            ul.setSpacing(4)
            utitle = QLabel("طلبات النهارده: " + str(ut.get("total", 0)))
            utitle.setObjectName("section")
            ul.addWidget(utitle)
            for prov, n in sorted((ut.get("per_provider") or {}).items()):
                pl2 = QLabel(prov + ": " + str(n))
                pl2.setObjectName("projMeta")
                ul.addWidget(pl2)
            self._add_block(ucard, "overview")

        # 191: سجل الاستخدام — أعمدة لكل يوم من اللوج الحقيقي، مش أرقام مزوّقة
        hist = data.get("_usage_hist") or {}
        days = hist.get("days") or []
        hcard = QFrame()
        hcard.setObjectName("card")
        hl = QVBoxLayout(hcard)
        hl.setContentsMargins(16, 16, 16, 16)
        hl.setSpacing(8)
        hh = QLabel("سجل الاستخدام")
        hh.setObjectName("cardTitle")
        hl.addWidget(hh)
        hs = QLabel("طلبات كل يوم من لوج البرنامج الحقيقي (آخر 14 يوم)")
        hs.setObjectName("projMeta")
        hs.setWordWrap(True)
        hs.setMinimumWidth(1)
        hl.addWidget(hs)
        if days:
            _mx = max([int(d.get("requests") or 0) for d in days] or [0]) or 1
            for d in days[-14:]:
                row = QHBoxLayout()
                row.setSpacing(8)
                dl = QLabel(str(d.get("date") or ""))
                dl.setObjectName("projMeta")
                dl.setMinimumWidth(86)
                row.addWidget(dl)
                bar = QFrame()
                bar.setFixedHeight(14)
                bar.setStyleSheet("QFrame{background:#4a7dff;border-radius:3px;}")
                # 150: البار 240 + عمود التاريخ 86 + عمود الأرقام كانوا بيفرضوا
                # 544 بكسل على الكارت، فالصفحة تطلع أوسع من النافذة على 800.
                bar.setFixedWidth(max(3, int(120 * (int(d.get("requests") or 0) / _mx))))
                row.addWidget(bar)
                row.addStretch(1)
                cnt = QLabel("%d طلب · %d فشل · %d مللي" % (int(d.get("requests") or 0),
                                                            int(d.get("failures") or 0),
                                                            int(d.get("avg_ms") or 0)))
                cnt.setObjectName("projMeta")
                cnt.setWordWrap(True)
                cnt.setMinimumWidth(1)
                cnt.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Preferred)
                row.addWidget(cnt)
                hl.addLayout(row)
            weeks = hist.get("weeks") or []
            if weeks:
                wk = weeks[0]
                wt = QLabel("الأسبوع %s: %d طلب في %d يوم" % (wk.get("week") or "", int(wk.get("requests") or 0), int(wk.get("days") or 0)))
                wt.setObjectName("projMeta")
                wt.setWordWrap(True)
                wt.setMinimumWidth(1)
                hl.addWidget(wt)
            tot = QLabel("إجمالي آخر 14 يوم: %d طلب" % int(hist.get("total_requests") or 0))
            tot.setObjectName("projMeta")
            hl.addWidget(tot)
        else:
            he = QLabel(hist.get("hint") or "مفيش استخدام متسجل لسه. أول ما الموديل يشتغل الأرقام هتظهر هنا.")
            he.setObjectName("projMeta")
            he.setWordWrap(True)
            he.setMinimumWidth(1)
            hl.addWidget(he)
        self._add_block(hcard, "overview")

        # active cooldowns with return times
        cds = (data.get("_cooldowns") or {}).get("items") or []
        if cds:
            ccard = QFrame()
            ccard.setObjectName("card")
            cl2 = QVBoxLayout(ccard)
            cl2.setContentsMargins(16, 16, 16, 16)
            cl2.setSpacing(4)
            ct = QLabel("موديلات موقوفة مؤقتا")
            ct.setObjectName("section")
            cl2.addWidget(ct)
            for it in cds[:20]:
                nm = str(it.get("key", "")).split("|")[-1]
                lb = QLabel(nm + " — يرجع " + str(it.get("until", "")))
                lb.setObjectName("projMeta")
                cl2.addWidget(lb)
            self._add_block(ccard, "providers")

        # batch account check results
        if self._check_all:
            for r0 in self._check_all:
                card0 = QFrame()
                card0.setObjectName("card")
                hl = QHBoxLayout(card0)
                hl.setContentsMargins(18, 10, 18, 10)
                nm = QLabel(str(r0.get("label", "")) + " (" + str(r0.get("provider", "")) + ")")
                nm.setObjectName("cellText")
                hl.addWidget(nm, 1)
                if r0.get("ok"):
                    hl.addWidget(Pill("شغال ✓ " + str(r0.get("models", 0)) + " موديل", "ok"))
                else:
                    hl.addWidget(Pill("فشل: " + str(r0.get("error", ""))[:60], "err"))
                self._add_block(card0, "providers")

        # discovered free models (live from OpenRouter's public catalog)
        if self._discover is not None:
            dcard2 = QFrame()
            dcard2.setObjectName("card")
            dv = QVBoxLayout(dcard2)
            dv.setContentsMargins(16, 16, 16, 16)
            dv.setSpacing(4)
            if not self._discover:
                dt2 = QLabel("مفيش موديلات مجانية معلنة دلوقتي")
                dt2.setObjectName("projMeta")
                dv.addWidget(dt2)
            else:
                dt2 = QLabel("موديلات مجانية مكتشفة دلوقتي من OpenRouter (قائمتهم العامة): " + str(len(self._discover)))
                dt2.setObjectName("section")
                dv.addWidget(dt2)
                for m in self._discover[:25]:
                    lb = QLabel(str(m.get("id", "")) + " — " + str(m.get("context", 0) // 1000) + "k سياق")
                    lb.setObjectName("projMeta")
                    dv.addWidget(lb)
            self._add_block(dcard2, "overview")

        dcard = QFrame()
        dcard.setObjectName("card")
        dl = QVBoxLayout(dcard)
        dl.setContentsMargins(16, 16, 16, 16)
        dl.setSpacing(8)
        dt = QLabel("الفحص الذاتي الشامل")
        dt.setObjectName("section")
        dl.addWidget(dt)
        dd = QLabel("فحص حقيقي لكل ميزة (مش قائمة ثابتة — كل ميزة بتسجل فحصها لوحدها). التقرير بيتكتب في مجلد diagnostics وبيتخفي منه أي مفاتيح أو بيانات شخصية. ابعت ملف latest.txt على واتساب لو حبيت.")
        dd.setObjectName("projMeta")
        dd.setWordWrap(True)
        dl.addWidget(dd)
        dbtn = QPushButton("شغّل الفحص الذاتي")
        dbtn.setObjectName("ghostBtn")
        dl.addWidget(dbtn)
        drep = QLabel("")
        drep.setObjectName("projMeta")
        drep.setWordWrap(True)
        dl.addWidget(drep)
        dsbtn = QPushButton("أرسل التشخيص لجيتهاب (repo خاص، اختياري)")
        dsbtn.setObjectName("ghostBtn")
        dl.addWidget(dsbtn)
        dauto = QCheckBox("أرسل تلقائيا بعد كل فحص (مقفول افتراضيا)")
        dl.addWidget(dauto)
        def run_selfcheck():
            drep.setText("الفحص شغال — بياخد حتى دقيقة…")
            def work():
                rep = api("/api/selfcheck", payload={}, timeout=180)
                if not rep:
                    QTimer.singleShot(0, lambda: drep.setText("الفحص مكملش — شوف ملف التقرير في مجلد diagnostics"))
                    return
                lines = ["ناجح %d | فاشل %d | مش متختبرش %d" % (rep.get("pass", 0), rep.get("fail", 0), rep.get("not_tested", 0))]
                for it in rep.get("items", []):
                    if it.get("status") != "pass":
                        lines.append("[%s] %s: %s" % (it.get("status"), it.get("id"), it.get("detail", "")))
                txt = "\n".join(lines[:14])
                QTimer.singleShot(0, lambda: drep.setText(txt))
            threading.Thread(target=work, daemon=True).start()
        def send_diag():
            drep.setText("بيتم الرفع…")
            def work():
                rep = api("/api/diagnostics/send", payload={}, timeout=60) or {}
                txt = rep.get("result") or rep.get("error") or "الرفع فشل — راجع الإعدادات"
                QTimer.singleShot(0, lambda: drep.setText(txt))
            threading.Thread(target=work, daemon=True).start()
        def toggle_auto():
            cfg = api("/api/diagnostics/config") or {}
            api("/api/diagnostics/config", payload={"repo": cfg.get("repo", ""), "token": "", "auto_send": dauto.isChecked()})
        dbtn.clicked.connect(run_selfcheck)
        dsbtn.clicked.connect(send_diag)
        dauto.clicked.connect(toggle_auto)
        self._add_block(dcard, "overview")

        usage = data.get("usage") or {}
        if any(v > 0 for v in usage.values()):
            secU = QLabel("الاستخدام لكل موديل")
            secU.setObjectName("section")
            self.bodyLay.addWidget(secU)
            ucard = QFrame()
            ucard.setObjectName("card")
            ul = QVBoxLayout(ucard)
            ul.setContentsMargins(16, 16, 16, 16)
            ul.setSpacing(4)
            for k in sorted(usage, key=lambda x: -usage[x]):
                if usage[k] <= 0:
                    continue
                row = QHBoxLayout()
                nm = QLabel(k)
                nm.setObjectName("cellText")
                nm.setLayoutDirection(Qt.LeftToRight)
                row.addWidget(nm)
                row.addStretch(1)
                row.addWidget(Pill(str(usage[k]) + " طلب", "ok"))
                ul.addLayout(row)
            note = QLabel("العدّاد بيتحفظ على جهازك وبيعدّي كل طلب شغال.")
            note.setObjectName("projMeta")
            ul.addWidget(note)
            self.bodyLay.addWidget(ucard)

        sug = self.suggest_data or []
        if sug:
            secS = QLabel("اقتراحات مزودين وأدوات (اتكشفت من الكتالوجات الرسمية وجهازك)")
            secS.setObjectName("section")
            secS.setWordWrap(True)
            secS.setMinimumWidth(1)
            self.bodyLay.addWidget(secS)
            scard = QFrame()
            scard.setObjectName("card")
            sl = QVBoxLayout(scard)
            sl.setContentsMargins(16, 16, 16, 16)
            sl.setSpacing(8)
            for it in sug:
                row = QHBoxLayout()
                col = QVBoxLayout()
                col.setSpacing(2)
                nm = QLabel(str(it.get("name", "")) + "  ·  " + str(it.get("kind", "")))
                nm.setObjectName("cellText")
                nm.setWordWrap(True)
                nm.setMinimumWidth(1)
                nm.setMinimumWidth(240)
                col.addWidget(nm)
                if it.get("how"):
                    hw = QLabel(str(it["how"]))
                    hw.setObjectName("projMeta")
                    hw.setWordWrap(True)
                    col.addWidget(hw)
                col.addStretch(1)
                row.addLayout(col, 1)
                # D08: نفس القاعدة — الحالة عربي بس، ولو رجعت إنجليزي بتتترجم قبل العرض
                _st_ar = sug_status_ar(it.get("status"))
                # 213: الشارة كلمة قصيرة، والنص الكامل سطر في العمود اللي بيلف —
                # النص الطويل كان بينضغط في عمود رأسي والكلام يتقطع.
                if _st_ar:
                    _sl = QLabel(_st_ar)
                    _sl.setObjectName("projMeta")
                    _sl.setWordWrap(True)
                    _sl.setMinimumWidth(1)
                    _sl.setMinimumWidth(240)
                    col.addWidget(_sl)
                row.addWidget(Pill("متظبط" if _st_ar == "متظبط" else "ناقص",
                                   "ok" if _st_ar == "متظبط" else "warn"), 0, Qt.AlignTop)
                sl.addLayout(row)
            noteS = QLabel("الاكتشاف قراءة بس من مسارات معروفة — مفيش أي تثبيت أو تغيير من غير زرار صريح منك.")
            noteS.setObjectName("projMeta")
            noteS.setWordWrap(True)
            sl.addWidget(noteS)
            # 213: المساحة الفاضية تحت الكارت كانت بتتوزّع بين الصفوف، فالسطور
            # تتباعد. المسافة كلها تحت، والصفوف ملزوقة فوق.
            sl.addStretch(1)
            self.bodyLay.addWidget(scard)

        # refresh the fixed add-form's provider list without wiping typed text
        self._prov_data = provs
        ids = [p.get("id", "") for p in provs]
        cur = self.provBox.currentData() or ""
        self.provBox.blockSignals(True)
        self.provBox.clear()
        for pid in ids:
            self.provBox.addItem(provider_name(pid), pid)
        if cur in ids:
            self.provBox.setCurrentIndex(ids.index(cur))
        self.provBox.blockSignals(False)
        self._prov_changed(self.provBox.currentData() or "")
        for w in getattr(self, "_vlate", []):
            self.bodyLay.addWidget(w)
        self.bodyLay.addStretch(1)

    # key shapes are hints only: the user can always override the dropdown
    KEY_PREFIXES = (("sk-or-", "openrouter"), ("nvapi-", "nvidia"), ("gsk_", "groq"),
                    ("AIza", "google"), ("hf_", "huggingface"))

    def _guess_provider(self, text):
        t = text.strip()
        for pref, pid in self.KEY_PREFIXES:
            if t.startswith(pref):
                ids = [p.get("id", "") for p in self._prov_data]
                if pid in ids and (self.provBox.currentData() or "") != pid:
                    self.provBox.setCurrentIndex(ids.index(pid))
                break
        # 105: شكل المفتاح من السيرفر، ومكتوب على الشاشة إنه تخمين مش تأكيد
        lbl = getattr(self, "guessLbl", None)
        if lbl is None:
            return
        if len(t) < 8:
            lbl.setText("")
            self._guessLast = ""
            return
        if t == getattr(self, "_guessLast", ""):
            return
        self._guessLast = t
        r = api("/api/account/guess-provider", {"key": t}) or {}
        if isinstance(r, dict) and r.get("guess"):
            lbl.setText("شكل المفتاح بيقول: %s (تخمين، اتأكد من القايمة)" % (r.get("name") or r.get("provider") or ""))
        else:
            lbl.setText("شكل المفتاح مش بيقول مزود معروف — اختار المزود بنفسك")

    def _prov_changed(self, pid):
        prov = next((p for p in self._prov_data if p.get("id") == pid), {})
        fields = prov.get("extra_fields") or []
        if fields:
            self.extraIn.setPlaceholderText(fields[0] + " — مطلوب للمزود ده")
            self.extraIn.show()
        else:
            self.extraIn.hide()
            self.extraIn.clear()
        steps = str(prov.get("steps") or "")
        signup = str(prov.get("signup") or "")
        txt = steps
        if signup:
            txt += ("\n" if txt else "") + "التسجيل: " + signup
        self.stepsLbl.setText(soft_urls(txt))

    def _extra(self):
        prov = next((p for p in self._prov_data if p.get("id") == self.provBox.currentText()), {})
        fields = prov.get("extra_fields") or []
        ex = {}
        if fields and self.extraIn.text().strip():
            ex[fields[0]] = self.extraIn.text().strip()
        return ex

    def _add(self):
        if self.on_add:
            self.on_add(self.provBox.currentData() or "", self.labelIn.text().strip(), self.keyIn.text().strip(), self._extra())

    def _test(self):
        if self.on_test:
            self.on_test(self.provBox.currentData() or "", self.keyIn.text().strip(), self._extra())


class GatesPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("الفحوصات")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("بيتأكد إن كل نقطة في الخطة متنفذة بكود حقيقي — فحص صحة الموديلات في «التشغيل»، وأخطاء الموديلات بتتسجل في «الأخطاء والدروس»")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        card = QFrame()
        card.setObjectName("card")
        cl = QHBoxLayout(card)
        cl.setContentsMargins(16, 16, 16, 16)
        cl.setSpacing(12)
        self.runBtn = QPushButton("شغّل الفحوصات")
        self.runBtn.setObjectName("primaryBtn")
        cl.addWidget(self.runBtn)
        note = QLabel("«مش مطبّق» مش بيتحسب نجاح — كل نقطة في الخطة لازم يقابلها كود وفحوصاتها تعدّي")
        note.setObjectName("projMeta")
        note.setWordWrap(True)
        cl.addWidget(note, 1)
        lay.addWidget(card)

        # z225: ملخص واحد يقول عدّى كام وفشل كام، والمتخطى بيتحسب فشل مش نجاح.
        self.sumLbl = QLabel("")
        self.sumLbl.setObjectName("projMeta")
        self.sumLbl.setWordWrap(True)
        self.sumLbl.hide()
        lay.addWidget(self.sumLbl)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(8)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)
        lay.addWidget(self.scroll, 1)

        self.on_run = None
        self.on_project = None
        self.runBtn.clicked.connect(lambda: self.on_run and self.on_run())
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def render(self, gates, ran, running=False, failed=False):
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()
        self.runBtn.setEnabled(not running)
        if not running:
            self.sumLbl.hide()
        if running:
            a = QLabel("شغال بيفحص… الفحص الحقيقي بياخد وقت")
            a.setObjectName("emptyTitle")
            a.setAlignment(Qt.AlignCenter)
            self.listLay.insertWidget(0, a)
            return
        if failed:
            # z225: السيرفر مردّش، فمفيش نتيجة. «خلص من غير نتايج» كانت بتقول إن
            # الفحص حصل وهو ماحصلش.
            empty_block(self.listLay, "الفحص ماقدرش يشتغل",
                        "طلب الفحص مارجعش من البرنامج، فمفيش نتيجة تتكتب. شغّله تاني.")
            return
        if not ran:
            empty_block(self.listLay, "الفحوصات لسه ماتشغلتش",
                        "شغّل الفحوصات الحقيقية على المشروع، وكل بند بيعدّي أو بيفشل هيتكتب هنا بالدليل.")
            return
        if not gates:
            empty_block(self.listLay, "الفحص خلص من غير نتايج",
                        "مفيش بند رجع من الفحص. لو المشروع لسه فاضي، شغّله تاني بعد ما يبقى فيه شغل.",
                        "شغّل الفحوصات", self.runBtn.click)
            return
        passed = 0
        failed_n = 0
        skipped = 0
        for g in gates:
            if not g.get("applicable", True):
                skipped += 1
                failed_n += 1
            elif g.get("passed"):
                passed += 1
            else:
                failed_n += 1
        line = "عدّى %d من %d" % (passed, len(gates))
        if failed_n:
            line += " — فشل %d" % failed_n
            if skipped:
                line += " (منهم %d مش مطبّق)" % skipped
        self.sumLbl.setText(line)
        self.sumLbl.show()

        for i, g in enumerate(gates):
            card = QFrame()
            card.setObjectName("card")
            cl = QVBoxLayout(card)
            cl.setContentsMargins(18, 12, 18, 12)
            cl.setSpacing(4)
            top = QHBoxLayout()
            name = QLabel(g.get("name", ""))
            name.setObjectName("projName")
            top.addWidget(name, 1)
            if not g.get("applicable", True):
                top.addWidget(Pill("مش مطبّق", "warn"))
            elif g.get("passed"):
                top.addWidget(Pill("عدّى ✓", "ok"))
            else:
                top.addWidget(Pill("فشل", "err"))
            cl.addLayout(top)
            for f in (g.get("findings") or [])[:5]:
                d = QLabel(str(f))
                d.setObjectName("projMeta")
                d.setWordWrap(True)
                cl.addWidget(d)
            self.listLay.insertWidget(i, card)


class RulesPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("القواعد")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("بتتحقن في كل طلب للموديل — rules injected into every model request")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        body = QWidget()
        body.setObjectName("specInner")
        bl = QVBoxLayout(body)
        bl.setContentsMargins(0, 0, 0, 0)
        bl.setSpacing(12)

        core = QFrame()
        core.setObjectName("card")
        c = QVBoxLayout(core)
        c.setContentsMargins(16, 16, 16, 16)
        c.setSpacing(8)
        h1 = QLabel("القواعد الأساسية (لكل المشاريع)")
        h1.setObjectName("projName")
        c.addWidget(h1)
        self.coreText = QTextEdit()
        self.coreText.setToolTip("القواعد الأساسية اللي بتتحقن في كل طلب للموديل (لكل المشاريع)")
        self.coreText.setAcceptRichText(False)
        self.coreText.setMinimumHeight(150)
        c.addWidget(self.coreText)
        self.coreBtn = QPushButton("احفظ القواعد الأساسية")
        self.coreBtn.setObjectName("primaryBtn")
        c.addWidget(self.coreBtn, 0, Qt.AlignLeft)
        bl.addWidget(core)

        proj = QFrame()
        proj.setObjectName("card")
        pl = QVBoxLayout(proj)
        pl.setContentsMargins(16, 16, 16, 16)
        pl.setSpacing(8)
        h2 = QLabel("قواعد المشروع الحالي")
        h2.setObjectName("projName")
        pl.addWidget(h2)
        self.projText = QTextEdit()
        self.projText.setToolTip("قواعد المشروع الحالي بس، وبتتضاف فوق القواعد الأساسية")
        self.projText.setAcceptRichText(False)
        self.projText.setMinimumHeight(120)
        pl.addWidget(self.projText)
        self.projBtn = QPushButton("احفظ قواعد المشروع")
        self.projBtn.setObjectName("primaryBtn")
        pl.addWidget(self.projBtn, 0, Qt.AlignLeft)
        note = QLabel("القواعد دي بتتحقن في كل طلب للموديل")
        note.setObjectName("projMeta")
        pl.addWidget(note)
        bl.addWidget(proj)

        self.msg = QLabel("")
        self.msg.setObjectName("projMeta")
        bl.addWidget(self.msg)
        er = QHBoxLayout()
        er.setSpacing(10)
        self.expRulesBtn = QPushButton("صدّر كل القواعد")
        self.expRulesBtn.setObjectName("ghostBtn")
        self.expRulesBtn.clicked.connect(lambda: self.on_export_rules and self.on_export_rules())
        er.addWidget(self.expRulesBtn)
        self.impRulesBtn = QPushButton("استورد من آخر تصدير")
        self.impRulesBtn.setObjectName("ghostBtn")
        self.impRulesBtn.clicked.connect(lambda: self.on_import_rules and self.on_import_rules())
        er.addWidget(self.impRulesBtn)
        er.addStretch(1)
        bl.addLayout(er)
        bl.addStretch(1)
        scroll.setWidget(body)
        lay.addWidget(scroll, 1)

        self.on_save = None
        self.on_project = None
        self.on_export_rules = None
        self.on_import_rules = None
        self.coreBtn.clicked.connect(lambda: self.on_save and self.on_save("core"))
        self.projBtn.clicked.connect(lambda: self.on_save and self.on_save("project"))
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def render(self, core_text, proj_text):
        if not self.coreText.hasFocus():
            self.coreText.setPlainText(core_text or "")
        if not self.projText.hasFocus():
            self.projText.setPlainText(proj_text or "")


class MarketingPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("التسويق")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("تحليلات حقيقية من سيرفر المعاينة على جهازك + فحص SEO — real analytics & SEO")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(10)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)
        lay.addWidget(self.scroll, 1)

        self.on_project = None
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def _stat(self, parent_lay, num, label):
        box = QVBoxLayout()
        box.setSpacing(2)
        n = QLabel(str(num))
        n.setObjectName("bigStat")
        box.addWidget(n)
        l = QLabel(label)
        l.setObjectName("projMeta")
        box.addWidget(l)
        parent_lay.addLayout(box)

    def render(self, stats, seo):
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()
        if stats is None and seo is None:
            empty_block(self.listLay, "مفيش مشروع مختار",
                        "اختار مشروع من فوق، والتحليلات الحقيقية وفحص SEO بتوعه هيظهروا هنا. "
                        "ولو لسه مفيش مشاريع، ابدأ واحد من الرئيسية.",
                        "روح للرئيسية", lambda: self.on_goto and self.on_goto("home"))
            return

        ac = QFrame()
        ac.setObjectName("card")
        al = QVBoxLayout(ac)
        al.setContentsMargins(16, 16, 16, 16)
        al.setSpacing(8)
        at = QLabel("التحليلات (من سيرفر المعاينة المحلي)")
        at.setObjectName("cardTitle")
        al.addWidget(at)
        if stats and not stats.get("error"):
            row = QHBoxLayout()
            row.setSpacing(40)
            self._stat(row, stats.get("total_views", 0), "مشاهدة")
            self._stat(row, stats.get("downloads", 0), "تحميل ملفات")
            self._stat(row, len(stats.get("pages") or []), "صفحة اتشافت")
            row.addStretch(1)
            al.addLayout(row)
            pages = stats.get("pages") or []
            if pages:
                hdr = QHBoxLayout()
                for txt, w in (("الصفحة", 2), ("المشاهدات", 0), ("آخر مشاهدة", 1)):
                    l = QLabel(txt)
                    l.setObjectName("tableHead")
                    hdr.addWidget(l, w)
                al.addLayout(hdr)
                for pg in pages:
                    r = QHBoxLayout()
                    pth = QLabel(str(pg.get("path", "")))
                    pth.setObjectName("cellMono")
                    pth.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
                    r.addWidget(pth, 2)
                    vw = QLabel(str(pg.get("views", 0)))
                    vw.setObjectName("cellText")
                    r.addWidget(vw, 0)
                    lst = QLabel(str(pg.get("last", "")))
                    lst.setObjectName("cellMono")
                    lst.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
                    r.addWidget(lst, 1)
                    al.addLayout(r)
            nv = stats.get("never_viewed") or []
            if nv:
                nvl = QLabel("صفحات موجودة محدش شافها لسه:")
                nvl.setObjectName("projName")
                al.addWidget(nvl)
                pills = QHBoxLayout()
                pills.setSpacing(8)
                for p in nv:
                    pills.addWidget(Pill(str(p), "warn"))
                pills.addStretch(1)
                al.addLayout(pills)
            note = QLabel("الأرقام دي حقيقية من سيرفر المعاينة على جهازك، مش تجريبية — تحليلات المواقع الخارجية محتاجة حساباتك (مرحلة 3-4)")
            note.setObjectName("projMeta")
            note.setWordWrap(True)
            al.addWidget(note)
        else:
            e = QLabel(str((stats or {}).get("error", {}).get("message", "لسه مفيش بيانات")) if isinstance((stats or {}).get("error"), dict) else "لسه مفيش بيانات — شغّل المعاينة الأول")
            e.setObjectName("emptyTitle")
            al.addWidget(e)
        self.listLay.insertWidget(0, ac)

        sc = QFrame()
        sc.setObjectName("card")
        sl = QVBoxLayout(sc)
        sl.setContentsMargins(16, 16, 16, 16)
        sl.setSpacing(8)
        st = QLabel("فحص SEO للصفحات")
        st.setObjectName("cardTitle")
        sl.addWidget(st)
        files = (seo or {}).get("files") or []
        if seo and seo.get("error"):
            em = seo["error"]
            e = QLabel(str(em.get("message", "خطأ")) if isinstance(em, dict) else str(em))
            e.setObjectName("emptyTitle")
            sl.addWidget(e)
        elif not files:
            e = QLabel("مفيش صفحات HTML في المشروع لسه")
            e.setObjectName("emptyTitle")
            sl.addWidget(e)
        else:
            for f in files:
                fr = QHBoxLayout()
                fn = QLabel(str(f.get("file", "")))
                fn.setObjectName("cellMono")
                fn.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
                fr.addWidget(fn, 1)
                score = f.get("score", 0)
                kind = "ok" if score >= 80 else ("warn" if score >= 50 else "err")
                fr.addWidget(Pill(str(score) + "/100", kind))
                sl.addLayout(fr)
                issues = f.get("issues") or []
                if issues:
                    for i in issues:
                        il = QLabel("• " + str(i))
                        il.setObjectName("projMeta")
                        il.setWordWrap(True)
                        sl.addWidget(il)
                else:
                    okl = QLabel("كله تمام ✓")
                    okl.setObjectName("okText")
                    sl.addWidget(okl)
            note2 = QLabel("فحص حقيقي بيقرأ ملفات HTML نفسها: العنوان، الوصف، الـH1، نصوص الصور البديلة، اللغة والموبايل")
            note2.setObjectName("projMeta")
            note2.setWordWrap(True)
            sl.addWidget(note2)
        self.listLay.insertWidget(1, sc)


def zn_card_border():
    try:
        return THEMES["نهار Day"]["cardBorder"]
    except Exception:
        return "#E3E6EC"


def zn_card_bg():
    try:
        return THEMES["نهار Day"]["card"]
    except Exception:
        return "#FFFFFF"


def provider_dot(pid, name):
    """دايرة بحرف المزود وبلونه المعروف، وإلا لون محايد — علامة بصرية بس، مفيش بيانات فيها."""
    colors = {"openrouter": "#6D5BD0", "groq": "#F55036", "anthropic": "#C9822B",
              "openai": "#1E9E6A", "deepseek": "#3D6FD8", "ollama": "#5C6470",
              "9router": "#2F6FEB", "google": "#4285F4", "mistral": "#E8661B"}
    color = colors.get(str(pid).lower(), "#7A8493")
    letter = (str(name or pid).strip()[:1] or "?").upper()
    l = QLabel(letter)
    l.setAlignment(Qt.AlignCenter)
    l.setFixedSize(26, 26)
    l.setStyleSheet("background:%s;color:#fff;border-radius:13px;font-weight:700;font-size:12px;" % color)
    return l


def clean_user_text(t):
    """أي نص بيروح للمستخدم من غير مسار endpoint ولا رقم HTTP.

    القاعدة: المستخدم يشوف «نجح» أو «فشل» وسبب مفهوم، مش /api/... ولا 200/404.
    """
    t = str(t or "")
    t = re.sub(r"HTTP\s*2\d\d", "بنجاح", t)
    t = re.sub(r"HTTP\s*\d{3}", "بفشل", t)
    t = re.sub(r"/api/[A-Za-z0-9_\-/{}?=.]*", "المسار", t)
    t = re.sub(r"\s{2,}", " ", t)
    return t.strip()


class ChannelsPage(QWidget):
    """قنوات التسويق: تيليجرام وفيسبوك.

    المفاتيح بتتكتب هنا وبتتفحص بس؛ مفيش نشر من الشاشة دي ومفيش تخزين على القرص
    في النسخة دي (الحفظ المشفّر لسه مش موصول).
    """

    CH = (("telegram", "تيليجرام",
           "توكن البوت من BotFather جوه تيليجرام، ومعرّف المحادثة اللي هينشر فيها.",
           (("توكن البوت", "bot_token", True, "123456789:AAH…"),
            ("معرّف المحادثة chat_id", "chat_id", False, "-1001234567890"))),
          ("facebook", "فيسبوك",
           "صفحة فيسبوك + تطبيق ميتا. محتاج Page ID وتوكن وصول الصفحة.",
           (("Page ID", "page_id", False, "1029384756…"),
            ("Page access token", "access_token", True, "EAAG…"))))

    def __init__(self):
        super().__init__()
        self.setLayoutDirection(Qt.RightToLeft)
        self._state = {"telegram": None, "facebook": None}
        self._confirm = {}
        self._confirm_lbl = {}
        self._inputs = {}
        self._pills = {}
        self._res = {}
        self._last_check = ""

        lay = QVBoxLayout(self)
        lay.setContentsMargins(0, 26, 0, 0)  # الحشو جوه المحتوى: الشريط على حرف النافذة
        lay.setSpacing(12)

        t = QLabel("قنوات التسويق")
        t.setObjectName("pageTitle")
        sub = QLabel("اربط قناتك مرة واحدة، وبعدها الشركة تنشر لوحدها. المفاتيح بتتفحص هنا ومش بتظهر تاني.")
        sub.setObjectName("pageSub")
        sub.setWordWrap(True)
        sub.setMinimumWidth(1)
        sub.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        head = QWidget()
        hl = QVBoxLayout(head)
        hl.setContentsMargins(30, 0, 30, 0)
        hl.setSpacing(4)
        hl.addWidget(t)
        hl.addWidget(sub)
        lay.addWidget(head)

        # شريط ملخص
        strip = QFrame()
        strip.setObjectName("card")
        sl = QHBoxLayout(strip)
        sl.setContentsMargins(18, 12, 18, 12)
        sl.setSpacing(26)
        self.sumConnected = QLabel("0 / 2")
        self.sumConnected.setObjectName("bigStat")
        self.sumReady = QLabel(str(len(self.CH)))
        self.sumReady.setObjectName("bigStat")
        self.sumLast = QLabel("—")
        self.sumLast.setObjectName("bigStat")
        cards = QHBoxLayout()
        cards.setSpacing(12)
        for num, cap in ((self.sumConnected, "قنوات متصلة"),
                         (self.sumReady, "قنوات جاهزة للربط"),
                         (self.sumLast, "آخر فحص")):
            card = QFrame()
            card.setObjectName("statCard")
            cv = QVBoxLayout(card)
            cv.setContentsMargins(14, 12, 14, 12)
            cv.setSpacing(4)
            num.setAlignment(Qt.AlignCenter)
            c = QLabel(cap)
            c.setObjectName("projMeta")
            c.setAlignment(Qt.AlignCenter)
            cv.addWidget(num)
            cv.addWidget(c)
            cards.addWidget(card, 1)
        sl.addLayout(cards, 1)
        chk = QPushButton("افحص الكل")
        chk.setObjectName("ghostBtn")
        chk.clicked.connect(self._test_all)
        chk.setMinimumHeight(72)  # نفس ارتفاع الكروت، مش طاير فوقهم
        sl.addWidget(chk, 0)
        lay.addWidget(_pad(strip, 30, 0, 30, 0))
        # z233: «افحص الكل» كان بيسكت خالص لما مفيش قناة مكمّلة. سطر واحد بيقول ليه.
        self.allMsg = QLabel("")
        self.allMsg.setObjectName("projMeta")
        self.allMsg.setWordWrap(True)
        lay.addWidget(_pad(self.allMsg, 30, 0, 30, 0))

        # نص البوست اللي هينشر — النشر بياخد منه بالظبط، ومفيش نص مخفي
        pc = QFrame()
        pc.setObjectName("card")
        pl = QVBoxLayout(pc)
        pl.setContentsMargins(18, 12, 18, 12)
        pl.setSpacing(8)
        pt = QLabel("نص البوست")
        pt.setObjectName("cardTitle")
        pl.addWidget(pt)
        self.postIn = QTextEdit()
        self.postIn.setPlaceholderText("اكتب البوست اللي هينشر على القناة…")
        self.postIn.setFixedHeight(78)
        # النص من أول سطر فوق على اليمين، مش نازل في نص الخانة
        self.postIn.setAlignment(Qt.AlignRight | Qt.AlignTop)
        self.postIn.document().setDocumentMargin(6)
        pl.addWidget(self.postIn)
        lay.addWidget(_pad(pc, 30, 0, 30, 0))

        # الكروت: حشو 16 من ناحية السكرول عشان ما يتغطاش حد الكارت
        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.scroll.setHorizontalScrollBarPolicy(Qt.ScrollBarAlwaysOff)
        self.scroll.setVerticalScrollBarPolicy(Qt.ScrollBarAsNeeded)
        body = QWidget()
        self.bodyLay = QVBoxLayout(body)
        # في RTL شريط السكرول على الشمال، فالحشو من الشمال هو اللي بيمنع تغطيته لحد الكارت
        self.bodyLay.setContentsMargins(30, 0, 30, 22)
        self.bodyLay.setSpacing(12)
        self.scroll.setWidget(body)
        lay.addWidget(self.scroll, 1)

        for cid, name, hint, fields in self.CH:
            card = QFrame()
            card.setObjectName("card")
            card.setLayoutDirection(Qt.RightToLeft)
            v = QVBoxLayout(card)
            v.setContentsMargins(16, 16, 16, 16)
            v.setSpacing(8)
            h = QHBoxLayout()
            h.setSpacing(8)
            dot = QLabel("●")
            dot.setStyleSheet("color:#8a8f98;font-size:15px;")
            h.addWidget(dot)
            nm = QLabel(name)
            nm.setObjectName("cardTitle")
            h.addWidget(nm)
            h.addStretch(1)
            pill = QLabel("مش متصل")
            pill.setStyleSheet("background:#fdf1e0;color:#8a5300;border:1px solid #e8c894;"
                               "border-radius:11px;padding:3px 12px;font-size:12.5px;font-weight:700;")
            h.addWidget(pill)
            v.addLayout(h)
            hl = QLabel(hint)
            hl.setObjectName("projMeta")
            hl.setWordWrap(True)
            hl.setMinimumWidth(1)
            hl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            hl.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
            v.addWidget(hl)
            ins = {}
            for lab, key, secret, ph in fields:
                l = QLabel(lab)
                l.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
                v.addWidget(l)
                e = QLineEdit()
                e.setPlaceholderText(ph)
                e.setAlignment(Qt.AlignRight)
                if secret:
                    e.setEchoMode(QLineEdit.Password)
                v.addWidget(e)
                ins[key] = e
            row = QHBoxLayout()
            row.setSpacing(8)
            b = QPushButton("جرّب")
            b.setObjectName("primaryBtn")
            b.clicked.connect(lambda _=False, c=cid: self._test(c))
            row.addWidget(b)
            sv = QPushButton("احفظ")
            sv.setObjectName("ghostBtn")
            sv.setToolTip("حفظ مشفّر على الجهاز (Windows DPAPI) — المفتاح مش بيظهر تاني بعد الحفظ")
            sv.clicked.connect(lambda _=False, c=cid: self._save(c))
            row.addWidget(sv)
            pb = QPushButton("انشر")
            pb.setObjectName("ghostBtn")
            pb.clicked.connect(lambda _=False, c=cid: self._ask_publish(c))
            row.addWidget(pb)
            row.addStretch(1)
            v.addLayout(row)
            res = QLabel("لسه متجربتش — جرّب بعد ما تحط التوكن.")
            res.setStyleSheet("color:#6b7280;")
            res.setObjectName("projMeta")
            res.setWordWrap(True)
            res.setMinimumWidth(1)
            res.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            res.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
            v.addWidget(res)
            # لوحة التأكيد: بتظهر جوه الكارت، وفيها اسم القناة ونص البوست اللي هينشر
            conf = QFrame()
            conf.setObjectName("card")
            cfl = QVBoxLayout(conf)
            cfl.setContentsMargins(12, 10, 12, 10)
            cfl.setSpacing(8)
            clbl = QLabel("")
            clbl.setWordWrap(True)
            clbl.setMinimumWidth(1)
            clbl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            cfl.addWidget(clbl)
            cprev = QLabel("")
            cprev.setObjectName("projMeta")
            cprev.setWordWrap(True)
            cprev.setMinimumWidth(1)
            cprev.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            cfl.addWidget(cprev)
            crow = QHBoxLayout()
            crow.setSpacing(8)
            cok = QPushButton("أكّد النشر")
            cok.setObjectName("primaryBtn")
            cok.clicked.connect(lambda _=False, c=cid: self._do_publish(c))
            cno = QPushButton("إلغاء")
            cno.setObjectName("ghostBtn")
            cno.clicked.connect(lambda _=False, c=cid: self._confirm[c].setVisible(False))
            crow.addWidget(cok)
            crow.addWidget(cno)
            crow.addStretch(1)
            cfl.addLayout(crow)
            conf.setVisible(False)
            v.addWidget(conf)
            self._confirm[cid] = conf
            self._confirm_lbl[cid] = (clbl, cprev)
            self.bodyLay.addWidget(card)
            self._inputs[cid] = ins
            self._pills[cid] = (pill, dot)
            self._res[cid] = res
        # السطر ده جوه منطقة السكرول: برّاها كان بيقعد فوق الكروت ويتداخل معاهم على 900
        note = QLabel("مفيش جوجل في أي مسار: القنوات المدعومة هنا تيليجرام وفيسبوك.")
        note.setObjectName("projMeta")
        note.setWordWrap(True)
        note.setMinimumWidth(1)
        note.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        note.setContentsMargins(0, 8, 0, 12)
        self.bodyLay.addWidget(note)
        self.bodyLay.addStretch(1)

    # ---- الفحص ----
    def _creds(self, cid):
        return {k: e.text().strip() for k, e in self._inputs[cid].items()}

    def _set_state(self, cid, ok, msg):
        self._state[cid] = ok
        pill, dot = self._pills[cid]
        if ok:
            pill.setText("متصل")
            pill.setStyleSheet("background:#e6f4ea;color:#1b5e20;border:1px solid #9bd3a6;"
                               "border-radius:11px;padding:3px 12px;font-size:12.5px;font-weight:700;")
            dot.setStyleSheet("color:#2e7d32;font-size:15px;")
        else:
            pill.setText("مش متصل")
            pill.setStyleSheet("background:#fdf1e0;color:#8a5300;border:1px solid #e8c894;"
                               "border-radius:11px;padding:3px 12px;font-size:12.5px;font-weight:700;")
            dot.setStyleSheet("color:#8a8f98;font-size:15px;")
        r = self._res[cid]
        r.setText(msg or "")
        r.setStyleSheet("color:%s;" % ("#2e7d32" if ok else "#b3261e"))
        n = sum(1 for v in self._state.values() if v)
        self.sumConnected.setText("%d / %d" % (n, len(self.CH)))
        self._last_check = time.strftime("%H:%M")
        self.sumLast.setText(self._last_check)

    def _test(self, cid):
        creds = self._creds(cid)
        missing = [k for k, v in creds.items() if not v]
        if missing:
            names = {"bot_token": "توكن البوت", "chat_id": "معرّف المحادثة",
                     "page_id": "Page ID", "access_token": "توكن الصفحة"}
            self._set_state(cid, False, "ناقص: " + "، ".join(names.get(k, k) for k in missing))
            return
        r = api("/api/d/mktchannels/test", {"channel": cid, "credentials": creds}, timeout=30)
        if not isinstance(r, dict):
            self._set_state(cid, False, clean_user_text("مش عارف أوصل للسيرفر — جرّب تاني."))
            return
        ok = bool(r.get("ok"))
        msg = clean_user_text(str(r.get("message") or ("الاتصال ناجح" if ok else "الاتصال فشل")))
        self._set_state(cid, ok, msg)

    def _save(self, cid):
        creds = self._creds(cid)
        r = api("/api/d/mktchannels/save", {"channel": cid, "credentials": creds}, timeout=30)
        if isinstance(r, dict) and r.get("ok"):
            self._set_state(cid, bool(self._state.get(cid)),
                            "اتحفظ مشفّر على الجهاز — جرّب عشان نتأكد إنه شغال.")
            return
        msg = ""
        if isinstance(r, dict):
            msg = str(r.get("error") or r.get("message") or "")
        self._res[cid].setText(clean_user_text(msg or "الحفظ فشل — جرّب تاني."))
        self._res[cid].setStyleSheet("color:#b3261e;")

    def _ask_publish(self, cid):
        """خطوة تأكيد صريحة: اسم القناة + نص البوست اللي هينشر. مفيش نشر من غيرها."""
        text = self.postIn.toPlainText().strip()
        lbl, prev = self._confirm_lbl[cid]
        name = dict((c[0], c[1]) for c in self.CH)[cid]
        if not text:
            self._res[cid].setText("اكتب نص البوست الأول فوق.")
            self._res[cid].setStyleSheet("color:#b3261e;")
            return
        lbl.setText("هتنشر على %s النص ده بالظبط:" % name)
        prev.setText(text if len(text) <= 400 else text[:400] + "…")
        conf = self._confirm[cid]
        conf.setVisible(True)
        # نزّلها في مجال الرؤية بعد ما التخطيط يخلص، عشان أزرار التأكيد ما تتقصش
        QTimer.singleShot(0, lambda: self.scroll.ensureWidgetVisible(conf, 0, 28))
        QTimer.singleShot(120, lambda: self.scroll.ensureWidgetVisible(conf, 0, 28))

    def _do_publish(self, cid):
        text = self.postIn.toPlainText().strip()
        self._confirm[cid].setVisible(False)
        r = api("/api/d/mktchannels/publish", {"channel": cid, "post": {"text": text}, "confirm": True},
                timeout=120)
        if isinstance(r, dict) and r.get("ok"):
            url = str(r.get("url") or "")
            self._res[cid].setText(clean_user_text("اتنشر فعلًا" + ((" — " + url) if url else "")))
            self._res[cid].setStyleSheet("color:#2e7d32;")
            return
        msg = ""
        if isinstance(r, dict):
            errs = r.get("errors") or []
            msg = str(r.get("error") or (errs[0] if errs else ""))
        self._res[cid].setText(clean_user_text(msg or "النشر فشل — جرّب تاني."))
        self._res[cid].setStyleSheet("color:#b3261e;")

    def refresh_state(self):
        """الحالة المحفوظة من السيرفر: بتقول إيه اللي متخزن فعلًا، مش تخمين."""
        r = api("/api/d/mktchannels/state")
        if not isinstance(r, dict):
            return
        saved = r.get("saved") or {}
        for cid, _n, _h, _f in self.CH:
            if saved.get(cid) and self._state.get(cid) is None:
                self._res[cid].setText("المفاتيح محفوظة مشفّرة على الجهاز — جرّب عشان نتأكد.")
                self._res[cid].setStyleSheet("color:#6b7280;")

    def _test_all(self):
        ready = 0
        for cid, _n, _h, _f in self.CH:
            if all(e.text().strip() for e in self._inputs[cid].values()):
                ready += 1
                self._test(cid)
        msg = getattr(self, "allMsg", None)
        if msg is None:
            return
        if ready:
            msg.setText("بيفحص %d قناة…" % ready)
        else:
            # z233: الدوسة كانت بتسكت من غير أي كلام
            msg.setText("مفيش قناة جاهزة للفحص — كمّل بيانات قناة واحدة على الأقل وبعدها دوس تاني.")


class DocsPage(QWidget):
    """التوثيق العربي — نفس اللي في الويب: كل ميزة باسمها وشرحها ومثالها."""

    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)
        head = QHBoxLayout()
        t = QLabel("التوثيق العربي")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        self.sub = QLabel("كل ميزة باسمها وشرحها ومثال جاهز")
        self.sub.setObjectName("pageSub")
        self.sub.setWordWrap(True)
        head.addWidget(self.sub)
        head.addStretch(1)
        lay.addLayout(head)
        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.box = QWidget()
        self.box.setObjectName("specInner")
        self.v = QVBoxLayout(self.box)
        self.v.setContentsMargins(0, 0, 0, 0)
        self.v.setSpacing(10)
        self.v.addStretch(1)
        self.scroll.setWidget(self.box)
        lay.addWidget(self.scroll, 1)
        self._sig = None

    def render(self, docs):
        docs = docs or {}
        groups = docs.get("groups") or []
        sig = (docs.get("count", 0), tuple((g.get("name"), len(g.get("entries") or [])) for g in groups))
        if sig == self._sig:
            return
        self._sig = sig
        while self.v.count() > 1:
            it = self.v.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()
        self.sub.setText("%s ميزة موثقة، كل واحدة بالأمر والمثال" % docs.get("count", 0))
        for g in groups:
            c = QFrame()
            c.setObjectName("card")
            cl = QVBoxLayout(c)
            cl.setContentsMargins(16, 16, 16, 16)
            cl.setSpacing(8)
            gt = QLabel(str(g.get("name") or ""))
            gt.setObjectName("cardTitle")
            cl.addWidget(gt)
            for e in g.get("entries") or []:
                nm = QLabel(str(e.get("name") or e.get("title") or ""))
                nm.setObjectName("projName")
                nm.setWordWrap(True)
                nm.setToolTip("الميزة: " + str(e.get("name") or e.get("title") or "") + " — " + str(g.get("name") or ""))
                cl.addWidget(nm)
                ep_txt = ("%s %s" % (e.get("method") or "", e.get("endpoint") or "")).strip()
                cmd = QLabel(ep_txt)
                cmd.setObjectName("projMeta")
                cmd.setLayoutDirection(Qt.LeftToRight)
                cmd.setWordWrap(True)
                cmd.setToolTip("الأمر: " + ep_txt)
                cl.addWidget(cmd)
                what = clean_user_text(e.get("what") or "")
                if what:
                    wl = QLabel(what)
                    wl.setObjectName("projMeta")
                    wl.setWordWrap(True)
                    wl.setToolTip(what[:400])
                    cl.addWidget(wl)
                state = clean_user_text(e.get("state") or "")
                if state:
                    sl = QLabel(state)
                    sl.setObjectName("projMeta")
                    sl.setWordWrap(True)
                    cl.addWidget(sl)
                ex = str(e.get("example") or e.get("example_curl") or "")
                if ex:
                    code = QLabel(ex)
                    code.setObjectName("projMeta")
                    code.setWordWrap(True)
                    code.setTextInteractionFlags(Qt.TextSelectableByMouse)
                    code.setLayoutDirection(Qt.LeftToRight)
                    code.setStyleSheet("background:%s;border-radius:8px;padding:8px;" % zn_card_bg())
                    code.setToolTip("مثال جاهز للنسخ — اضغط وحدد النص")
                    cl.addWidget(code)
                tip = clean_user_text(e.get("tip") or "")
                if tip:
                    tl = QLabel(tip)
                    tl.setObjectName("projMeta")
                    tl.setWordWrap(True)
                    cl.addWidget(tl)
            self.v.insertWidget(self.v.count() - 1, c)


class ScorePage(QWidget):
    """النتيجة — نفس أرقام صفحة الويب، من نفس الـscorecard."""

    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)
        head = QHBoxLayout()
        t = QLabel("النتيجة")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        self.sub = QLabel("كل رقم هنا من فحص حقيقي اتشغّل على الكود، مش تقدير")
        self.sub.setObjectName("pageSub")
        self.sub.setWordWrap(True)
        head.addWidget(self.sub)
        head.addStretch(1)
        lay.addLayout(head)
        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.box = QWidget()
        self.box.setObjectName("specInner")
        self.v = QVBoxLayout(self.box)
        self.v.setContentsMargins(0, 0, 0, 0)
        self.v.setSpacing(10)
        self.v.addStretch(1)
        self.scroll.setWidget(self.box)
        lay.addWidget(self.scroll, 1)
        self._sig = None

    def render(self, sc):
        sc = sc or {}
        counts = sc.get("counts") or {}
        feats = sc.get("features") or sc.get("items") or []
        done = "مكتوبة كود كامل ومتوصلة"
        sig = (sc.get("gates"), sc.get("endpoints"), sc.get("total"), tuple(sorted(counts.items())), len(feats))
        if sig == self._sig:
            return
        self._sig = sig
        while self.v.count() > 1:
            it = self.v.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()

        top = QFrame()
        top.setObjectName("card")
        tl = QHBoxLayout(top)
        tl.setContentsMargins(16, 16, 16, 16)
        tl.setSpacing(34)
        for num, cap in ((sc.get("gates", 0), "فحص حقيقي"),
                         (sc.get("endpoints", 0), "أمر مسجل"),
                         ("%s / %s" % (counts.get(done, 0), sc.get("total", len(feats))), "ميزة كاملة")):
            col = QVBoxLayout()
            col.setSpacing(2)
            n = QLabel(str(num))
            n.setObjectName("bigStat")
            col.addWidget(n)
            c = QLabel(cap)
            c.setObjectName("projMeta")
            col.addWidget(c)
            tl.addLayout(col)
        tl.addStretch(1)
        self.v.insertWidget(self.v.count() - 1, top)

        groups = {}
        for f in feats:
            groups.setdefault(str(f.get("group") or "عام"), []).append(f)
        for gname, items in groups.items():
            c = QFrame()
            c.setObjectName("card")
            cl = QVBoxLayout(c)
            cl.setContentsMargins(16, 16, 16, 16)
            cl.setSpacing(8)
            gt = QLabel(gname)
            gt.setObjectName("cardTitle")
            cl.addWidget(gt)
            for f in items:
                state = str(f.get("state") or "")
                short = {"مكتوبة كود كامل ومتوصلة": "كامل",
                         "موجودة بس ناقصة": "جزئي",
                         "غير متحقق": "مش متحقق",
                         "مش متوصلة": "مش متوصلة"}.get(state, state or "—")
                kind = "ok" if state == done else ("warn" if state == "غير متحقق" else "err")
                row = QHBoxLayout()
                row.setSpacing(8)
                nm = QLabel(str(f.get("title") or f.get("key") or ""))
                nm.setObjectName("projName")
                nm.setWordWrap(True)
                row.addWidget(nm, 1)
                pill = Pill(short, kind)
                pill.setToolTip(state)
                pill.setWordWrap(False)
                pill.setMinimumWidth(pill.fontMetrics().horizontalAdvance(short) + 26)
                row.addWidget(pill, 0, Qt.AlignLeft)
                cl.addLayout(row)
                reason = clean_user_text(f.get("reason") or "")
                if reason:
                    rl = QLabel(reason)
                    rl.setObjectName("projMeta")
                    rl.setWordWrap(True)
                    cl.addWidget(rl)
            self.v.insertWidget(self.v.count() - 1, c)


class KitPage(QWidget):
    """العدة والقدرات — نفس محتوى صفحة الويب، بس جوه النافذة.

    أربع بلوكات: المهارات المدمجة، العدة المدمجة (تشغيل وشرح)، مكتبة المعرفة،
    والمثبّتات. كل زرار «ثبّت» جنبه سطر شرحه، والنص جاي من كتالوج الـrunbook نفسه
    (نفس المصدر اللي الويب بيقرأ منه) مش نسخة تانية مكتوبة هنا.
    """

    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("العدة والقدرات")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("مهارات جوه البرنامج، وعدة بتشتغل على جهازك، ومكتبة معرفة، ومثبّتات — كلها من غير أي حساب")
        s.setObjectName("pageSub")
        s.setWordWrap(True)
        head.addWidget(s)
        head.addStretch(1)
        lay.addLayout(head)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.box = QWidget()
        self.box.setObjectName("specInner")
        self.v = QVBoxLayout(self.box)
        self.v.setContentsMargins(0, 0, 0, 0)
        self.v.setSpacing(10)
        # المحتوى بيعيد ترتيب نفسه بدل ما يعمل سكرول أفقي
        self.scroll.setHorizontalScrollBarPolicy(Qt.ScrollBarAlwaysOff)
        self.scroll.setWidget(self.box)
        lay.addWidget(self.scroll, 1)

        self.tools = []
        self._hint = ""
        self._installers = []
        self._wide = None

        # 1) المهارات
        c1 = QFrame(); c1.setObjectName("card")
        v1 = QVBoxLayout(c1); v1.setContentsMargins(16, 16, 16, 16); v1.setSpacing(8)
        t1 = QLabel("قدرات البرنامج المدمجة"); t1.setObjectName("cardTitle"); v1.addWidget(t1)
        self.skillsRow = QGridLayout(); self.skillsRow.setSpacing(8)
        self.skillsWrap = QWidget(); self.skillsWrap.setLayout(self.skillsRow)
        self.skillsWrap.setStyleSheet("background:transparent;")
        v1.addWidget(self.skillsWrap)
        self.skillsLine = QLabel("بيقرا…"); self.skillsLine.setObjectName("projMeta")
        self.skillsLine.setWordWrap(True); v1.addWidget(self.skillsLine)
        self.v.addWidget(c1)

        # 2) العدة المدمجة
        c2 = QFrame(); c2.setObjectName("card")
        v2 = QVBoxLayout(c2); v2.setContentsMargins(16, 16, 16, 16); v2.setSpacing(8)
        t2 = QLabel("العدة المدمجة — بتشتغل على جهازك من غير إنترنت"); t2.setObjectName("cardTitle")
        v2.addWidget(t2)
        self.toolBox = QComboBox()
        self.toolBox.currentIndexChanged.connect(self._tool_changed)
        v2.addWidget(self.toolBox)
        self.inp = QTextEdit()
        self.inp.setPlaceholderText("مدخل الأداة")
        self.inp.setMinimumHeight(74)
        self.inp.setMaximumHeight(110)
        v2.addWidget(self.inp)
        self.extraInp = QLineEdit()
        self.extraInp.setPlaceholderText("مدخل إضافي")
        self.extraInp.setVisible(False)
        v2.addWidget(self.extraInp)
        self.btns = QGridLayout(); self.btns.setSpacing(8)
        self.runBtn = QPushButton("شغّل")
        self.runBtn.clicked.connect(self.run_tool)
        self.expBtn = QPushButton("اشرحلي الأداة")
        self.expBtn.setObjectName("ghostBtn")
        self.expBtn.clicked.connect(self.explain_tool)
        for b in (self.runBtn, self.expBtn):
            # الزرار ما يتزنقش: عرضه من نصه هو
            b.setMinimumWidth(b.fontMetrics().horizontalAdvance(b.text()) + 40)
        v2.addLayout(self.btns)
        self._btns_wide = None
        self.layout_tool_buttons()
        self.out = QLabel("")
        self.out.setObjectName("projMeta")
        self.out.setWordWrap(True)
        self.out.setTextInteractionFlags(Qt.TextSelectableByMouse)
        v2.addWidget(self.out)
        v2.addWidget(QLabel("الأدوات الأمنية للدفاع والتعليم على جهازك وشبكتك بس."))
        self.v.addWidget(c2)

        # 3) مكتبة المعرفة
        c3 = QFrame(); c3.setObjectName("card")
        v3 = QVBoxLayout(c3); v3.setContentsMargins(16, 16, 16, 16); v3.setSpacing(8)
        t3 = QLabel("قاعدة المعرفة الداخلية"); t3.setObjectName("cardTitle"); v3.addWidget(t3)
        row3 = QHBoxLayout(); row3.setSpacing(8)
        self.lq = QLineEdit()
        self.lq.setPlaceholderText("ابحث: XSS، subnetting، T1059…")
        self.lq.setAccessibleName("البحث في قاعدة المعرفة")
        self.lq.returnPressed.connect(self.lib_find)
        self.libBtn = QPushButton("استعرض")
        self.libBtn.clicked.connect(self.lib_find)
        row3.addWidget(self.lq, 1); row3.addWidget(self.libBtn)
        v3.addLayout(row3)
        self.libOut = QLabel("CWE Top 25 وفهرس ATT&CK ومراجع شبكات وبرمجة وخصوصية. الشركة بتستخدمها لوحدها.")
        self.libOut.setObjectName("projMeta"); self.libOut.setWordWrap(True)
        v3.addWidget(self.libOut)
        self.v.addWidget(c3)

        # 4) المثبّتات
        c4 = QFrame(); c4.setObjectName("card")
        v4 = QVBoxLayout(c4); v4.setContentsMargins(16, 16, 16, 16); v4.setSpacing(8)
        t4 = QLabel("مثبّتات الأدوات الخارجية"); t4.setObjectName("cardTitle"); v4.addWidget(t4)
        self.instNote = QLabel("بيقرا…"); self.instNote.setObjectName("projMeta")
        self.instNote.setWordWrap(True); v4.addWidget(self.instNote)
        # شرح القسم: سطر واحد للقسم كله، مش سطر تحت كل أداة
        self.instHint = QLabel(""); self.instHint.setObjectName("projMeta")
        self.instHint.setWordWrap(True); self.instHint.setMinimumWidth(1)
        self.instHint.hide(); v4.addWidget(self.instHint)
        self.instBox = QVBoxLayout(); self.instBox.setSpacing(4)
        v4.addLayout(self.instBox)
        self.v.addWidget(c4)
        self.v.addStretch(1)

    # ---- helpers
    @staticmethod
    def _clear(lay):
        while lay.count():
            it = lay.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide(); w.deleteLater()
            elif it.layout() is not None:
                KitPage._clear(it.layout())

    def layout_tool_buttons(self):
        """زرارين جنب بعض لو فاضل مكان، وفوق بعض لو الشاشة ضيقة."""
        wide = self.width() >= 620
        if wide == self._btns_wide:
            return
        self._btns_wide = wide
        for b in (self.runBtn, self.expBtn):
            self.btns.removeWidget(b)
        if wide:
            self.btns.addWidget(self.runBtn, 0, 0, 1, 1, Qt.AlignLeft)
            self.btns.addWidget(self.expBtn, 0, 1, 1, 1, Qt.AlignLeft)
            self.btns.setColumnStretch(2, 1)
        else:
            self.btns.addWidget(self.runBtn, 0, 0, 1, 1, Qt.AlignLeft)
            self.btns.addWidget(self.expBtn, 1, 0, 1, 1, Qt.AlignLeft)
            self.btns.setColumnStretch(1, 1)

    def _tool_changed(self):
        i = self.toolBox.currentIndex()
        if i < 0 or i >= len(self.tools):
            return
        t = self.tools[i] or {}
        self.inp.setPlaceholderText(str(t.get("Placeholder") or "مدخل الأداة"))
        label = str(t.get("ExtraLabel") or "")
        self.extraInp.setPlaceholderText(label or "مدخل إضافي")
        self.extraInp.setVisible(bool(label))

    def run_tool(self):
        i = self.toolBox.currentIndex()
        if i < 0 or i >= len(self.tools):
            return
        t = self.tools[i] or {}
        self.out.setText("بيشتغل…")
        QApplication.processEvents()
        r = api("/api/tools/run", {"tool": t.get("ID"), "input": self.inp.toPlainText(),
                                   "extra": self.extraInp.text() if self.extraInp.isVisible() else ""},
                timeout=180) or {}
        err = r.get("error")
        if err:
            self.out.setText(str(err if isinstance(err, str) else err.get("message") or err))
        else:
            self.out.setText(str(r.get("output") or "(مفيش نتيجة)"))

    def explain_tool(self):
        i = self.toolBox.currentIndex()
        if i < 0 or i >= len(self.tools):
            return
        t = self.tools[i] or {}
        r = api("/api/tools/explain?tool=" + urllib.parse.quote(str(t.get("ID") or "")), timeout=120) or {}
        err = r.get("error")
        self.out.setText(str(err.get("message") if isinstance(err, dict) else err) if err
                         else str(r.get("explanation") or "(مفيش شرح)"))

    def lib_find(self):
        q = self.lq.text().strip()
        r = api("/api/library/search?q=" + urllib.parse.quote(q), timeout=60) or {}
        res = r.get("results") or []
        if not res:
            self.libOut.setText("مفيش نتايج. المكتبة فيها %s حزمة و%s مدخلة." % (r.get("packs", 0), r.get("entries", 0)))
            return
        lines = []
        for e in res[:20]:
            lines.append("%s — %s [%s]" % (e.get("key", ""), e.get("title", ""), e.get("domain", "")))
            lines.append(str(e.get("body", ""))[:300])
        self.libOut.setText(chr(10).join(lines))

    def _uicall_init(self):
        if not hasattr(self, "_uicall"):
            self._uicall = UiCall()

    def install(self, tid, lbl, btn=None, name=""):
        """التثبيت بيشتغل في خيط، والواجهة بتقول الحالة فورًا وبعدين النتيجة.

        الحالة بتتخزن في _inst_status عشان تفضل ظاهرة بعد أي إعادة رسم للقايمة.
        """
        self._uicall_init()
        tid = str(tid or "")
        if not hasattr(self, "_inst_status"):
            self._inst_status = {}
        if not hasattr(self, "_inst_busy"):
            self._inst_busy = set()
        if tid in self._inst_busy:
            return
        self._inst_busy.add(tid)
        msg = "جاري تثبيت %s…" % (name or tid)
        self._inst_status[tid] = msg
        lbl.setText(msg)
        if btn is not None:
            btn.setEnabled(False)
            btn.setText(("جاري… " + name) if name else "جاري…")
        QApplication.processEvents()

        def work():
            r = api("/api/installers/run?id=" + urllib.parse.quote(tid), {}, timeout=600) or {}
            err = r.get("error")
            if err:
                out = str(err.get("message") if isinstance(err, dict) else err)[:300]
                done = "فشل تثبيت %s: %s" % (name or tid, out)
            else:
                # المسار بيتاخد من السطر اللي فيه مسار حقيقي، مش آخر سطر وخلاص:
                # آخر سطر ممكن يكون «تم» أو سطر أداة تانية، وده اللي طلّع مسار غلط.
                done = _install_done_line(name or tid, r.get("message"))
            try:
                fresh = (api("/api/installers") or {}).get("installers") or []
            except Exception:
                fresh = []

            # كل لمس للواجهة بيحصل على خيط الواجهة جوه _install_done،
            # مش هنا: أي setText من خيط عامل بيوقّع النافذة على ويندوز
            self._uicall.call(lambda: self._install_done(tid, name, done, fresh, lbl, btn))

        threading.Thread(target=work, name="zx-install", daemon=True).start()

    def _install_done(self, tid, name, done, fresh, lbl, btn):
        """نتيجة التثبيت بترجع على خيط الواجهة: الحالة، والسطر جانب الزرار، وزرار شغال تاني."""
        self._inst_busy.discard(tid)
        self._inst_status[tid] = done
        if fresh:
            self._installers = fresh
            self.render_installers(fresh)
        else:
            if lbl is not None:
                lbl.setText(done)
            if btn is not None:
                btn.setEnabled(True)
                btn.setText(("ثبّت " + name) if name else "ثبّت")

    def resizeEvent(self, e):
        super().resizeEvent(e)
        try:
            self.layout_tool_buttons()
        except Exception:
            pass
        wide = self.width() >= 700
        if self._wide is not None and wide != self._wide and self._installers:
            self.render_installers(self._installers)
        self._wide = wide

    def render_installers(self, installers):
        self._installers = list(installers or [])
        self._wide = self.width() >= 700
        self._clear(self.instBox)
        if not installers:
            self.instNote.setText("الكتالوج مش راجع من السيرفر دلوقتي.")
            return
        ready = sum(1 for i in installers if i.get("available") and not i.get("installed"))
        self.instNote.setText("%d أداة في الكتالوج · %d متاحة للتثبيت دلوقتي" % (len(installers), ready))
        # شرح القسم مرة واحدة: قبل كده كان سطر واحد مكرر تحت كل صف من الثمانية
        if self._hint:
            self.instHint.setText(self._hint)
            self.instHint.show()
        else:
            self.instHint.hide()
        wide = self.width() >= 700
        for it in installers:
            row = QFrame()
            row.setStyleSheet("QFrame{border-bottom:1px solid %s;}" % zn_card_border())
            name = str(it.get("name") or "")
            # الصف: الاسم والرخصة والزرار والحالة بس. الشرح الخاص بكل أداة
            # (والتصنيف وصلاحية الأدمن) اتنقلوا للتولتيب، بدل تكرار سطر تحت كل صف
            meta = str(it.get("license") or "")
            note = str(it.get("note") or "")
            tip_bits = [name]
            if note:
                tip_bits.append(note)
            cat = str(it.get("category") or "")
            if cat:
                tip_bits.append(cat)
            if it.get("needs_admin"):
                tip_bits.append("محتاج صلاحية أدمن")
            row_tip = " — ".join(tip_bits)
            # الزرار وسطر شرحه
            lbl = None  # سطر الحالة (بيتولد بس للأدوات المتاحة للتثبيت)
            act = QWidget()
            al = QVBoxLayout(act)
            al.setContentsMargins(0, 0, 0, 0)
            al.setSpacing(2)
            if it.get("installed"):
                al.addWidget(Pill("متثبتة", "ok"), 0, Qt.AlignLeft)
                # آخر نتيجة تثبيت بتفضل ظاهرة جنب الشارة، مش تختفي مع إعادة الرسم
                done_txt = str(getattr(self, "_inst_status", {}).get(str(it.get("id") or ""), "") or "")
                if done_txt:
                    dl = QLabel(done_txt)
                    dl.setObjectName("projMeta")
                    dl.setWordWrap(True)
                    dl.setMinimumWidth(1)
                    dl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
                    al.addWidget(dl)
            elif it.get("available"):
                tid = str(it.get("id") or "")
                busy = tid in getattr(self, "_inst_busy", set())
                # اسم الأداة جوه نص الزرار: 8 أزرار بنفس «ثبّت» كانوا يتلخبطوا في الفحص
                b = QPushButton(("جاري… " + name) if busy else ("ثبّت " + name))
                b.setObjectName("ghostBtn")
                b.setCursor(Qt.PointingHandCursor)
                b.setMinimumWidth(112)
                b.setToolTip(row_tip)
                b.setEnabled(not busy)
                lbl = QLabel(str(getattr(self, "_inst_status", {}).get(tid, "") or ""))
                lbl.setObjectName("projMeta")
                lbl.setWordWrap(True)
                lbl.setMinimumWidth(1)
                lbl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
                b.clicked.connect(lambda _=False, t=tid, l=lbl, bb=b, nm=name: self.install(t, l, bb, nm))
                al.addWidget(b, 0, Qt.AlignLeft)
            else:
                why = QLabel(str(it.get("why") or "مش متاحة"))
                why.setObjectName("projMeta")
                why.setWordWrap(True)
                al.addWidget(why, 0, Qt.AlignLeft)

            if wide:
                rl = QHBoxLayout(row)
                rl.setContentsMargins(0, 8, 0, 8)
                rl.setSpacing(10)
                nm = QLabel(name)
                nm.setObjectName("projName")
                nm.setMinimumWidth(140)
                nm.setToolTip(row_tip)
                rl.addWidget(nm)
                mid = QVBoxLayout()
                mid.setSpacing(2)
                ml = QLabel(meta)
                ml.setObjectName("projMeta")
                ml.setToolTip(row_tip)
                mid.addWidget(ml)
                if lbl is not None:
                    mid.addWidget(lbl)
                rl.addLayout(mid, 1)
                act.setFixedWidth(210)
                rl.addWidget(act)
            else:
                # على الضيق: اسم الأداة، الوصف، الزرار، والشرح تحته — مش 5 أعمدة معصورة
                rl = QVBoxLayout(row)
                rl.setContentsMargins(0, 8, 0, 8)
                rl.setSpacing(4)
                nm = QLabel(name)
                nm.setObjectName("projName")
                nm.setWordWrap(True)
                nm.setToolTip(row_tip)
                rl.addWidget(nm)
                ml = QLabel(meta)
                ml.setObjectName("projMeta")
                ml.setWordWrap(True)
                ml.setToolTip(row_tip)
                rl.addWidget(ml)
                rl.addWidget(act)
                if lbl is not None:
                    rl.addWidget(lbl)
            self.instBox.addWidget(row)

    def render(self, skills, tools, installers, runbook):
        skills = skills or {}
        self._clear(self.skillsRow)
        sk_list = skills.get("skills") or []
        cols = 3 if self.width() >= 700 else 2
        for i, sk in enumerate(sk_list[:24]):
            title = str(sk.get("Title") or sk.get("title") or sk.get("ID") or "").strip()
            if not title:
                continue
            chip = Pill(title, "ok")
            # كل شريحة بعرض نصها على سطر واحد: مفيش شريحة بعرض صفر ولا لف حرف حرف
            chip.setWordWrap(False)
            chip.setMinimumWidth(chip.fontMetrics().horizontalAdvance(title) + 28)
            self.skillsRow.addWidget(chip, i // cols, i % cols)
        if not sk_list:
            empty = QLabel("مفيش مهارات مسجلة في النسخة دي.")
            empty.setObjectName("projMeta")
            self.skillsRow.addWidget(empty, 0, 0)
        self.skillsRow.setColumnStretch(cols, 1)
        self.skillsLine.setText("%s مهارات · %s أداة مدمجة · %s حزم معرفة (%s مدخل) جوه البرنامج"
                                % (len(sk_list), skills.get("tools", 0), skills.get("packs", 0),
                                   skills.get("entries", 0)))

        tools = tools or []
        cur = self.toolBox.currentIndex() if self.toolBox.count() else -1
        names = [str(t.get("Name") or "") + (" (online)" if t.get("Online") else "") for t in tools]
        if names != [self.toolBox.itemText(i) for i in range(self.toolBox.count())]:
            self.toolBox.blockSignals(True)
            self.toolBox.clear()
            self.toolBox.addItems(names or ["(مفيش أدوات)"])
            if 0 <= cur < self.toolBox.count():
                self.toolBox.setCurrentIndex(cur)
            self.toolBox.blockSignals(False)
            self._tool_changed()
        self.tools = tools

        el = ((runbook or {}).get("elements") or {}).get("kit") or {}
        self._hint = str(el.get("label:ثبّت") or el.get("*") or "")
        self.render_installers(installers or [])


class ErrorsPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("الأخطاء والدروس")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("كل غلطة من الموديلات أو التشغيل بتتسجل هنا وفي ملفات اللوج على جهازك، وبتتحول لقاعدة تمنع تكرارها")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(10)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)
        lay.addWidget(self.scroll, 1)

        # A56: كارت «اشرحلي الخطأ بالعربي» — لصق الخطأ وزرار يشرحه من غير ما تسيب الصفحة
        card = QFrame()
        card.setObjectName("card")
        cl = QVBoxLayout(card)
        cl.setContentsMargins(16, 16, 16, 16)
        cl.setSpacing(8)
        ttl = QLabel("اشرحلي الخطأ بالعربي")
        ttl.setObjectName("cardTitle")
        cl.addWidget(ttl)
        self.errIn = QPlainTextEdit()
        self.errIn.setPlaceholderText("الصق رسالة الخطأ هنا (من الترمينال أو من لوج البرنامج)…")
        self.errIn.setFixedHeight(88)
        self.errIn.setAccessibleName("نص الخطأ")
        cl.addWidget(self.errIn)
        row = QHBoxLayout()
        row.setSpacing(8)
        self.errBtn = QPushButton("اشرحلي الخطأ")
        self.errBtn.setObjectName("primaryBtn")
        self.errBtn.setToolTip("بيقرا نص الخطأ ويقول نوعه والسطر المهم والملف والخطوة الجاية")
        self.errBtn.clicked.connect(self._explain_error)
        row.addWidget(self.errBtn)
        row.addStretch(1)
        cl.addLayout(row)
        # سطر لكل لابل: لابل واحد متعدد السطور بيرسم سطوره فوق بعضها في الكارت
        self.errMsg = QWidget()
        self.errMsg.setStyleSheet("background: transparent;")
        self.errMsgLay = QVBoxLayout(self.errMsg)
        self.errMsgLay.setContentsMargins(0, 0, 0, 0)
        self.errMsgLay.setSpacing(2)
        self.errMsg.hide()
        self._errText = ""
        cl.addWidget(self.errMsg)
        lay.addWidget(card)

        self.on_project = None
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def _set_err_msg(self, txt):
        """A56: نتيجة الشرح بتترسم سطر لكل لابل، فالارتفاع بيتظبط لوحده."""
        while self.errMsgLay.count():
            it = self.errMsgLay.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.setParent(None)
                w.deleteLater()
        self._errText = str(txt or "")
        for ln in self._errText.split("\n"):
            l = QLabel(ln)
            l.setObjectName("projMeta")
            l.setWordWrap(True)
            l.setMinimumWidth(1)
            # الارتفاع على قد النص: من غير كده اللابل بيتمدد والمسافات تبقى كبيرة
            l.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Maximum)
            self.errMsgLay.addWidget(l)
        self.errMsgLay.addStretch(1)
        self.errMsg.setVisible(bool(self._errText.strip()))

    def _explain_error(self):
        """A56: بيبعت نص الخطأ لـ/api/clipboard/analyze ويعرض النوع والسطر والملف والخطوة الجاية."""
        txt = self.errIn.toPlainText().strip()
        if not txt:
            self._set_err_msg("الصق رسالة الخطأ الأول.")
            return
        res = api("/api/clipboard/analyze", {"text": txt}, timeout=45) or {}
        if res.get("error"):
            self._set_err_msg("الشرح مكملش: " + str(res.get("error")))
            return
        lines = []
        if res.get("summary"):
            lines.append(str(res["summary"]))
        if res.get("key_line"):
            lines.append("السطر المهم: " + str(res["key_line"]))
        if res.get("file"):
            f = str(res["file"])
            if res.get("line"):
                f += ":" + str(res["line"])
            lines.append("الملف: " + f)
        for h in (res.get("hints") or [])[:3]:
            lines.append("• " + str(h))
        if not lines:
            lines.append("الفحص مارجّعش تفاصيل.")
        self._set_err_msg("\n".join(lines))

    def render(self, errors, lessons):
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()

        import datetime as _dt
        ec = QFrame()
        ec.setObjectName("card")
        el = QVBoxLayout(ec)
        el.setContentsMargins(16, 16, 16, 16)
        el.setSpacing(8)
        et = QLabel("الأخطاء")
        et.setObjectName("cardTitle")
        el.addWidget(et)
        errors = errors or []
        now = _dt.datetime.now(_dt.timezone.utc).timestamp()
        fresh = 0
        rows = []
        for x in errors:
            ts = x.get("ts", "")
            old = False
            try:
                t = _dt.datetime.fromisoformat(str(ts).replace("Z", "+00:00")).timestamp()
                old = (now - t) > 86400
            except Exception:
                pass
            lim = x.get("kind") == "limit"
            if not old and not lim:
                fresh += 1
            rows.append((x, old, lim))
        summ_text = (str(fresh) + " خطأ حديث (آخر يوم)") if fresh else "مفيش أخطاء حديثة ✓ (اللي تحت قديم أو حدود استخدام عادية)"
        if not rows:
            empty_block(el, "مفيش أخطاء مسجلة",
                        "أي خطأ حقيقي بيتسجل هنا بسببه ووقته، وأول ما يحصل هتشوفه في السطر ده.",
                        "اعمل فحص شامل", lambda: self.on_goto and self.on_goto("status"))
        else:
            summ = QLabel(summ_text)
            summ.setObjectName("errText" if fresh else "okText")
            el.addWidget(summ)
        for x, old, lim in rows:
            tag = " (حد استخدام مؤقت، مش عطل)" if lim else (" (قديم)" if old else "")
            ts = str(x.get("ts", ""))[5:16].replace("T", " ")
            line = QLabel(ts + "  " + str(x.get("role", "")) + ": " + str(x.get("text", "")) + tag)
            line.setObjectName("projMeta" if (old or lim) else "errText")
            line.setWordWrap(True)
            el.addWidget(line)
        self.listLay.insertWidget(0, ec)

        lc = QFrame()
        lc.setObjectName("card")
        ll = QVBoxLayout(lc)
        ll.setContentsMargins(16, 16, 16, 16)
        ll.setSpacing(8)
        lt = QLabel("الدروس المتعلمة")
        lt.setObjectName("cardTitle")
        ll.addWidget(lt)
        lessons = lessons or []
        if not lessons:
            empty_block(ll, "لسه مفيش دروس",
                        "أول غلطة حقيقية بتتحول لقاعدة تمنع تكرارها، والقواعد دي بتظهر هنا.")
        for x in lessons:
            head = QLabel(str(x.get("category", "")) + ": " + str(x.get("cause", "")))
            head.setObjectName("projName")
            head.setWordWrap(True)
            ll.addWidget(head)
            fix = QLabel("الحل: " + str(x.get("fix", "")))
            fix.setObjectName("okText")
            fix.setWordWrap(True)
            ll.addWidget(fix)
            rule = QLabel("القاعدة: " + str(x.get("rule", "")) + " · اتستخدم " + str(x.get("uses", 0)))
            rule.setObjectName("projMeta")
            rule.setWordWrap(True)
            ll.addWidget(rule)
            sep = QFrame()
            sep.setObjectName("sep")
            sep.setFixedHeight(1)
            ll.addWidget(sep)
        self.listLay.insertWidget(1, lc)


def fmt_bytes(n):
    try:
        n = float(n or 0)
    except Exception:
        n = 0
    # الوحدة عربي: «B 95» كانت بتطلع مقلوبة في RTL لأن الوحدة لاتينية لوحدها في سطر عربي
    if n >= 1048576:
        return ("%.1f" % (n / 1048576)).rstrip("0").rstrip(".") + " ميجابايت"
    if n >= 1024:
        return str(int(n / 1024)) + " كيلوبايت"
    return str(int(n)) + " بايت"


class ResultsPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("النتائج والنسخ")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("كل ملفات الشغل متخزنة على جهازك أنت، مش على سيرفر — بنضغط القديم منها تلقائي كل ٦ ساعات وتقدر ترجع أي ملف نص مقروء")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        lay.addLayout(head)

        top = QFrame()
        top.setObjectName("card")
        tl = QVBoxLayout(top)
        tl.setContentsMargins(16, 16, 16, 16)
        tl.setSpacing(8)
        tt = QLabel("التخزين المضغوط")
        tt.setObjectName("cardTitle")
        tl.addWidget(tt)
        self.stFiles = QLabel()
        self.stFiles.setObjectName("cellText")
        tl.addWidget(self.stFiles)
        self.stSize = QLabel()
        self.stSize.setObjectName("cellText")
        tl.addWidget(self.stSize)
        self.stSaved = QLabel()
        self.stSaved.setObjectName("okText")
        tl.addWidget(self.stSaved)
        self.stNote = QLabel()
        self.stNote.setObjectName("projMeta")
        self.stNote.setWordWrap(True)
        tl.addWidget(self.stNote)
        btns = QHBoxLayout()
        btns.setSpacing(10)
        self.packBtn = QPushButton("اضغط القديم دلوقتي")
        self.packBtn.setObjectName("primaryBtn")
        btns.addWidget(self.packBtn)
        self.expBtn = QPushButton("اطلع نسخة مقروءة من كل المضغوط")
        self.expBtn.setObjectName("ghostBtn")
        btns.addWidget(self.expBtn)
        btns.addStretch(1)
        tl.addLayout(btns)
        self.msg = QLabel("")
        self.msg.setObjectName("projMeta")
        self.msg.setWordWrap(True)
        tl.addWidget(self.msg)
        lay.addWidget(top)

        self.viewCard = QFrame()
        self.viewCard.setObjectName("card")
        vl = QVBoxLayout(self.viewCard)
        vl.setContentsMargins(16, 16, 16, 16)
        vl.setSpacing(8)
        self.viewTitle = QLabel("")
        self.viewTitle.setObjectName("cardTitle")
        vl.addWidget(self.viewTitle)
        self.viewText = QTextEdit()
        self.viewText.setReadOnly(True)
        self.viewText.setMinimumHeight(160)
        vl.addWidget(self.viewText)
        self.viewCard.hide()
        lay.addWidget(self.viewCard)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(8)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)
        lay.addWidget(self.scroll, 1)

        self.on_view = None
        self.on_pack = None
        self.on_export = None
        self.packBtn.clicked.connect(lambda: self.on_pack and self.on_pack())
        self.expBtn.clicked.connect(lambda: self.on_export and self.on_export())

    def render(self, stats, files, warn_mb=2048):
        total_b = int(stats.get("PlainBytes", stats.get("plain_bytes", 0)) or 0) + int(stats.get("PackedBytes", stats.get("packed_bytes", 0)) or 0)
        stats = dict(stats)
        stats["_over_limit"] = total_b > warn_mb * 1024 * 1024
        stats["_total_b"] = total_b
        stats = stats or {}
        # العدّاد بيتحسب من اللي بيتعرض فعلًا: قبل كده كان بيقول «ملفات: 1» وتحتيه
        # «لسه مفيش ملفات» لأن الملف الوحيد كان لوج داخلي اتشال من القايمة
        _all = list(files or [])
        _shown = [f for f in _all if "data/logs" not in str(f.get("path", "")).replace("\\", "/")]
        _hidden = len(_all) - len(_shown)
        _packed = int(stats.get("packed_files", 0) or 0)
        _files_txt = "ملفات: " + str(len(_shown))
        if _packed:
            _files_txt += " (منها مضغوط " + str(_packed) + ")"
        if _hidden:
            _files_txt += " — فيه " + str(_hidden) + " لوج داخلي مش بيتعرض"
        self.stFiles.setText(_files_txt)
        self.stSize.setText("الحجم دلوقتي: " + fmt_bytes((stats.get("plain_bytes") or 0) + (stats.get("packed_bytes") or 0)))
        self.stSaved.setText("اتوفر بالضغط: " + fmt_bytes(max(0, stats.get("saved_bytes") or 0)))
        self.stNote.setText(str(stats.get("note", "")))
        _sm = getattr(self, "_stickyMsg", "")
        if _sm:
            self._stickyMsg = ""
            self.msg.setText(_sm)
            self.msg.show()
        if stats.get("_over_limit"):
            self.stNote.setText((self.stNote.text() + "  " if self.stNote.text() else "") +
                "تحذير: المساحة عدّت " + str(warn_mb) + " ميجا (" + fmt_bytes(stats.get("_total_b")) + ") — دوس «اضغط القديم دلوقتي» عشان توفر مساحة")
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()
        files = files or []
        # D25: لوجات البرنامج الداخلية مش شغل المستخدم، فمش بتتعرض في صفحة النتائج
        files = [f for f in files if "data/logs" not in str(f.get("path", "")).replace("\\", "/")]
        if not files:
            empty_state(self.listLay, "لسه مفيش ملفات",
                        "أول ما الشركة تشتغل على مشروع، كل ملف بطلع منه بيتسجل هنا بالحجم والحالة.",
                        "روح للبداية", lambda: self.on_goto and self.on_goto("home"))
            return
        for i, f in enumerate(files[:60]):
            r = QFrame()
            r.setObjectName("card")
            rl = QHBoxLayout(r)
            rl.setContentsMargins(16, 8, 16, 8)
            rl.setSpacing(10)
            path = str(f.get("path", ""))
            pth = QLabel(soft_urls(path))
            pth.setTextFormat(Qt.PlainText)
            pth.setWordWrap(True)
            pth.setMinimumWidth(1)
            pth.setToolTip(path)
            pth.setObjectName("cellMono")
            pth.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
            rl.addWidget(pth, 1)
            sz = QLabel(fmt_bytes(f.get("size")))
            sz.setObjectName("projMeta")
            rl.addWidget(sz)
            if f.get("packed"):
                rl.addWidget(Pill("مضغوط", "warn"))
            vb = QPushButton("اعرض")
            vb.setObjectName("ghostBtn")
            vb.clicked.connect(lambda _=False, p=path: self.on_view and self.on_view(p))
            rl.addWidget(vb)
            self.listLay.insertWidget(i, r)

    def show_file(self, path, text, ok=True):
        self.viewTitle.setText(path if ok else "خطأ")
        self.viewText.setPlainText(text)
        self.viewCard.show()


CAP = [0, 17, 32, 53, 78, 106, 134, 154, 192, 230, 271]
TOT = [0, 26, 44, 70, 100, 134, 172, 196, 242, 292, 346]
ECB = [0, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18]
NB = [0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4]
ALIGN = [[], [], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34], [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50]]


def qr_matrix(text):
    """Byte mode, ECC L, versions 1-10: نفس مولّد الويب بالحرف (بدون أي اعتمادية)."""
    data = str(text).encode("utf-8")
    v = 1
    while v <= 10 and len(data) > CAP[v]:
        v += 1
    if v > 10:
        return None
    total, ec, nb = TOT[v], ECB[v], NB[v]
    dataCw = total - ec * nb
    bits = []

    def put(x, n):
        for i in range(n - 1, -1, -1):
            bits.append((x >> i) & 1)

    put(4, 4)
    put(len(data), 8 if v <= 9 else 16)
    for b in data:
        put(b, 8)
    cap = dataCw * 8
    i = 0
    while i < 4 and len(bits) < cap:
        bits.append(0)
        i += 1
    while len(bits) % 8:
        bits.append(0)
    cw = []
    for i in range(0, len(bits), 8):
        x = 0
        for j in range(8):
            x = x * 2 + bits[i + j]
        cw.append(x)
    p = 0
    while len(cw) < dataCw:
        cw.append(0x11 if p % 2 else 0xEC)
        p += 1
    EXP = [0] * 512
    LOG = [0] * 256
    x = 1
    for i in range(255):
        EXP[i] = x
        LOG[x] = i
        x <<= 1
        if x & 256:
            x ^= 0x11D
    for i in range(255, 512):
        EXP[i] = EXP[i - 255]

    def mul(a, b):
        return EXP[LOG[a] + LOG[b]] if (a and b) else 0

    g = [1]
    for i in range(ec):
        n = [0] * (len(g) + 1)
        for j in range(len(g)):
            n[j] ^= g[j]
            n[j + 1] ^= mul(g[j], EXP[i])
        g = n

    def rs(d):
        r = [0] * ec
        for b in d:
            f = b ^ r[0]
            r = r[1:]
            r.append(0)
            if f:
                for i in range(ec):
                    r[i] ^= mul(g[i + 1], f)
        return r

    nShort = nb - dataCw % nb
    base = dataCw // nb
    blocks, ecs, pos = [], [], 0
    for b in range(nb):
        ln = base if b < nShort else base + 1
        d = cw[pos:pos + ln]
        pos += ln
        blocks.append(d)
        ecs.append(rs(d))
    out = []
    for i in range(base + 1):
        for b in blocks:
            if i < len(b):
                out.append(b[i])
    for i in range(ec):
        for e in ecs:
            out.append(e[i])
    N = 17 + 4 * v
    m = [[0] * N for _ in range(N)]
    fn = [[False] * N for _ in range(N)]

    def st(r, c, val):
        if 0 <= r < N and 0 <= c < N:
            m[r][c] = 1 if val else 0
            fn[r][c] = True

    def finder(r0, c0):
        for r in range(-1, 8):
            for c in range(-1, 8):
                on = (0 <= r <= 6 and 0 <= c <= 6 and
                      (r in (0, 6) or c in (0, 6) or (2 <= r <= 4 and 2 <= c <= 4)))
                st(r0 + r, c0 + c, on)

    finder(0, 0)
    finder(0, N - 7)
    finder(N - 7, 0)
    for i in range(8, N - 8):
        st(6, i, i % 2 == 0)
        st(i, 6, i % 2 == 0)
    al = ALIGN[v]
    for r in al:
        for c in al:
            if (r == 6 and c == 6) or (r == 6 and c == al[-1]) or (c == 6 and r == al[-1]):
                continue
            for dr in range(-2, 3):
                for dc in range(-2, 3):
                    st(r + dr, c + dc, max(abs(dr), abs(dc)) != 1)
    for i in range(15):
        if i < 6:
            fn[i][8] = True
        elif i < 8:
            fn[i + 1][8] = True
        else:
            fn[N - 15 + i][8] = True
        if i < 8:
            fn[8][N - i - 1] = True
        elif i < 9:
            fn[8][15 - i - 1 + 1] = True
        else:
            fn[8][15 - i - 1] = True
    st(N - 8, 8, True)
    if v >= 7:
        for i in range(18):
            fn[i // 3][i % 3 + N - 11] = True
            fn[i % 3 + N - 11][i // 3] = True
    bi = [0]

    def bit_at():
        k = bi[0]
        byte = out[k >> 3] if (k >> 3) < len(out) else 0
        b = (byte >> (7 - (k & 7))) & 1
        bi[0] = k + 1
        return b

    up = True
    c = N - 1
    while c > 0:
        if c == 6:
            c -= 1
        for k in range(N):
            r = N - 1 - k if up else k
            for d in range(2):
                cc = c - d
                if fn[r][cc]:
                    continue
                b = bit_at()
                if (r + cc) % 2 == 0:
                    b ^= 1
                m[r][cc] = b
        up = not up
        c -= 2
    fb = 1 << 3
    rem = fb << 10
    for i in range(14, 9, -1):
        if (rem >> i) & 1:
            rem ^= 0x537 << (i - 10)
    fb = ((fb << 10) | rem) ^ 0x5412
    for i in range(15):
        bit = (fb >> i) & 1
        if i < 6:
            m[i][8] = bit
        elif i < 8:
            m[i + 1][8] = bit
        else:
            m[N - 15 + i][8] = bit
        if i < 8:
            m[8][N - i - 1] = bit
        elif i < 9:
            m[8][15 - i - 1 + 1] = bit
        else:
            m[8][15 - i - 1] = bit
    if v >= 7:
        rem = v << 12
        for i in range(17, 11, -1):
            if (rem >> i) & 1:
                rem ^= 0x1F25 << (i - 12)
        vb = (v << 12) | rem
        for i in range(18):
            bit = (vb >> i) & 1
            m[i // 3][i % 3 + N - 11] = bit
            m[i % 3 + N - 11][i // 3] = bit
    return {"n": N, "v": v, "m": m}


def qr_pixmap(q, px=168):
    """QR كـQPixmap: أبيض في أسود، مع هامش 4 وحدات زي مولّد الويب."""
    n = q["n"] + 8
    scale = max(1, int(px // n))
    side = scale * n
    pm = QPixmap(side, side)
    pm.fill(QColor("#ffffff"))
    pt = QPainter(pm)
    pt.setPen(Qt.NoPen)
    pt.setBrush(QBrush(QColor("#000000")))
    for r in range(q["n"]):
        for c in range(q["n"]):
            if q["m"][r][c]:
                pt.drawRect((c + 4) * scale, (r + 4) * scale, scale, scale)
    pt.end()
    return pm


class SettingsPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("الإعدادات")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("التخزين المحلي على جهازك، والتحديث الذاتي من GitHub")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        lay.addLayout(head)

        scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        body = QWidget()
        body.setObjectName("specInner")
        bl = QVBoxLayout(body)
        bl.setContentsMargins(0, 0, 0, 0)
        bl.setSpacing(10)
        scroll.setWidget(body)
        lay.addWidget(scroll, 1)

        # 81: وضع الوصول — فولدرات المشروع (الافتراضي) / الجهاز كله / مخصص.
        # كل مفتاح في البرنامج بيتفتح بيه ملف؛ الوضع ده هو اللي بيحدد إيه المسموح.
        ac = QFrame()
        ac.setObjectName("card")
        acl = QVBoxLayout(ac)
        acl.setContentsMargins(16, 16, 16, 16)
        acl.setSpacing(8)
        at = QLabel("وضع الوصول")
        at.setObjectName("cardTitle")
        acl.addWidget(at)
        ad = QLabel("البرنامج بيشتغل على الملفات المسموح لها بس. الافتراضي فولدرات المشروع، وفولدرات البيانات والمفاتيح مقفولة في كل الأوضاع.")
        ad.setObjectName("cellText")
        ad.setWordWrap(True)
        ad.setMinimumWidth(1)
        acl.addWidget(ad)
        self.accMode = QLabel("الوضع الحالي: —")
        self.accMode.setObjectName("projMeta")
        acl.addWidget(self.accMode)
        arow = QHBoxLayout()
        arow.setSpacing(8)
        self.accBtns = {}
        for _k, _lbl in (("projects", "فولدرات المشروع"), ("machine", "الجهاز كله"), ("custom", "مخصص")):
            b = QPushButton(_lbl)
            b.setObjectName("ghostBtn")
            b.setCheckable(True)
            b.clicked.connect(lambda _=False, k=_k: self._set_access_mode(k))
            arow.addWidget(b)
            self.accBtns[_k] = b
        arow.addStretch(1)
        acl.addLayout(arow)
        self.accRoots = QLabel("")
        self.accRoots.setObjectName("projMeta")
        self.accRoots.setWordWrap(True)
        self.accRoots.setMinimumWidth(1)
        acl.addWidget(self.accRoots)
        prow = QHBoxLayout()
        prow.setSpacing(8)
        self.accPathIn = QLineEdit()
        self.accPathIn.setPlaceholderText("مسار فولدر تسمح له (الوضع المخصص)")
        prow.addWidget(self.accPathIn, 1)
        _addp = QPushButton("ضيف")
        _addp.setObjectName("ghostBtn")
        _addp.clicked.connect(lambda: self._access_path("add"))
        prow.addWidget(_addp)
        _rmp = QPushButton("شيل")
        _rmp.setObjectName("ghostBtn")
        _rmp.clicked.connect(lambda: self._access_path("remove"))
        prow.addWidget(_rmp)
        acl.addLayout(prow)
        self.accMsg = QLabel("")
        self.accMsg.setObjectName("projMeta")
        self.accMsg.setWordWrap(True)
        self.accMsg.setMinimumWidth(1)
        acl.addWidget(self.accMsg)
        self.onAccessMode = None
        self.onAccessPath = None
        bl.insertWidget(0, ac)

        c1 = QFrame()
        c1.setObjectName("card")
        l1 = QVBoxLayout(c1)
        l1.setContentsMargins(16, 16, 16, 16)
        l1.setSpacing(8)
        h1 = QLabel("التخزين")
        h1.setObjectName("cardTitle")
        l1.addWidget(h1)
        d1 = QLabel("البرنامج بيضغط اللوجات والنسخ الاحتياطية القديمة (أكبر من يوم) تلقائي كل ٦ ساعات، بدون فقد، وبيتأكد إن الملف بيرجع زي الأصل قبل ما يمسح الأصلي. من «النتائج والنسخ» تقدر تشوف أي ملف مضغوط كنص مقروء.")
        d1.setObjectName("cellText")
        d1.setWordWrap(True)
        l1.addWidget(d1)
        bl.addWidget(c1)

        c2 = QFrame()
        c2.setObjectName("card")
        l2 = QVBoxLayout(c2)
        l2.setContentsMargins(16, 16, 16, 16)
        l2.setSpacing(8)
        h2 = QLabel("التحديث الذاتي")
        h2.setObjectName("cardTitle")
        l2.addWidget(h2)
        rrow = QHBoxLayout()
        rlbl = QLabel("مصدر التحديث (GitHub):")
        rlbl.setObjectName("cellText")
        rrow.addWidget(rlbl)
        self.repoIn = QLineEdit()
        self.repoIn.setPlaceholderText("owner/repo")
        self.repoIn.setLayoutDirection(Qt.LeftToRight)
        # الخانة بتاخد العرض المتاح زي خانة الـwebhook: قبل كده كان ليها عرض
        # ثابت أقصى، فقيمة زي essamido52/company-app كانت بتتقص لـ«d'app»
        self.repoIn.setMinimumWidth(120)
        rrow.addWidget(self.repoIn, 1)
        l2.addLayout(rrow)
        self.autoChk = QCheckBox()
        split_check(self.autoChk, "حدّث تلقائي",
                    "(شغال من الأول، وبيثبّت فورا لو مفيش مشروع شغال)", l2)
        erow = QHBoxLayout()
        erow.setSpacing(8)
        elbl = QLabel("بيفحص كل:")
        elbl.setObjectName("cellText")
        erow.addWidget(elbl)
        self.everyBox = QComboBox()
        for _m, _t in ((5, "5 دقايق"), (15, "15 دقيقة"), (30, "30 دقيقة"), (60, "60 دقيقة")):
            self.everyBox.addItem(_t, _m)
        erow.addWidget(self.everyBox)
        self.modeLbl = QLabel("")
        self.modeLbl.setObjectName("projMeta")
        self.modeLbl.setWordWrap(True)
        erow.addWidget(self.modeLbl)
        erow.addStretch(1)
        l2.addLayout(erow)
        brow = WrapRow(spacing=10)
        self.saveBtn = QPushButton("احفظ وافحص دلوقتي")
        self.saveBtn.setObjectName("primaryBtn")
        brow.addWidget(self.saveBtn)
        self.rbBtn = QPushButton("ارجع للنسخة القديمة")
        self.rbBtn.setObjectName("ghostBtn")
        brow.addWidget(self.rbBtn)
        self.diagBtn = QPushButton("نزّل تقرير التشخيص")
        self.diagBtn.setObjectName("ghostBtn")
        brow.addWidget(self.diagBtn)
        self.applyBtn = QPushButton("نزّل وثبّت النسخة الجديدة دلوقتي")
        self.applyBtn.setObjectName("primaryBtn")
        self.applyBtn.hide()
        brow.addWidget(self.applyBtn)
        l2.addWidget(brow)
        self.updMsg = QLabel("")
        # D15: نتيجة «احفظ وافحص دلوقتي» لازم تفضل ظاهرة بعد ما الصفحة تترسم تاني
        self._sticky = ""
        self.updMsg.setObjectName("projMeta")
        self.updMsg.setWordWrap(True)
        l2.addWidget(self.updMsg)
        # z264: حالة الاختصار العام. السبب كان بيتكتب في note جوه الكلاس ومحدش
        # بيقراه، فلو التسجيل فشل (الاختصار محجوز) المستخدم ماكانش يعرف ليه.
        self.hotkeyLbl = QLabel("")
        self.hotkeyLbl.setObjectName("projMeta")
        self.hotkeyLbl.setWordWrap(True)
        l2.addWidget(self.hotkeyLbl)
        self.updState = QLabel("")
        self.updState.setObjectName("projMeta")
        self.updState.setWordWrap(True)
        l2.addWidget(self.updState)
        n2 = QLabel("بيتأكد من البصمة (sha256) وإن النسخة الجديدة بتشتغل قبل ما يبدّل، وبياناتك مش بتتلمس. تقرير التشخيص ملف واحد فيه النسخة واللوجات والحالة، من غير أي مفاتيح أو أسرار.")
        n2.setObjectName("projMeta")
        n2.setWordWrap(True)
        l2.addWidget(n2)
        bl.addWidget(c2)

        c3 = QFrame()
        c3.setObjectName("card")
        l3 = QVBoxLayout(c3)
        l3.setContentsMargins(16, 16, 16, 16)
        l3.setSpacing(8)
        h3 = QLabel("الوصول والأمان")
        h3.setObjectName("cardTitle")
        l3.addWidget(h3)
        d3 = QLabel("البرنامج بيسمع على جهازك بس (127.0.0.1). وضع الوصول (فولدرات المشروع / الجهاز كله / مخصص) بيتظبط من الكارت اللي فوق، وملفات المفاتيح وبيانات البرنامج مقفولة في كل الأوضاع.")
        d3.setObjectName("projMeta")
        d3.setWordWrap(True)
        l3.addWidget(d3)
        bl.addWidget(c3)

        # 196: webhook عند انتهاء الشغل — اختياري وفاضي افتراضيًا
        c7 = QFrame()
        c7.setObjectName("card")
        l7 = QVBoxLayout(c7)
        l7.setContentsMargins(16, 16, 16, 16)
        l7.setSpacing(8)
        h7 = QLabel("إشعار عند انتهاء الشغل (webhook)")
        h7.setObjectName("cardTitle")
        l7.addWidget(h7)
        wrow = QHBoxLayout()
        wrow.setSpacing(8)
        self.hookIn = QLineEdit()
        self.hookIn.setPlaceholderText("https://… (سيبه فاضي لو مش عايزه)")
        self.hookIn.setLayoutDirection(Qt.LeftToRight)
        wrow.addWidget(self.hookIn, 1)
        self.hookBtn = QPushButton("احفظ")
        self.hookBtn.setObjectName("ghostBtn")
        self.hookBtn.clicked.connect(lambda: self.on_hook and self.on_hook(self.hookIn.text()))
        wrow.addWidget(self.hookBtn)
        l7.addLayout(wrow)
        self.hookNote = QLabel("بيبعت POST بالمشروع والحدث والوقت لما الشغل يخلص. مفيش كود ولا مفاتيح بتتبعت.")
        self.hookNote.setObjectName("projMeta")
        self.hookNote.setWordWrap(True)
        self.hookNote.setMinimumWidth(1)
        l7.addWidget(self.hookNote)
        bl.addWidget(c7)
        self.on_hook = None

        # 186: نسخة احتياطية على فلاشة
        c8 = QFrame()
        c8.setObjectName("card")
        l8 = QVBoxLayout(c8)
        l8.setContentsMargins(16, 16, 16, 16)
        l8.setSpacing(8)
        h8 = QLabel("نسخة احتياطية على فلاشة")
        h8.setObjectName("cardTitle")
        l8.addWidget(h8)
        brow = QHBoxLayout()
        brow.setSpacing(8)
        self.driveIn = QLineEdit()
        self.driveIn.setPlaceholderText("مسار الفلاشة، مثلاً /media/usb")
        # UI Automation على ويندوز بيدوّر على الاسم ده عشان يكتب في الخانة
        self.driveIn.setAccessibleName("مسار النسخة الاحتياطية")
        self.driveIn.setLayoutDirection(Qt.LeftToRight)
        brow.addWidget(self.driveIn, 1)
        self.driveBtn = QPushButton("اعمل نسخة")
        self.driveBtn.setObjectName("ghostBtn")
        self.driveBtn.clicked.connect(lambda: self.on_backup and self.on_backup(self.driveIn.text()))
        brow.addWidget(self.driveBtn)
        l8.addLayout(brow)
        self.driveNote = QLabel("بتاخد كل شجرة البرنامج في ملف واحد على المسار اللي تكتبه.")
        self.driveNote.setObjectName("projMeta")
        self.driveNote.setWordWrap(True)
        self.driveNote.setMinimumWidth(1)
        l8.addWidget(self.driveNote)
        bl.addWidget(c8)
        self.on_backup = None

        # A96: QR للموبايل. المولّد جوه البرنامج (byte mode، ECC L، نسخ 1-10)
        # بنفس مولّد الويب بالحرف، فمفيش أي مكتبة أو اعتمادية خارجية.
        cq = QFrame()
        cq.setObjectName("card")
        lq = QVBoxLayout(cq)
        lq.setContentsMargins(16, 16, 16, 16)
        lq.setSpacing(8)
        hq = QLabel("افتح البرنامج على الموبايل")
        hq.setObjectName("cardTitle")
        lq.addWidget(hq)
        self.lanQr = QLabel()
        self.lanQr.setObjectName("lanQr")
        self.lanQr.setAlignment(Qt.AlignCenter)
        self.lanQr.setToolTip("امسح الكود بكاميرا الموبايل على نفس الشبكة")
        lq.addWidget(self.lanQr, 0, Qt.AlignHCenter)
        self.lanUrl = QLabel("")
        self.lanUrl.setObjectName("projMeta")
        self.lanUrl.setWordWrap(True)
        self.lanUrl.setMinimumWidth(1)
        self.lanUrl.setAlignment(Qt.AlignCenter)
        self.lanUrl.setLayoutDirection(Qt.LeftToRight)
        self.lanUrl.setTextInteractionFlags(Qt.TextSelectableByMouse)
        lq.addWidget(self.lanUrl)
        self.lanNote = QLabel("")
        self.lanNote.setObjectName("projMeta")
        self.lanNote.setWordWrap(True)
        self.lanNote.setMinimumWidth(1)
        lq.addWidget(self.lanNote)
        bl.addWidget(cq)

        # 150: وضع الشرح المبسّط — مقفول افتراضيًا، وبيأثر على ردود الشات بس
        c6 = QFrame()
        c6.setObjectName("card")
        l6 = QVBoxLayout(c6)
        l6.setContentsMargins(16, 16, 16, 16)
        l6.setSpacing(8)
        h6 = QLabel("وضع الشرح المبسّط")
        h6.setObjectName("cardTitle")
        l6.addWidget(h6)
        self.simpleChk = QCheckBox()
        self.simpleChk.setToolTip("بيأثر على ردود الشات بس. المواصفات والخطة والكود زي ما هما.")
        self.simpleChk.toggled.connect(lambda on: self.on_simple and self.on_simple(bool(on)))
        split_check(self.simpleChk, "اشرح بعامية مصرية بسيطة",
                    "جمل قصيرة، والمصطلح التقني يتشرح في سطر، وخطوة واحدة في الآخر.", l6)
        self.simpleNote = QLabel("")
        self.simpleNote.setObjectName("projMeta")
        self.simpleNote.setWordWrap(True)
        self.simpleNote.setMinimumWidth(1)
        l6.addWidget(self.simpleNote)
        bl.addWidget(c6)
        self.on_simple = None

        # 149: مفتاح التحسين وقت الفراغ — مقفول افتراضيًا، والتفاصيل في «التشغيل».
        c9 = QFrame()
        c9.setObjectName("card")
        l9 = QVBoxLayout(c9)
        l9.setContentsMargins(16, 16, 16, 16)
        l9.setSpacing(8)
        h9 = QLabel("التحسين وقت الفراغ")
        h9.setObjectName("cardTitle")
        l9.addWidget(h9)
        self.idleSetChk = QCheckBox()
        self.idleSetChk.setToolTip("مقفول افتراضيًا. الاقتراحات والفرق والموافقة والتراجع في صفحة «التشغيل».")
        self.idleSetChk.toggled.connect(lambda on: self.on_idle_switch and self.on_idle_switch(bool(on)))
        split_check(self.idleSetChk, "بيقترح تحسينات في وقت الفراغ",
                    "وكل دفعة محتاجة موافقتك", l9)
        self.idleSetNote = QLabel("مقفول افتراضيًا: مفيش اقتراحات ولا تطبيق دلوقتي. "
                                  "المشاريع المسموحة والميزانية اليومية في صفحة «التشغيل» › وقت الفراغ.")
        self.idleSetNote.setObjectName("projMeta")
        self.idleSetNote.setWordWrap(True)
        self.idleSetNote.setMinimumWidth(1)
        l9.addWidget(self.idleSetNote)
        bl.addWidget(c9)
        self.on_idle_switch = None

        c5 = QFrame()
        c5.setObjectName("card")
        l5 = QVBoxLayout(c5)
        l5.setContentsMargins(16, 16, 16, 16)
        l5.setSpacing(8)
        h5 = QLabel("الخصوصية والكاش")
        h5.setObjectName("cardTitle")
        l5.addWidget(h5)
        self.piiChk = QCheckBox()
        split_check(self.piiChk, "حجب البيانات الشخصية قبل الإرسال للمزود",
                    "(إيميلات، كروت، تليفونات، عناوين IP)", l5)
        # 193: مفتاح «مجاني بس» لكل المزودين، مش OpenRouter لوحده
        self.freeChk = QCheckBox()
        self.freeChk.setChecked(True)  # z241: الافتراضي مفتوح قبل أي إعدادات من السيرفر
        # z241: السطر ده لازم يقول الفلوس بالحرف. مفيش حالة يتحسب فيها فلوس
        # من غير ما تكون الجملة دي قدام المستخدم.
        split_check(self.freeChk, "مجاني بس",
                    "مفتوح (الافتراضي) = موديلات مجانية بس. لو قفلته، ممكن يتنفذ موديل مدفوع "
                    "ويتحسب عليك فلوس من حساب المزود.",
                    l5)
        self.cacheChk = QCheckBox()
        split_check(self.cacheChk, "الكاش الدلالي (اختياري)",
                    "ردود الأسئلة المتكررة بتتجاوب محلي من غير استهلاك حد المزود.", l5)
        d5 = QLabel("الكاش الدلالي بيتخزن على جهازك بس، وبيقارن الأسئلة المتشابهة (٩٢٪ تشابه أو أكتر). الافتراضي: مقفول، إنت اللي تشغله.")
        d5.setObjectName("projMeta")
        d5.setWordWrap(True)
        l5.addWidget(d5)
        # A116: البند بيطلب صراحةً اللغات المفحوصة والاتصالات الخارجية الوحيدة وإن مفيش telemetry
        # سطر لكل حاجة: لابل واحد طويل بيفرض عرض أدنى على الصفحة كلها
        self.privLines = []
        for _line in ("اللغات اللي البرنامج بيفحصها: Go و Python و Node.js.",
                      "الاتصالات الخارجية الوحيدة: GitHub لفحص التحديث، ومزودينك اللي ضفت مفاتيحهم، وPollinations من غير مفتاح.",
                      "مفيش telemetry: البرنامج مابيبعتش إحصائيات ولا بيانات استخدام لأي جهة تالتة."):
            _l = QLabel(_line)
            _l.setObjectName("projMeta")
            _l.setWordWrap(True)
            _l.setMinimumWidth(1)
            _l.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
            l5.addWidget(_l)
            self.privLines.append(_l)
        self.privLbl = self.privLines[0]
        self.settMsg = QLabel("")
        self.settMsg.setObjectName("projMeta")
        l5.addWidget(self.settMsg)
        bl.addWidget(c5)

        c4 = QFrame()
        c4.setObjectName("card")
        l4 = QVBoxLayout(c4)
        l4.setContentsMargins(16, 16, 16, 16)
        l4.setSpacing(8)
        h4 = QLabel("نظام لينكس")
        h4.setObjectName("cardTitle")
        l4.addWidget(h4)
        self.lxState = QLabel("بيفحص…")
        self.lxState.setObjectName("cellText")
        self.lxState.setWordWrap(True)
        l4.addWidget(self.lxState)
        self.lxBtn = QPushButton("ثبّت لينكس (WSL مع Ubuntu)")
        self.lxBtn.setObjectName("ghostBtn")
        self.lxBtn.hide()
        l4.addWidget(self.lxBtn)
        bl.addWidget(c4)
        bl.addStretch(1)

        self.on_save_upd = None
        self.on_save_every = None
        self.on_apply = None
        self.on_rollback = None
        self.on_diag = None
        self.on_linux_install = None
        self.on_save_settings = None
        self.piiChk.toggled.connect(lambda c: self.on_save_settings and self.on_save_settings())
        self.cacheChk.toggled.connect(lambda c: self.on_save_settings and self.on_save_settings())
        self.saveBtn.clicked.connect(lambda: self.on_save_upd and self.on_save_upd(self.repoIn.text().strip() or DEFAULT_REPO, self.autoChk.isChecked()))
        self.autoChk.toggled.connect(lambda c: self.on_save_upd and self.on_save_upd(self.repoIn.text().strip() or DEFAULT_REPO, c))
        self.everyBox.currentIndexChanged.connect(lambda _i: self.on_save_every and self.on_save_every(self.everyBox.currentData()))
        self.rbBtn.clicked.connect(lambda: self.on_rollback and self.on_rollback())
        self.applyBtn.clicked.connect(lambda: self.on_apply and self.on_apply())
        self.diagBtn.clicked.connect(lambda: self.on_diag and self.on_diag())
        self.linuxCard = c4
        if getattr(sys, "frozen", False):
            self.rbBtn.hide()
        self.lxBtn.clicked.connect(lambda: self.on_linux_install and self.on_linux_install())

    def _set_access_mode(self, mode):
        if self.onAccessMode:
            self.onAccessMode(mode)

    def _access_path(self, action):
        if self.onAccessPath:
            self.onAccessPath(action, self.accPathIn.text().strip())

    def render_free_only(self, on):
        """193: القيمة من السيرفر، مش من الشاشة."""
        chk = getattr(self, "freeChk", None)
        if chk is None:
            return
        chk.blockSignals(True)
        chk.setChecked(bool(on))
        chk.blockSignals(False)

    def render_hotkey(self, text):
        """z264: سطر حالة الاختصار العام في الإعدادات."""
        text = str(text or "")
        if text and self.hotkeyLbl.text() != text:
            self.hotkeyLbl.setText(text)

    def render_idle_switch(self, on):
        """149: حالة المفتاح من السيرفر، من غير ما نبعث حدث تغيير.

        النص بيتغيّر مع الحالة: «مقفول» على مفتاح شغّال كانت بتقول عكس اللي على الشاشة.
        """
        chk = getattr(self, "idleSetChk", None)
        if chk is None:
            return
        chk.blockSignals(True)
        chk.setChecked(bool(on))
        chk.blockSignals(False)
        note = getattr(self, "idleSetNote", None)
        if note is not None:
            if on:
                note.setText("شغّال دلوقتي: بيقترح في وقت الفراغ، ومبيطبّقش أي ملف غير بعد موافقتك على الدفعة. "
                             "المشاريع المسموحة والميزانية اليومية في صفحة «التشغيل» › وقت الفراغ.")
            else:
                note.setText("مقفول افتراضيًا: مفيش اقتراحات ولا تطبيق دلوقتي. "
                             "المشاريع المسموحة والميزانية اليومية في صفحة «التشغيل» › وقت الفراغ.")

    def render_hook(self, view):
        """196: الرابط المحفوظ من السيرفر، والملاحظة بتاعته."""
        view = view or {}
        if getattr(self, "hookIn", None) is not None:
            self.hookIn.setText(str(view.get("url") or ""))
        if getattr(self, "hookNote", None) is not None and view.get("note"):
            self.hookNote.setText(str(view.get("note")))

    def render_lan(self, view):
        """A96: QR للّينك اللي الموبايل بيفتحه، من عنوان الشبكة اللي السيرفر بيرجّعه.

        عنوان loopback أو وصول مقفول = مفيش QR، وبقولها صريحة بدل ما أعرض كود
        الموبايل مش هيوصله.
        """
        v = view or {}
        urls = v.get("urls") or []
        u = str(urls[0]) if urls else ""
        if v.get("loopback_only") or not u:
            self.lanQr.clear()
            self.lanQr.hide()
            self.lanUrl.setText("")
            self.lanNote.setText(str(v.get("status") or
                                     "الوصول من الشبكة مقفول، فالموبايل مش هيوصل للبرنامج دلوقتي."))
            return
        link = u.rstrip("/") + "/chat"
        q = qr_matrix(link)
        if q is None:
            self.lanQr.clear()
            self.lanQr.hide()
            self.lanUrl.setText(link)
            self.lanNote.setText("اللينك أطول من حد الـQR هنا — اكتبه في الموبايل.")
            return
        self.lanQr.setPixmap(qr_pixmap(q, 168))
        self.lanQr.show()
        self.lanUrl.setText(link)
        self.lanNote.setText("امسح الكود من الموبايل على نفس الواي فاي. الصفحة محتاجة مفتاح البرنامج.")

    def render_simple(self, view):
        """150: الحالة من السيرفر مش من الواجهة، عشان الشاشة متكدبش على حد."""
        view = view or {}
        chk = getattr(self, "simpleChk", None)
        if chk is None:
            return
        on = bool(view.get("on"))
        chk.blockSignals(True)
        chk.setChecked(on)
        chk.blockSignals(False)
        self.simpleNote.setText(("شغال. " if on else "مقفول. ") + str(view.get("note") or ""))

    def render_access(self, view):
        """حالة وضع الوصول زي ما السيرفر شايفها، مش تخمين من الواجهة."""
        view = view or {}
        mode = view.get("mode") or "projects"
        names = {"projects": "فولدرات المشروع", "machine": "الجهاز كله", "custom": "مخصص"}
        self.accMode.setText("الوضع الحالي: " + names.get(mode, mode))
        for k, b in self.accBtns.items():
            b.setChecked(k == mode)
        roots = view.get("roots") or []
        if roots:
            self.accRoots.setText("المسموح: " + " · ".join(str(x) for x in roots))
        elif mode == "machine":
            self.accRoots.setText("المسموح: كل ملفات الجهاز، ما عدا فولدرات بيانات البرنامج والمفاتيح")
        else:
            self.accRoots.setText("المسموح: فولدرات المشروع بس")

    def render(self, upd, linux, settings=None):
        self.linuxCard.setVisible(sys.platform.startswith("linux"))
        if settings:
            self.piiChk.blockSignals(True)
            self.piiChk.setChecked(bool(settings.get("redact_pii", True)))
            self.piiChk.blockSignals(False)
            self.cacheChk.blockSignals(True)
            self.cacheChk.setChecked(bool(settings.get("semantic_cache", False)))
            self.cacheChk.blockSignals(False)
            # 193: مفتاح «مجاني بس» من السيرفر
            self.freeChk.blockSignals(True)
            self.freeChk.setChecked(bool(settings.get("free_only", True)))
            self.freeChk.blockSignals(False)
        info = (upd or {}).get("info") or {}
        if not self.repoIn.hasFocus() and not self.repoIn.text():
            self.repoIn.setText(str(info.get("repo") or DEFAULT_REPO))
        self.autoChk.blockSignals(True)
        self.autoChk.setChecked(bool(info.get("auto", True)))
        self.autoChk.blockSignals(False)
        # the cadence and the path in use are shown, never assumed: the feed is free, the API
        # is what has a quota, and the owner asked to see which one is running
        ev = _every_minutes(info.get("check_every"))
        feed = info.get("check_mode") == "feed"
        self.everyBox.blockSignals(True)
        _i = self.everyBox.findData(ev)
        if _i >= 0:
            self.everyBox.setCurrentIndex(_i)
        self.everyBox.blockSignals(False)
        self.modeLbl.setText(
            "" if not info.get("repo") else (
                ("دلوقتي: بيقرا الـatom feed (صفحة ثابتة، مش بتاخد من حصة GitHub) كل " + str(ev) + " دقايق.")
                if feed else "دلوقتي: الـatom feed مش متاح، فبيرجع لـGitHub API كل ١٥ دقيقة على الأقل."
            )
        )
        if info:
            cur = info.get("current", "")
            chk = info.get("checked_at", "")
            avail = info.get("available")
            if info.get("error") and not info.get("repo"):
                txt = "مصدر التحديث لسه مش محدد — اكتب owner/repo فوق واحفظ عشان الفحص يشتغل"
            elif info.get("rate_limited"):
                # a pause is not a fault: say when the next check is, and keep the install
                # button usable if we already know about an update
                txt = str(info.get("message") or ("GitHub بيحدّ الطلبات مؤقتًا. الفحص الجاي الساعة " + str(info.get("next_check", ""))))
            elif info.get("error"):
                txt = "خطأ في الفحص: " + str(info["error"])
            elif avail:
                txt = "في نسخة جديدة " + str(info.get("latest", "")) + " (عندك " + str(cur) + ")"
            else:
                txt = "إنت على آخر نسخة (" + str(cur) + "). اتفحص الساعة " + str(chk)
            if self._sticky:
                txt = self._sticky
                self._sticky = ""
            self.updMsg.setText(txt)
        self.applyBtn.setVisible(bool(info.get("available")))
        ap = (upd or {}).get("apply") or {}
        lines = []
        if ap.get("state"):
            ln = "حالة التثبيت: " + str(ap["state"])
            if ap.get("state_at"):
                ln += " (الساعة " + str(ap["state_at"]) + ")"
            lines.append(ln)
        if ap.get("msg"):
            ln = "آخر تثبيت: " + str(ap["msg"])
            if ap.get("at"):
                ln += " (الساعة " + str(ap["at"]) + ")"
            lines.append(ln)
        self.updState.setText("\n".join(lines))
        st = (linux or {}).get("state", "")
        if st == "native-linux":
            self.lxState.setText("البرنامج شغال على لينكس أصلي.")
            self.lxState.setObjectName("okText")
            self.lxBtn.hide()
        elif st == "installed":
            ds = "، ".join((linux or {}).get("distros") or [])
            self.lxState.setText("WSL شغال على ويندوز." + (" التوزيعات: " + ds if ds else ""))
            self.lxState.setObjectName("okText")
            self.lxBtn.hide()
        elif st == "missing":
            self.lxState.setText(str((linux or {}).get("note", "WSL مش متثبت")) + " — ويندوز هيطلب صلاحيات المدير، وبعد التثبيت لازم إعادة تشغيل مرة واحدة")
            self.lxState.setObjectName("projMeta")
            self.lxBtn.show()
        else:
            self.lxState.setText(str((linux or {}).get("note", "")))
            self.lxState.setObjectName("projMeta")
            self.lxBtn.hide()
        self.lxState.style().unpolish(self.lxState)
        self.lxState.style().polish(self.lxState)


class OpsPage(QWidget):
    # كل حالة السيرفر ليها مقابل عربي. اللي مش في الجدول بيتقال «حالة غير معروفة»،
    # مش النص الخام: قبل كده «failed» كانت بتطلع زي ما هي بالإنجليزي.
    ST = {"running": ("شغال", "ok"), "paused": ("واقف مؤقت", "warn"), "waiting": ("مستني موديلات", "warn"),
          "blocked": ("معلّق محتاج قرار", "err"), "done": ("خلص", "ok"), "stopped": ("اتوقف", "warn"),
          "idle": ("مستني", "warn"), "failed": ("فشل", "err"), "error": ("خطأ", "err"),
          "working": ("شغال", "ok"), "pending": ("مستني", "warn"), "queued": ("في الطابور", "warn"),
          "paused_for_budget": ("واقف مؤقت (ميزانية)", "warn")}
    UNKNOWN = ("حالة غير معروفة", "warn")

    def __init__(self):
        super().__init__()
        self._skMsg = ""   # آخر رسالة استيراد/تفعيل مهارات، بتترجع مع كل إعادة رسم
        # المعالجات بتتحدد مرة واحدة من MainWindow؛ التصفير في render كان بيمسحها
        self.on_ab = None
        self.on_prio = None
        self.on_skimport = None
        self.on_sktoggle = None
        self.on_gwkey = None
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("التشغيل")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("ابدأ وتابع شغل الشركة الحقيقي")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        self.projBox = QComboBox()
        self.projBox.setMinimumWidth(150)
        self.projBox.setMaximumWidth(190)
        # 67: قبل ما القايمة تتملى (وقبل ما السيرفر يرد) الخانة كانت مستطيل فاضي
        self.projBox.setPlaceholderText("اختار مشروع")
        self.projBox.setToolTip("اختار المشروع اللي بتشتغل عليه")
        head.addWidget(self.projBox)
        lay.addLayout(head)

        ctrl = QFrame()
        ctrl.setObjectName("card")
        cl = QVBoxLayout(ctrl)
        cl.setContentsMargins(16, 16, 16, 16)
        cl.setSpacing(8)
        # 38: صف واحد بـ6 أزرار كان بيقص النص عند 900×620 («افتح فولدر المش…»،
        # «وقف كل حا…»). بقى شبكة 3×2 وكل زرار بعرض نصه.
        brow = QGridLayout()
        brow.setHorizontalSpacing(8)
        brow.setVerticalSpacing(8)
        self.startBtn = QPushButton("ابدأ")
        self.startBtn.setObjectName("primaryBtn")
        self.pauseBtn = QPushButton("وقف مؤقت")
        self.pauseBtn.setObjectName("ghostBtn")
        self.resumeBtn = QPushButton("كمّل")
        self.resumeBtn.setObjectName("ghostBtn")
        self.stopBtn = QPushButton("وقف المشروع")
        self.stopBtn.setObjectName("ghostBtn")
        self.stopAllBtn = QPushButton("وقف كل حاجة")
        self.stopAllBtn.setObjectName("ghostBtn")
        self.folderBtn = QPushButton("افتح فولدر المشروع")
        self.folderBtn.setObjectName("ghostBtn")
        # z253: وضع «إصلاح مشروع موجود» — جنب زرار التشغيل، بنفس الشكل.
        self.repairBtn = QPushButton("أصلح مشروع موجود")
        self.repairBtn.setObjectName("ghostBtn")
        self.repairBtn.setToolTip("يشخّص المشروع بفحوصات حقيقية، ولو فيه حاجة حمرا بيحاول يصلّحها لحد ٦ محاولات")
        self.repairNote = QLabel("")
        self.repairNote.setObjectName("projMeta")
        self.repairNote.setWordWrap(True)
        self.repairNote.setMinimumWidth(240)
        self.repairNote.hide()
        for _i, _b in enumerate((self.startBtn, self.pauseBtn, self.resumeBtn,
                                  self.stopBtn, self.stopAllBtn, self.folderBtn, self.repairBtn)):
            _b.setMinimumWidth(_b.fontMetrics().horizontalAdvance(_b.text()) + 30)
            brow.addWidget(_b, _i // 3, _i % 3)
        cl.addLayout(brow)
        cl.addWidget(self.repairNote)
        state_row = QHBoxLayout()
        self.statePill = None
        self.stateLbl = QLabel("")
        self.stateLbl.setObjectName("cellText")
        self.stateLbl.setWordWrap(True)
        state_row.addWidget(self.stateLbl, 1)
        cl.addLayout(state_row)
        self.statePillHost = state_row
        self.prog = QProgressBar()
        self.prog.setRange(0, 100)
        self.prog.setValue(0)
        self.prog.setTextVisible(False)
        cl.addWidget(self.prog)
        lay.addWidget(ctrl)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(10)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)
        lay.addWidget(self.scroll, 1)

        self.viewCard = QFrame()
        self.viewCard.setObjectName("card")
        vl = QVBoxLayout(self.viewCard)
        vl.setContentsMargins(16, 16, 16, 16)
        vl.setSpacing(8)
        self.viewTitle = QLabel("")
        self.viewTitle.setObjectName("cardTitle")
        vl.addWidget(self.viewTitle)
        self.viewText = QTextEdit()
        self.viewText.setReadOnly(True)
        self.viewText.setMinimumHeight(160)
        self.viewText.setLayoutDirection(Qt.LeftToRight)
        vl.addWidget(self.viewText)
        self.viewCard.hide()
        lay.addWidget(self.viewCard)

        # 149: قسم «وقت الفراغ» — مقفول افتراضيًا، اقتراح + فرق + موافقة لكل دفعة + تراجع.
        # الكارت بيتبني مرة واحدة وبيتحرك لآخر القايمة مع كل رسم: القايمة بتتفضى
        # مع كل تحديث (كل 4 ثواني)، ولو الكارت كان جواها كان اختيار المستخدم
        # في الدفعات بيتمسح وهو بيراجع الفرق.
        self.idleCard = QFrame()
        self.idleCard.setObjectName("card")
        il = QVBoxLayout(self.idleCard)
        il.setContentsMargins(16, 16, 16, 16)
        il.setSpacing(8)
        iht = QLabel("وقت الفراغ")
        iht.setObjectName("cardTitle")
        il.addWidget(iht)
        idn = QLabel("بيقترح بس، ومبيطبّقش حاجة من غير موافقتك على كل دفعة. "
                     "بيشتغل جوه فولدرات المشاريع اللي تسميها بس، ومش بيلمس البرنامج نفسه.")
        idn.setObjectName("projMeta")
        idn.setWordWrap(True)
        idn.setMinimumWidth(1)
        il.addWidget(idn)
        self.idleOn = QCheckBox("مفعّل")
        self.idleOn.setToolTip("لما يتقفل، مفيش اقتراحات ولا تطبيق، حتى لو فيه دفعات مستنية")
        il.addWidget(self.idleOn)
        ipr = QHBoxLayout()
        ipr.setSpacing(8)
        ipl = QLabel("المشاريع المسموحة:")
        ipl.setObjectName("projMeta")
        self.idleProjects = QLineEdit()
        self.idleProjects.setPlaceholderText("اسم المشروع، ومشروع تاني بفاصلة")
        self.idleProjects.setToolTip("الاقتراحات بتشتغل جوه فولدرات المشاريع دي بس")
        ipr.addWidget(ipl)
        ipr.addWidget(self.idleProjects, 1)
        il.addLayout(ipr)
        itm = QHBoxLayout()
        itm.setSpacing(8)
        ia = QLabel("بعد")
        ia.setObjectName("projMeta")
        self.idleMin = QSpinBox()
        self.idleMin.setRange(5, 600)
        self.idleMin.setSuffix(" دقيقة فراغ")
        ib = QLabel("ميزانية")
        ib.setObjectName("projMeta")
        self.idleBud = QSpinBox()
        self.idleBud.setRange(1, 10)
        self.idleBud.setSuffix(" طلب في اليوم")
        self.idleLeft = QLabel("")
        self.idleLeft.setObjectName("projMeta")
        itm.addWidget(ia)
        itm.addWidget(self.idleMin)
        itm.addWidget(ib)
        itm.addWidget(self.idleBud)
        itm.addWidget(self.idleLeft, 1)
        il.addLayout(itm)
        irow = QHBoxLayout()
        irow.setSpacing(8)
        self.idleSaveBtn = QPushButton("احفظ")
        self.idleSaveBtn.setObjectName("ghostBtn")
        self.idleSaveBtn.clicked.connect(lambda: self.on_idle_save and self.on_idle_save(
            self.idleOn.isChecked(),
            [x.strip() for x in self.idleProjects.text().split(",") if x.strip()],
            int(self.idleMin.value()), int(self.idleBud.value())))
        self.idleProposeBtn = QPushButton("اقترح دلوقتي للمشروع الحالي")
        self.idleProposeBtn.setObjectName("ghostBtn")
        self.idleProposeBtn.setToolTip("طلب موديل واحد بيتخصم من ميزانية اليوم")
        self.idleProposeBtn.clicked.connect(lambda: self.on_idle_propose and self.on_idle_propose())
        irow.addWidget(self.idleSaveBtn)
        irow.addWidget(self.idleProposeBtn)
        self.idleMsg = QLabel("")
        self.idleMsg.setObjectName("projMeta")
        self.idleMsg.setWordWrap(True)
        self.idleMsg.setMinimumWidth(1)
        irow.addWidget(self.idleMsg, 1)
        il.addLayout(irow)
        self.idleList = QVBoxLayout()
        self.idleList.setSpacing(8)
        il.addLayout(self.idleList)
        self._idleCfgSig = None
        self._idleBatchSig = None
        self._idleChecked = {}
        self._idleChecks = {}
        self.on_idle_save = None
        self.on_idle_propose = None
        self.on_idle_do = None
        # الكارت بيبدأ في القايمة من أول لحظة: الصفحة بتتعرض قبل أول تحديث،
        # ومن غير كده كان بيبان ناقص لغاية ما السيرفر يرد.
        self.listLay.insertWidget(max(0, self.listLay.count() - 1), self.idleCard)

        self.on_run = None
        self.on_repair = None
        self.on_project = None
        self.on_review = None
        self.on_search = None
        self.on_pkg = None
        self.on_ghsave = None
        self.on_ghimport = None
        self.on_ghexport = None
        self.on_file = None
        self.on_open_folder = None
        self.folderBtn.clicked.connect(lambda: self.on_open_folder and self.on_open_folder())
        self.startBtn.clicked.connect(lambda: self.on_run and self.on_run("start"))
        self.pauseBtn.clicked.connect(lambda: self.on_run and self.on_run("pause"))
        self.resumeBtn.clicked.connect(lambda: self.on_run and self.on_run("resume"))
        self.stopBtn.clicked.connect(lambda: self.on_run and self.on_run("stop"))
        self.stopAllBtn.clicked.connect(lambda: self.on_run and self.on_run("stopall"))
        self.repairBtn.clicked.connect(lambda: self.on_repair and self.on_repair())
        self.projBox.currentTextChanged.connect(lambda n: self.on_project and self.on_project(n))

    def render(self, ops, now, run_state, events, files, routing=None, insights=None, decisions=None, backend_down=False):
        st = (run_state or {}).get("state") or {}
        acc = (run_state or {}).get("accepted", 0)
        tot = (run_state or {}).get("total", 0)
        status = st.get("status", "idle")
        ar, kind = self.ST.get(status, self.UNKNOWN)
        if backend_down:
            # 175: مفيش رد من الباك-إند ≠ مفيش تشغيل.
            ar, kind = ("الباك-إند مش بيرد", "err")
            status = "backend_down"
        if self.statePill is not None:
            self.statePill.hide()
            self.statePill.deleteLater()
            self.statePill = None
        self.statePill = Pill(ar, kind)
        self.statePillHost.addWidget(self.statePill)
        parts = ["تقدم " + str(acc) + "/" + str(tot)]
        if st.get("text"):
            parts.append(str(st["text"]))
        if st.get("model"):
            parts.append(str(st["model"]))
        if st.get("attempt"):
            parts.append("محاولة " + str(st["attempt"]))
        if st.get("updated"):
            parts.append("آخر تحديث " + str(st["updated"]))
        if status == "idle":
            parts.append("مفيش تشغيل شغال دلوقتي — أي أحداث تحت من تشغيل سابق")
        if status == "backend_down":
            parts.append("مفيش رد من الباك-إند — التشغيل ممكن يكون اتقطع. جرّب تحديث الشاشة")
        _be = (run_state or {}).get("backend") or {}
        if isinstance(_be, dict) and _be.get("ts"):
            parts.append("آخر نبضة من الباك-إند " + str(_be.get("ts")) + " (pid " + str(_be.get("pid")) + ")")
        _sticky = getattr(self, "_stickyState", "")
        if _sticky:
            # 165: رسالة الفشل تفضل لحد ما المستخدم يعمل حاجة، مش تختفي مع أول إعادة رسم
            if not getattr(self, "_stickyKeep", False):
                self._stickyState = ""
            self.stateLbl.setText(_sticky)
        else:
            self.stateLbl.setText(" · ".join(parts))
        self.prog.setValue(int(100 * acc / tot) if tot else 0)

        # 149: كارت وقت الفراغ بيتشال قبل التنضيف ويرجع في الآخر، عشان مايتمسحش
        # هو ولا اختيارات المستخدم في الدفعات مع كل تحديث.
        self.listLay.removeWidget(self.idleCard)
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()

        ec = QFrame()
        ec.setObjectName("card")
        el = QVBoxLayout(ec)
        el.setContentsMargins(16, 16, 16, 16)
        el.setSpacing(4)
        et = QLabel("اللي بيحصل")
        et.setObjectName("cardTitle")
        el.addWidget(et)
        events = events or []
        if not events:
            e = QLabel("مفيش أحداث لسه")
            e.setObjectName("emptyTitle")
            el.addWidget(e)
        start_id = None
        for e0 in events:
            if e0.get("kind") == "start":
                start_id = e0.get("id")
        for e0 in events[-80:]:
            stale = bool(start_id and e0.get("id") and e0["id"] < start_id)
            kind2 = e0.get("kind", "")
            txt = ("(تشغيل سابق) " if stale else "") + str(e0.get("ts", ""))[5:10] + " " + str(e0.get("ts", ""))[11:19] + " " + str(e0.get("role", "")) + (" [" + str(e0["model"]) + "]" if e0.get("model") else "") + ": " + str(e0.get("text", ""))
            l = QLabel(txt)
            l.setObjectName("okText" if kind2 in ("start", "done", "gate") and not stale else ("errText" if kind2 in ("error", "blocked", "limit") and not stale else "projMeta"))
            l.setWordWrap(True)
            el.addWidget(l)
        self.listLay.insertWidget(0, ec)

        # recent routing decisions: which provider/model was tried and why it moved on
        routing = routing or {}
        ritems = routing.get("items") or []
        rc = QFrame()
        rc.setObjectName("card")
        rl2 = QVBoxLayout(rc)
        rl2.setContentsMargins(16, 16, 16, 16)
        rl2.setSpacing(4)
        rt = QLabel("ليه الموديل ده؟ (آخر قرارات التوجيه)")
        rt.setObjectName("cardTitle")
        rl2.addWidget(rt)
        if not ritems:
            e0 = QLabel("لسه مفيش طلبات النهارده")
            e0.setObjectName("emptyTitle")
            rl2.addWidget(e0)
        for it in ritems[:10]:
            head = str(it.get("Time", ""))[11:19] + " — " + str(it.get("Requested", "")) + " → " + str(it.get("Result", ""))
            hl = QLabel(head)
            hl.setObjectName("cellText")
            rl2.addWidget(hl)
            for a in (it.get("Attempts") or [])[:4]:
                al2 = QLabel("   " + str(a.get("provider", "")) + " / " + str(a.get("model", "")) + ": " +
                             ("نجح ✓" if a.get("status") == 200 else str(a.get("status", "")) + " " + str(a.get("reason", ""))))
                al2.setObjectName("projMeta")
                rl2.addWidget(al2)
        self.listLay.insertWidget(1, rc)

        # insights from real request logs: rule proposals, provider degradation, model stats
        ins = insights or {}
        # 150: الكارت بيتعاد بناؤه في كل رندر. من غير مسح اللي قبله كانت تنبيهات
        # التدهور القديمة تفضل معروضة بعد ما تختفي من السيرفر (فشل بايت على
        # الشاشة)، والكروت تتراكم فوق بعض. بنشيل القديم الأول.
        _old_ins = getattr(self, "_insCard", None)
        if _old_ins is not None:
            try:
                self.listLay.removeWidget(_old_ins)
                _old_ins.setParent(None)
                _old_ins.deleteLater()
            except Exception:
                pass
        ic = QFrame()
        ic.setObjectName("card")
        il = QVBoxLayout(ic)
        il.setContentsMargins(16, 16, 16, 16)
        il.setSpacing(4)
        it = QLabel("رؤى من الشغل الحقيقي")
        it.setObjectName("cardTitle")
        il.addWidget(it)
        shown = False
        for d in (ins.get("degradation") or [])[:5]:
            dl = QLabel("⚠ " + str(d.get("note", "")))
            dl.setObjectName("warnText")
            dl.setWordWrap(True)
            il.addWidget(dl)
            shown = True
        for p in (ins.get("rule_proposals") or [])[:5]:
            pl = QLabel("💡 " + str(p.get("proposal", "")))
            pl.setObjectName("projMeta")
            pl.setWordWrap(True)
            il.addWidget(pl)
            shown = True
        models = (ins.get("models") or [])[:5]
        for m in models:
            tot = (m.get("ok") or 0) + (m.get("fail") or 0)
            ml = QLabel(str(m.get("provider", "")) + " / " + str(m.get("model", "")) + ": " + str(m.get("ok", 0)) + " ناجح من " + str(tot))
            ml.setObjectName("cellText")
            il.addWidget(ml)
            shown = True
        if not shown:
            e0 = QLabel("لسه مفيش بيانات كفاية من الطلبات الحقيقية")
            e0.setObjectName("emptyTitle")
            il.addWidget(e0)
        self._insCard = ic
        self.listLay.insertWidget(2, ic)

        # decision log: why things happened, newest first
        dec = decisions or {}
        ditems = dec.get("items") or []
        dc = QFrame()
        dc.setObjectName("card")
        dl2 = QVBoxLayout(dc)
        dl2.setContentsMargins(16, 16, 16, 16)
        dl2.setSpacing(4)
        dt = QLabel("سجل القرارات")
        dt.setObjectName("cardTitle")
        dl2.addWidget(dt)
        if not ditems:
            e0 = QLabel("لسه مفيش قرارات متسجلة")
            e0.setObjectName("emptyTitle")
            dl2.addWidget(e0)
        for d0 in ditems[:12]:
            line = str(d0.get("time", ""))[5:16] + " — " + str(d0.get("decision", ""))
            if d0.get("reason"):
                line += " (" + str(d0["reason"]) + ")"
            dl = QLabel(line)
            dl.setObjectName("projMeta")
            dl.setWordWrap(True)
            dl2.addWidget(dl)
        self.listLay.insertWidget(3, dc)

        # project tools: self-review, word search, export package, GitHub sync
        tc = QFrame()
        tc.setObjectName("card")
        tl = QVBoxLayout(tc)
        tl.setContentsMargins(16, 16, 16, 16)
        tl.setSpacing(8)
        tt = QLabel("أدوات المشروع")
        tt.setObjectName("cardTitle")
        tl.addWidget(tt)
        revRow = QHBoxLayout()
        revRow.setSpacing(8)
        self.revBtn = QPushButton("راجع الكود")
        self.revBtn.setObjectName("ghostBtn")
        self.revLbl = QLabel("")
        self.revLbl.setObjectName("projMeta")
        self.revLbl.setWordWrap(True)
        revRow.addWidget(self.revBtn)
        revRow.addWidget(self.revLbl, 1)
        tl.addLayout(revRow)
        srchRow = QHBoxLayout()
        srchRow.setSpacing(8)
        self.projSearch = QLineEdit()
        self.projSearch.setPlaceholderText("بحث بالكلمات في ملفات المشروع…")
        self.projSearch.setAccessibleName("البحث في ملفات المشروع")
        self.srchBtn = QPushButton("دوّر")
        self.srchBtn.setObjectName("ghostBtn")
        srchRow.addWidget(self.projSearch, 1)
        srchRow.addWidget(self.srchBtn)
        tl.addLayout(srchRow)
        self.srchLbl = QLabel("")
        self.srchLbl.setObjectName("projMeta")
        self.srchLbl.setWordWrap(True)
        tl.addWidget(self.srchLbl)
        expRow = QHBoxLayout()
        expRow.setSpacing(8)
        self.pkgBtn = QPushButton("تصدير حزمة المشروع")
        self.pkgBtn.setObjectName("ghostBtn")
        self.ghTokenIn = QLineEdit()
        self.ghTokenIn.setPlaceholderText("توكن GitHub لمزامنة المشاريع (اختياري)…")
        self.ghTokenIn.setEchoMode(QLineEdit.Password)
        self.ghSaveBtn = QPushButton("حفظ التوكن")
        self.ghSaveBtn.setObjectName("ghostBtn")
        expRow.addWidget(self.pkgBtn)
        expRow.addWidget(self.ghTokenIn, 1)
        expRow.addWidget(self.ghSaveBtn)
        tl.addLayout(expRow)
        ghRow = QHBoxLayout()
        ghRow.setSpacing(8)
        self.ghRepo = QLineEdit()
        self.ghRepo.setPlaceholderText("owner/repo")
        self.ghImportBtn = QPushButton("استورد من GitHub")
        self.ghImportBtn.setMinimumWidth(self.ghImportBtn.fontMetrics().horizontalAdvance("استورد من GitHub") + 30)
        self.ghImportBtn.setObjectName("ghostBtn")
        self.ghExportBtn = QPushButton("صدّر لـ GitHub")
        self.ghExportBtn.setMinimumWidth(self.ghExportBtn.fontMetrics().horizontalAdvance("صدّر لـ GitHub") + 30)
        self.ghExportBtn.setObjectName("ghostBtn")
        self.ghLbl = QLabel("")
        self.ghLbl.setObjectName("projMeta")
        self.ghLbl.setWordWrap(True)
        ghRow.addWidget(self.ghRepo, 1)
        ghRow.addWidget(self.ghImportBtn)
        ghRow.addWidget(self.ghExportBtn)
        tl.addLayout(ghRow)
        tl.addWidget(self.ghLbl)
        abRow = QHBoxLayout()
        abRow.setSpacing(8)
        self.abA = QLineEdit(); self.abA.setPlaceholderText("موديل A (auto)")
        self.abB = QLineEdit(); self.abB.setPlaceholderText("موديل B (auto-light)")
        self.abPrompt = QLineEdit(); self.abPrompt.setPlaceholderText("اكتب سؤال المقارنة…")
        self.abBtn = QPushButton("قارن A/B")
        self.abBtn.setObjectName("ghostBtn")
        abRow.addWidget(self.abA, 1)
        abRow.addWidget(self.abB, 1)
        tl.addLayout(abRow)
        abPromptRow = QHBoxLayout()
        abPromptRow.setSpacing(8)
        abPromptRow.addWidget(self.abPrompt, 1)
        abPromptRow.addWidget(self.abBtn)
        tl.addLayout(abPromptRow)
        self.abLbl = QLabel("")
        self.abLbl.setObjectName("projMeta")
        self.abLbl.setWordWrap(True)
        tl.addWidget(self.abLbl)
        prioRow = QHBoxLayout()
        prioRow.setSpacing(8)
        prioLbl = QLabel("أولوية المشروع:")
        prioLbl.setObjectName("projMeta")
        self.prioBox = QComboBox()
        self.prioBox.addItems(["1 (الأعلى)", "2", "3 (الأقل)"])
        # العرض من أطول نص، مش رقم ثابت: «1 (الأعلى)» كانت بتتقص لـ«1 (الأع…»
        self.prioBox.setMinimumWidth(self.prioBox.fontMetrics().horizontalAdvance("1 (الأعلى)") + 46)
        self.prioBtn = QPushButton("حدد الأولوية")
        self.prioBtn.setObjectName("ghostBtn")
        self.prioLbl = QLabel("")
        self.prioLbl.setObjectName("projMeta")
        self.prioLbl.setWordWrap(True)
        prioRow.addWidget(prioLbl); prioRow.addWidget(self.prioBox); prioRow.addWidget(self.prioBtn); prioRow.addWidget(self.prioLbl, 1)
        tl.addLayout(prioRow)
        skRow = QHBoxLayout()
        skRow.setSpacing(8)
        self.skRepo = QLineEdit()
        self.skRepo.setPlaceholderText("repo مهارات عام (owner/name)…")
        self.skImportBtn = QPushButton("استورد مهارات")
        self.skImportBtn.setObjectName("ghostBtn")
        self.skCollBox = QComboBox()
        self.skCollBox.setMinimumWidth(130)
        self.skOnBtn = QPushButton("فعّل")
        self.skOnBtn.setObjectName("ghostBtn")
        self.skOffBtn = QPushButton("وقّف")
        self.skOffBtn.setObjectName("ghostBtn")
        skRow.addWidget(self.skRepo, 1)
        skRow.addWidget(self.skImportBtn)
        skToggleRow = QHBoxLayout()
        skToggleRow.setSpacing(8)
        skToggleRow.addWidget(self.skCollBox, 1)
        skToggleRow.addWidget(self.skOnBtn)
        skToggleRow.addWidget(self.skOffBtn)
        # نتيجة الاستيراد جانب الزرار نفسه: تحت في سطر منفصل كانت بره الشاشة،
        # فالضغط كان بيبان كأنه ماعملش حاجة
        self.skMsg = QLabel("")
        self.skMsg.setObjectName("projMeta")
        self.skMsg.setWordWrap(True)
        self.skMsg.setMinimumWidth(1)
        skRow.addWidget(self.skMsg, 1)
        tl.addLayout(skRow)
        tl.addLayout(skToggleRow)
        self.skLbl = QLabel("")
        self.skLbl.setObjectName("projMeta")
        self.skLbl.setWordWrap(True)
        tl.addWidget(self.skLbl)
        # الصفحة بتتبني من جديد مع كل render، فالرسالة بتتحفظ في _skMsg وبتترجع هنا:
        # من غير كده أي إعادة رسم بتمسح نتيجة الاستيراد ويبان الزرار كأنه ماعملش حاجة
        _sk_keep = getattr(self, "_skMsg", "")
        if _sk_keep:
            self.skMsg.setText(_sk_keep)
        gwRow = QHBoxLayout()
        gwRow.setSpacing(8)
        self.gwKeyIn = QLineEdit()
        self.gwKeyIn.setPlaceholderText("مفتاح بوابة العملاء (للأجهزة التانية)…")
        self.gwKeyIn.setEchoMode(QLineEdit.Password)
        self.gwSaveBtn = QPushButton("حفظ مفتاح البوابة")
        self.gwSaveBtn.setObjectName("ghostBtn")
        self.gwLbl = QLabel("")
        self.gwLbl.setObjectName("projMeta")
        gwRow.addWidget(self.gwKeyIn, 1)
        gwRow.addWidget(self.gwSaveBtn)
        gwRow.addWidget(self.gwLbl, 1)
        tl.addLayout(gwRow)
        self.cmpLbl = QLabel("")
        self.cmpLbl.setObjectName("projMeta")
        self.cmpLbl.setWordWrap(True)
        tl.addWidget(self.cmpLbl)
        self.listLay.insertWidget(4, tc)
        self.revBtn.clicked.connect(lambda: self.on_review and self.on_review())
        self.srchBtn.clicked.connect(lambda: self.on_search and self.on_search(self.projSearch.text().strip()))
        self.projSearch.returnPressed.connect(lambda: self.on_search and self.on_search(self.projSearch.text().strip()))
        self.pkgBtn.clicked.connect(lambda: self.on_pkg and self.on_pkg())
        self.ghSaveBtn.clicked.connect(lambda: self.on_ghsave and self.on_ghsave(self.ghTokenIn.text().strip()))
        self.ghImportBtn.clicked.connect(lambda: self.on_ghimport and self.on_ghimport(self.ghRepo.text().strip()))
        self.ghExportBtn.clicked.connect(lambda: self.on_ghexport and self.on_ghexport(self.ghRepo.text().strip()))
        # ممنوع تصفير المعالجات هنا: الصفحة بتتبني من جديد مع كل render، وده كان
        # بيمسح اللي MainWindow وصّله، فالزرار (استورد مهارات وغيره) بيبقى ميت
        self.gwSaveBtn.clicked.connect(lambda: self.on_gwkey and self.on_gwkey(self.gwKeyIn.text().strip()))
        self.skImportBtn.clicked.connect(lambda: self.on_skimport and self.on_skimport(self.skRepo.text().strip()))
        self.skOnBtn.clicked.connect(lambda: self.on_sktoggle and self.on_sktoggle(self.skCollBox.currentText(), True))
        self.skOffBtn.clicked.connect(lambda: self.on_sktoggle and self.on_sktoggle(self.skCollBox.currentText(), False))
        self.abBtn.clicked.connect(lambda: self.on_ab and self.on_ab(self.abA.text().strip(), self.abB.text().strip(), self.abPrompt.text().strip()))
        self.prioBtn.clicked.connect(lambda: self.on_prio and self.on_prio(int(self.prioBox.currentText().split()[0])))

        fc = QFrame()
        fc.setObjectName("card")
        fl = QVBoxLayout(fc)
        fl.setContentsMargins(16, 16, 16, 16)
        fl.setSpacing(8)
        ft = QLabel("الملفات")
        ft.setObjectName("cardTitle")
        fl.addWidget(ft)
        files = files or []
        if not files:
            e = QLabel("لسه مفيش ملفات")
            e.setObjectName("emptyTitle")
            fl.addWidget(e)
        for name in files[:60]:
            r = QHBoxLayout()
            pth = QLabel(str(name))
            pth.setObjectName("cellMono")
            pth.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
            r.addWidget(pth, 1)
            vb = QPushButton("اعرض")
            vb.setObjectName("ghostBtn")
            nm = str(name)
            vb.clicked.connect(lambda _=False, p=nm: self.on_file and self.on_file(p))
            r.addWidget(vb)
            fl.addLayout(r)
        self.listLay.insertWidget(1, fc)

        oc = QFrame()
        oc.setObjectName("card")
        ol = QVBoxLayout(oc)
        ol.setContentsMargins(16, 16, 16, 16)
        ol.setSpacing(4)
        ot = QLabel("عمليات النظام · آخر تحديث " + (now or "—"))
        ot.setObjectName("cardTitle")
        ol.addWidget(ot)
        ops = ops or []
        if not ops:
            e = QLabel("مفيش عمليات ظاهرة دلوقتي")
            e.setObjectName("emptyTitle")
            ol.addWidget(e)
        for op in ops:
            if op.get("id") == "linux" and not sys.platform.startswith("linux"):
                continue
            top = QHBoxLayout()
            name = QLabel(op.get("title", ""))
            name.setObjectName("projName")
            top.addWidget(name)
            if op.get("progress"):
                pr = QLabel(op["progress"])
                pr.setObjectName("projMeta")
                top.addWidget(pr)
            top.addStretch(1)
            st2 = op.get("state", "idle")
            det2 = str(op.get("detail", ""))
            if st2 in ("failed", "error") and ("متحدد" in det2 or "مش محدد" in det2):
                kind3, ar2 = "warn", "لسه مش مظبوط"
            else:
                kind3 = {"running": "ok", "done": "ok", "idle": "warn", "blocked": "err", "error": "err", "failed": "err", "paused": "warn", "stopped": "warn"}.get(st2, "warn")
                ar2 = {"running": "شغال", "done": "خلص", "idle": "مستني", "blocked": "متوقف", "error": "خطأ", "failed": "فشل", "paused": "متوقف مؤقتًا", "stopped": "متوقف"}.get(st2, "حالة غير معروفة")
            # D08: الشارة كانت بتطبع «مستني idle» — العربي وبعده الحالة الخام.
            top.addWidget(Pill(ar2, kind3))
            ol.addLayout(top)
            if op.get("detail"):
                d = QLabel(op["detail"])
                d.setObjectName("projMeta")
                d.setWordWrap(True)
                ol.addWidget(d)
            if op.get("when"):
                w = QLabel(op["when"])
                w.setObjectName("projMeta")
                ol.addWidget(w)
        self.listLay.insertWidget(2, oc)
        self.listLay.insertWidget(max(0, self.listLay.count() - 1), self.idleCard)
        self.idleCard.show()

    IDLE_ST = {"pending": "مستنية موافقتك", "applied": "اتطبّقت", "rejected": "مرفوضة",
               "stale": "بايتة (الملف اتغيّر)", "undone": "اتشالت"}

    def render_idle(self, cfg_resp, batches_resp, force=False):
        """149: إعدادات وقت الفراغ والدفعات من السيرفر.

        الخانات بتتغير بس لما اللي في السيرفر يتغير (أو بعد حفظ/رفض بforce)،
        عشان كتابة المستخدم ماتتمسحش وهي بيكتب.
        """
        cfg_resp = cfg_resp if isinstance(cfg_resp, dict) else {}
        cf = cfg_resp.get("config") if isinstance(cfg_resp.get("config"), dict) else None
        if cf is None and cfg_resp.get("enabled") is not None:
            cf = cfg_resp
        if cf is None:
            if not self.idleMsg.text():
                self.idleMsg.setText("مقدرتش أجيب إعدادات وقت الفراغ")
        else:
            try:
                sig = (bool(cf.get("enabled")), tuple(cf.get("projects") or []),
                       int(cf.get("idle_minutes") or 0), int(cf.get("daily_budget") or 0))
            except Exception:
                sig = None
            if sig is not None and (force or sig != self._idleCfgSig):
                self._idleCfgSig = sig
                self.idleOn.setChecked(sig[0])
                self.idleProjects.setText(", ".join(str(x) for x in sig[1]))
                self.idleMin.setValue(max(5, sig[2] or 15))
                self.idleBud.setValue(min(10, max(1, sig[3] or 2)))
            left = cfg_resp.get("budget_left")
            if left is not None:
                self.idleLeft.setText("المتبقي النهارده: %s طلب" % left)
        bs = batches_resp if isinstance(batches_resp, dict) else {}
        lst = [b for b in (bs.get("batches") or []) if isinstance(b, dict)]
        # الأحدث الأول: ملف الدفعات مش مضمون إنه مرتب
        lst.sort(key=lambda b: str(b.get("created") or ""))
        try:
            sig2 = json.dumps([[b.get("id"), b.get("status"), b.get("applied"),
                                [[k.get("path"), k.get("added"), k.get("removed"), k.get("diff")]
                                 for k in (b.get("changes") or []) if isinstance(k, dict)]]
                               for b in lst[-5:]], ensure_ascii=False, default=str)
        except Exception:
            sig2 = None
        if sig2 is None or sig2 != self._idleBatchSig:
            self._idleBatchSig = sig2
            self._idle_rebuild(lst)

    def _idle_clear(self):
        while self.idleList.count():
            it = self.idleList.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.setParent(None)
                w.deleteLater()
                continue
            sub = it.layout()
            if sub is not None:
                while sub.count():
                    s2 = sub.takeAt(0)
                    if s2.widget() is not None:
                        s2.widget().hide()
                        s2.widget().setParent(None)
                        s2.widget().deleteLater()

    def _idle_rebuild(self, batches):
        self._idle_clear()
        self._idleChecks = {}
        if not batches:
            e = QLabel("مفيش دفعات لسه. «اقترح دلوقتي» بيجيب أول اقتراح، ومفيش أي ملف بيتغيّر قبل موافقتك.")
            e.setObjectName("emptyTitle")
            e.setWordWrap(True)
            e.setMinimumWidth(1)
            self.idleList.addWidget(e)
            return
        for b in list(batches)[-5:][::-1]:
            bid = str(b.get("id") or "")
            st = str(b.get("status") or "")
            box = QFrame()
            bl = QVBoxLayout(box)
            bl.setContentsMargins(0, 6, 0, 0)
            bl.setSpacing(4)
            head = QHBoxLayout()
            head.setSpacing(8)
            hn = QLabel(str(b.get("project") or ""))
            hn.setObjectName("projName")
            head.addWidget(hn)
            head.addWidget(Pill(self.IDLE_ST.get(st, "حالة غير معروفة"),
                                "ok" if st == "applied" else ("warn" if st == "pending" else "mut")))
            head.addStretch(1)
            if b.get("created"):
                # التاريخ والوقت في سطر لوحده باتجاه LTR، عشان مايتلخبطوش مع العربي
                cr = QLabel(str(b.get("created")))
                cr.setObjectName("projMeta")
                cr.setLayoutDirection(Qt.LeftToRight)
                head.addWidget(cr)
            bl.addLayout(head)
            if b.get("report"):
                rp = QLabel(str(b.get("report")))
                rp.setObjectName("projMeta")
                rp.setWordWrap(True)
                rp.setMinimumWidth(1)
                bl.addWidget(rp)
            if st == "pending":
                checks = []
                for k in (b.get("changes") or []):
                    if not isinstance(k, dict):
                        continue
                    path = str(k.get("path") or "")
                    ckb = QCheckBox(path)
                    ckb.setLayoutDirection(Qt.LeftToRight)
                    ckb.setToolTip("شيل العلامة لو الملف ده مش عايزه يتغيّر")
                    key = (bid, path)
                    ckb.setChecked(bool(self._idleChecked.get(key, True)))
                    ckb.toggled.connect(lambda on, kk=key: self._idleChecked.__setitem__(kk, bool(on)))
                    bl.addWidget(ckb)
                    meta = QLabel("+" + str(k.get("added", 0)) + " -" + str(k.get("removed", 0)) +
                                  (" · " + str(k.get("reason")) if k.get("reason") else ""))
                    meta.setObjectName("projMeta")
                    meta.setWordWrap(True)
                    meta.setMinimumWidth(1)
                    bl.addWidget(meta)
                    dv = QTextEdit()
                    dv.setReadOnly(True)
                    dv.setLayoutDirection(Qt.LeftToRight)
                    dv.setPlainText(str(k.get("diff") or ""))
                    # اتجاه الفقرة LTR بالثابت: من غير كده سطور الفرق اللي فيها
                    # عربي بتتقلب، وعلامة + أو - بتقف في آخر السطر بدل أوله
                    _opt = dv.document().defaultTextOption()
                    _opt.setTextDirection(Qt.LeftToRight)
                    _opt.setAlignment(Qt.AlignLeft)
                    dv.document().setDefaultTextOption(_opt)
                    dv.setMinimumHeight(70)
                    dv.setMaximumHeight(150)
                    f = QFont("monospace")
                    f.setStyleHint(QFont.Monospace)
                    f.setPointSize(max(8, self.font().pointSize() - 1))
                    dv.setFont(f)
                    bl.addWidget(dv)
                    checks.append(ckb)
                self._idleChecks[bid] = checks
                row = QHBoxLayout()
                row.setSpacing(8)
                okb = QPushButton("وافق على المحدد")
                okb.setObjectName("primaryBtn")
                okb.clicked.connect(lambda _=False, b2=bid: self._idle_act(b2, "approve"))
                no = QPushButton("ارفض الدفعة")
                no.setObjectName("ghostBtn")
                no.clicked.connect(lambda _=False, b2=bid: self._idle_act(b2, "reject"))
                row.addWidget(okb)
                row.addWidget(no)
                row.addStretch(1)
                bl.addLayout(row)
            elif st == "applied":
                ap = QLabel("اتطبّق على الملفات دي:")
                ap.setObjectName("okText")
                bl.addWidget(ap)
                ap2 = QLabel(", ".join(str(x) for x in (b.get("applied") or [])))
                ap2.setObjectName("okText")
                ap2.setWordWrap(True)
                ap2.setMinimumWidth(1)
                ap2.setLayoutDirection(Qt.LeftToRight)
                bl.addWidget(ap2)
                r2 = QHBoxLayout()
                un = QPushButton("ارجع عنها")
                un.setObjectName("ghostBtn")
                un.clicked.connect(lambda _=False, b2=bid: self._idle_act(b2, "undo"))
                r2.addWidget(un)
                r2.addStretch(1)
                bl.addLayout(r2)
            self.idleList.addWidget(box)

    def _idle_act(self, bid, act):
        paths = [c.text() for c in (self._idleChecks.get(bid) or []) if c.isChecked()]
        if act == "approve" and not paths:
            self.idleMsg.setText("اختار ملف واحد على الأقل من الدفعة.")
            return
        if self.on_idle_do:
            self.on_idle_do(bid, act, paths)

    def show_file(self, path, text, ok=True):
        self.viewTitle.setText(path if ok else "خطأ")
        self.viewText.setPlainText(text)
        self.viewCard.show()


def guard_every_text(s):
    """«5m0s» من الخدمة نفسها → «5 دقايق». الرقم هو اللي جاي منها، مفيش اختراع."""
    s = str(s or "").strip()
    m = re.match(r"^(\d+)m", s)
    if m:
        n = int(m.group(1))
        if n == 1:
            return "دقيقة"
        if n == 2:
            return "دقيقتين"
        if n <= 10:
            return "%d دقايق" % n
        return "%d دقيقة" % n
    m = re.match(r"^(\d+)h", s)
    if m:
        return "%d ساعة" % int(m.group(1))
    return s


class GuardPage(QWidget):
    """z263: «الحارس» في الواجهة — بدء/إيقاف، حالة كل مشروع، وآخر 5 سطور من التقرير.

    كل اللي بيتعرض هنا جاي من /api/guard/status نفسه. مفيش حالة مخترعة: مشروع
    لسه ماتفحصش بيتقال عنه «لسه ماتفحصش»، مش «سليم».
    """

    def __init__(self):
        super().__init__()
        self._wrapLbls = []
        self._sig = None
        self.on_start = None
        self.on_stop = None
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)
        head = QHBoxLayout()
        t = QLabel("الحارس")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        self.sub = QLabel("مراقبة محلية: فحص حقيقي كل فترة، وإصلاح تلقائي لو بقى أحمر، وتقرير على القرص")
        self.sub.setObjectName("pageSub")
        self.sub.setWordWrap(True)
        head.addWidget(self.sub)
        head.addStretch(1)
        lay.addLayout(head)

        ctrl = QFrame()
        ctrl.setObjectName("card")
        cl = QVBoxLayout(ctrl)
        cl.setContentsMargins(16, 16, 16, 16)
        cl.setSpacing(8)
        self.runLbl = QLabel("")
        self.runLbl.setObjectName("cardTitle")
        cl.addWidget(self.runLbl)
        brow = QHBoxLayout()
        brow.setSpacing(8)
        self.startBtn = QPushButton("ابدأ المراقبة")
        self.startBtn.setObjectName("primaryBtn")
        self.startBtn.setToolTip("يفحص المشروع الحالي بفحوصات حقيقية، ويصلّح لو بقى أحمر، ويكتب تقرير")
        self.stopBtn = QPushButton("وقّف المراقبة")
        self.stopBtn.setObjectName("ghostBtn")
        self.stopBtn.setToolTip("يوقف المراقبة. الملفات اللي اتصلحت قبل كده بتفضل زي ما هي")
        for _b in (self.startBtn, self.stopBtn):
            _b.setMinimumWidth(_b.fontMetrics().horizontalAdvance(_b.text()) + 30)
        brow.addWidget(self.startBtn)
        brow.addWidget(self.stopBtn)
        brow.addStretch(1)
        cl.addLayout(brow)
        self.stateLbl = QLabel("")
        self.stateLbl.setObjectName("cellText")
        self.stateLbl.setWordWrap(True)
        self.stateLbl.setMinimumWidth(240)
        cl.addWidget(self.stateLbl)
        lay.addWidget(ctrl)

        self.projBox = QVBoxLayout()
        self.projBox.setSpacing(6)
        lay.addLayout(self.projBox)

        rep = QFrame()
        rep.setObjectName("card")
        rl = QVBoxLayout(rep)
        rl.setContentsMargins(16, 16, 16, 16)
        rl.setSpacing(4)
        rt = QLabel("آخر 5 سطور من التقرير")
        rt.setObjectName("cardTitle")
        rl.addWidget(rt)
        self.repNote = QLabel("التقرير بيتكتب في ملف على القرص جوه مجلد البرنامج، مش في قاعدة بيانات")
        self.repNote.setObjectName("projMeta")
        self.repNote.setWordWrap(True)
        self.repNote.setMinimumWidth(240)
        rl.addWidget(self.repNote)
        self.repBox = QVBoxLayout()
        self.repBox.setSpacing(2)
        rl.addLayout(self.repBox)
        lay.addWidget(rep)
        lay.addStretch(1)
        self._wrapLbls.append(self.repNote)
        self.startBtn.clicked.connect(lambda: self.on_start and self.on_start())
        self.stopBtn.clicked.connect(lambda: self.on_stop and self.on_stop())

    def resizeEvent(self, e):
        """النص الملتف لازم يقول ارتفاعه الحقيقي، وإلا آخر سطر بيتقطع."""
        super().resizeEvent(e)
        self._fit_wraps()

    def _fit_wraps(self):
        for w in list(getattr(self, "_wrapLbls", [])):
            try:
                h = w.heightForWidth(max(1, w.width()))
                if h > w.minimumHeight():
                    w.setMinimumHeight(h)
            except Exception:
                continue

    def _clear(self, box):
        while box.count():
            it = box.takeAt(0)
            w = it.widget()
            if w is not None:
                w.hide()
                w.deleteLater()

    def _line(self, box, text, name="projMeta", wrap=True):
        l = QLabel(text)
        l.setObjectName(name)
        l.setWordWrap(wrap)
        if wrap:
            l.setMinimumWidth(240)
            self._wrapLbls.append(l)
        box.addWidget(l)
        return l

    def render(self, st):
        st = st or {}
        running = bool(st.get("running"))
        every = str(st.get("every") or "")
        try:
            ticks = int(st.get("ticks") or 0)
        except Exception:
            ticks = 0
        rep_at = str(st.get("report_at") or "")
        last = st.get("last") or {}
        projs = [str(p) for p in (st.get("projects") or [])]
        rep = [str(x).strip() for x in (st.get("report") or []) if str(x).strip()]
        sig = (running, every, ticks, rep_at, tuple(projs),
               tuple(sorted((str(k), str((v or {}).get("status") or ""), str((v or {}).get("at") or ""),
                             str((v or {}).get("message") or "")) for k, v in last.items())),
               tuple(rep))
        if sig == self._sig:
            return
        self._sig = sig
        if running:
            head = "شغال"
            if every:
                head += " — فحص كل " + guard_every_text(every)
            head += "، عدد الدورات: " + str(ticks)
        else:
            head = "واقف"
        if rep_at:
            head += " — آخر تقرير " + rep_at
        self.runLbl.setText(head)
        self.startBtn.setEnabled(not running)
        self.stopBtn.setEnabled(running)

        self._clear(self.projBox)
        self._clear(self.repBox)
        self._wrapLbls = [self.repNote]
        if not projs:
            self._line(self.projBox, "مفيش مشاريع مراقبة. اختار مشروع من فوق ودوس «ابدأ المراقبة».")
        for name in projs:
            holder = QWidget()
            row = QHBoxLayout(holder)
            row.setContentsMargins(0, 0, 0, 0)
            row.setSpacing(8)
            nm = QLabel(name)
            nm.setObjectName("projName")
            nm.setWordWrap(True)
            row.addWidget(nm, 1)
            gp = last.get(name) or {}
            stat = str(gp.get("status") or "")
            label, kind = {"healthy": ("سليم", "ok"),
                           "red": ("أحمر", "err"),
                           "unknown": ("مش قادر أتأكد", "warn")}.get(stat, ("لسه ماتفحصش", "warn"))
            pill = Pill(label, kind)
            row.addWidget(pill, 0, Qt.AlignLeft)
            self.projBox.addWidget(holder)
            msg = clean_user_text(str(gp.get("message") or ""))
            if msg:
                self._line(self.projBox, msg)
        if not rep:
            self._line(self.repBox, "لسه مفيش تقرير — التقرير بيتكتب بعد أول دورة فحص.")
        for line in rep[-5:]:
            self._line(self.repBox, line)
        self._fit_wraps()


class FriendsPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        head = QHBoxLayout()
        t = QLabel("الأصدقاء")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        s = QLabel("وافق على أجهزة أصحابك بعبارة الملكية")
        s.setObjectName("pageSub")
        head.addWidget(s)
        head.addStretch(1)
        lay.addLayout(head)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.listBox = QWidget()
        self.listBox.setObjectName("specInner")
        self.listLay = QVBoxLayout(self.listBox)
        self.listLay.setContentsMargins(0, 0, 0, 0)
        self.listLay.setSpacing(10)
        self.listLay.addStretch(1)
        self.scroll.setWidget(self.listBox)

        self.form = QFrame()
        self.form.setObjectName("card")
        fl = QVBoxLayout(self.form)
        fl.setContentsMargins(16, 16, 16, 16)
        fl.setSpacing(8)
        ft = QLabel("الموافقة على جهاز جديد")
        ft.setObjectName("cardTitle")
        fl.addWidget(ft)
        note = QLabel("صاحبك يبعتلك الـ Device ID وبصمة جهازه من شاشة رفيق، وانت توقع موافقة بعبارة الملكية. الكود الناتج يتبعتله مرة واحدة.")
        note.setObjectName("projMeta")
        note.setWordWrap(True)
        fl.addWidget(note)
        self.nameIn = QLineEdit()
        self.nameIn.setPlaceholderText("اسم الصاحب")
        fl.addWidget(self.nameIn)
        self.devIn = QLineEdit()
        self.devIn.setPlaceholderText("Device ID")
        self.devIn.setLayoutDirection(Qt.LeftToRight)
        fl.addWidget(self.devIn)
        self.machIn = QLineEdit()
        self.machIn.setPlaceholderText("بصمة الجهاز (machine)")
        self.machIn.setLayoutDirection(Qt.LeftToRight)
        fl.addWidget(self.machIn)
        self.phraseIn = QLineEdit()
        self.phraseIn.setPlaceholderText("عبارة الملكية (16 كلمة بالمسافات)")
        fl.addWidget(self.phraseIn)
        self.signBtn = QPushButton("وقّع الموافقة")
        self.signBtn.setObjectName("primaryBtn")
        fl.addWidget(self.signBtn, 0, Qt.AlignLeft)
        self.outMsg = QLabel("")
        self.outMsg.setObjectName("projMeta")
        self.outMsg.setWordWrap(True)
        fl.addWidget(self.outMsg)
        self.codeBox = QTextEdit()
        self.codeBox.setReadOnly(True)
        self.codeBox.setFixedHeight(70)
        self.codeBox.setLayoutDirection(Qt.LeftToRight)
        self.codeBox.hide()
        fl.addWidget(self.codeBox)
        lay.addWidget(self.form)
        lay.addWidget(self.scroll, 1)

        self.on_approve = None
        self.on_revoke = None
        self.signBtn.clicked.connect(lambda: self.on_approve and self.on_approve(
            self.nameIn.text().strip(), self.devIn.text().strip(),
            self.machIn.text().strip(), self.phraseIn.text().strip()))

    def render(self, owner, friends):
        while self.listLay.count() > 1:
            it = self.listLay.takeAt(0)
            if it.widget():
                it.widget().hide()
                it.widget().deleteLater()
        if not (owner or {}).get("registered"):
            self.form.hide()
            empty_state(self.listLay, "لسه مسجلتش ملكيتك",
                        "تسجيل الملكية من صفحة المالك هو اللي بيخليك توافق على أجهزة أصحابك وتوقّع بعبارة الملكية.",
                        "روح لصفحة المالك", lambda: self.on_goto and self.on_goto("owner"))
            return
        self.form.show()
        friends = friends or []
        card = QFrame()
        card.setObjectName("card")
        cl = QVBoxLayout(card)
        cl.setContentsMargins(16, 16, 16, 16)
        cl.setSpacing(8)
        t = QLabel("الموافقات (" + str(len(friends)) + ")")
        t.setObjectName("cardTitle")
        cl.addWidget(t)
        if not friends:
            e = QLabel("مفيش أجهزة متوافق عليها لسه")
            e.setObjectName("emptyTitle")
            cl.addWidget(e)
        for a in friends:
            r = QHBoxLayout()
            col = QVBoxLayout()
            col.setSpacing(2)
            nm = QLabel(str(a.get("name", "")) + "  ·  " + str(a.get("date", "")))
            nm.setObjectName("projName")
            col.addWidget(nm)
            dev = QLabel(str(a.get("device", ""))[:20] + "…")
            dev.setObjectName("cellMono")
            dev.setAlignment(Qt.AlignLeft | Qt.AlignVCenter)
            col.addWidget(dev)
            r.addLayout(col, 1)
            if a.get("revoked"):
                r.addWidget(Pill("ملغي", "err"))
            else:
                rb = QPushButton("إلغاء")
                rb.setObjectName("ghostBtn")
                dv = str(a.get("device", ""))
                rb.clicked.connect(lambda _=False, d=dv: self.on_revoke and self.on_revoke(d))
                r.addWidget(rb)
            cl.addLayout(r)
        self.listLay.insertWidget(0, card)

    def show_result(self, ok, msg, code=""):
        self.outMsg.setText(msg)
        self.outMsg.setObjectName("okText" if ok else "errText")
        self.outMsg.style().unpolish(self.outMsg)
        self.outMsg.style().polish(self.outMsg)
        if code:
            self.codeBox.setPlainText(code)
            self.codeBox.show()
        else:
            self.codeBox.hide()


class OwnerPage(QWidget):
    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)

        t = QLabel("المالك")
        t.setObjectName("pageTitle")
        s = QLabel("تسجيل وفتح ملكية البرنامج")
        s.setObjectName("pageSub")
        lay.addWidget(t)
        lay.addWidget(s)

        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        body = QWidget()
        bl = QVBoxLayout(body)
        bl.setContentsMargins(0, 0, 0, 0)
        bl.setSpacing(12)

        self.statusCard = QFrame()
        self.statusCard.setObjectName("card")
        sl = QHBoxLayout(self.statusCard)
        sl.setContentsMargins(20, 16, 20, 16)
        sl.setSpacing(14)
        self.statusIcon = QLabel()
        self.statusIcon.setFixedSize(44, 44)
        sl.addWidget(self.statusIcon)
        scol = QVBoxLayout()
        scol.setSpacing(2)
        self.statusLbl = QLabel("—")
        self.statusLbl.setObjectName("projName")
        self.statusSub = QLabel("حساب المالك بيحمي البرنامج كله")
        self.statusSub.setObjectName("projMeta")
        scol.addWidget(self.statusLbl)
        scol.addWidget(self.statusSub)
        sl.addLayout(scol, 1)
        self.statusPillHolder = QVBoxLayout()
        self.statusPillHolder.addStretch(1)
        sl.addLayout(self.statusPillHolder)
        bl.addWidget(self.statusCard)

        self.regCard = QFrame()
        self.regCard.setObjectName("card")
        rl = QVBoxLayout(self.regCard)
        rl.setContentsMargins(20, 16, 20, 16)
        rl.setSpacing(8)
        rTitle = QLabel("تسجيل الملكية (أول مرة)")
        rTitle.setObjectName("section")
        rl.addWidget(rTitle)
        rCap = QLabel("اختار اسم مستخدم وباسورد قوي — ١٢ حرف على الأقل")
        rCap.setObjectName("sectionSub")
        rl.addWidget(rCap)
        rl.addSpacing(6)
        rl.addWidget(self._cap("اسم المستخدم"))
        self.userIn = QLineEdit()
        self.userIn.setPlaceholderText("username")
        rl.addWidget(self.userIn)
        rl.addWidget(self._cap("الباسورد"))
        self.passIn = QLineEdit()
        self.passIn.setEchoMode(QLineEdit.Password)
        self.passIn.setPlaceholderText("password")
        rl.addWidget(self.passIn)
        rl.addSpacing(6)
        regBtn = QPushButton("سجّل الملكية")
        regBtn.setObjectName("primaryBtn")
        regBtn.clicked.connect(self._register)
        rl.addWidget(regBtn)
        self.phraseLbl = QLabel("")
        self.phraseLbl.setWordWrap(True)
        self.phraseLbl.setTextInteractionFlags(Qt.TextSelectableByMouse)
        self.phraseLbl.setObjectName("projMeta")
        rl.addWidget(self.phraseLbl)
        bl.addWidget(self.regCard)

        self.unCard = QFrame()
        self.unCard.setObjectName("card")
        ul = QVBoxLayout(self.unCard)
        ul.setContentsMargins(20, 16, 20, 16)
        ul.setSpacing(8)
        uTitle = QLabel("فتح الملكية")
        uTitle.setObjectName("section")
        ul.addWidget(uTitle)
        uCap = QLabel("اكتب الباسورد عشان تفتح صلاحيات المالك")
        uCap.setObjectName("sectionSub")
        ul.addWidget(uCap)
        ul.addSpacing(6)
        ul.addWidget(self._cap("الباسورد"))
        self.unPassIn = QLineEdit()
        self.unPassIn.setEchoMode(QLineEdit.Password)
        self.unPassIn.setPlaceholderText("password")
        self.unPassIn.returnPressed.connect(self._unlock)
        ul.addWidget(self.unPassIn)
        ul.addSpacing(6)
        unBtn = QPushButton("افتح")
        unBtn.setObjectName("primaryBtn")
        unBtn.clicked.connect(self._unlock)
        ul.addWidget(unBtn)
        self.unMsg = QLabel("")
        self.unMsg.setObjectName("projMeta")
        ul.addWidget(self.unMsg)
        bl.addWidget(self.unCard)
        bl.addStretch(1)

        self.scroll.setWidget(body)
        lay.addWidget(self.scroll, 1)

        self.on_register = None
        self.on_unlock = None

    def _register(self):
        if self.on_register:
            self.on_register(self.userIn.text().strip(), self.passIn.text())

    def _unlock(self):
        if self.on_unlock:
            self.on_unlock(self.unPassIn.text())

    def _cap(self, text):
        l = QLabel(text)
        l.setObjectName("chipLbl")
        return l

    def render(self, status):
        reg = bool(status.get("registered"))
        user = status.get("username", "")
        self.statusLbl.setText(("مسجّل باسم " + user) if reg else "الملكية لسه مش متسجّلة")
        self.statusIcon.setPixmap(logo_pixmap(44, THEMES.get(self._theme_name, THEMES["نهار Day"])) if hasattr(self, "_theme_name") else logo_pixmap(44, THEMES["نهار Day"]))
        while self.statusPillHolder.count():
            it = self.statusPillHolder.takeAt(0)
            if it.widget():
                w = it.widget()
                w.hide()
                w.setParent(None)
                w.deleteLater()
        self.statusPillHolder.addStretch(1)
        self.statusPillHolder.addWidget(Pill("مسجّل ✓" if reg else "غير مسجّل", "ok" if reg else "warn"))
        self.statusPillHolder.addStretch(1)
        self.regCard.setVisible(not reg)
        self.unCard.setVisible(reg)


class StatusPage(QWidget):
    """الحالة: every feature with its REAL state from the backend self-check
    (verified / failed / not tested). No fixed list: the report grows as
    features register their own checks."""

    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(14)
        head = QHBoxLayout()
        t = QLabel("الحالة")
        t.setObjectName("pageTitle")
        head.addWidget(t)
        head.addStretch(1)
        self.runBtn = QPushButton("اعمل فحص شامل دلوقتي")
        self.runBtn.setObjectName("primaryBtn")
        head.addWidget(self.runBtn)
        self.weekBtn = QPushButton("ملخص الأسبوع")
        self.weekBtn.setObjectName("ghostBtn")
        head.addWidget(self.weekBtn)
        self.flushBtn = QPushButton("نفّذ الطابور")
        self.flushBtn.setObjectName("ghostBtn")
        head.addWidget(self.flushBtn)
        lay.addLayout(head)
        self.summary = QLabel("بيقرأ آخر تقرير…")
        self.summary.setObjectName("projMeta")
        self.summary.setWordWrap(True)
        lay.addWidget(self.summary)
        self.scroll = QScrollArea()
        self.scroll.setWidgetResizable(True)
        self.scroll.setFrameShape(QFrame.NoFrame)
        body = QWidget()
        self.rows = QVBoxLayout(body)
        self.rows.setContentsMargins(0, 0, 0, 0)
        self.rows.setSpacing(8)
        self.scroll.setWidget(body)
        lay.addWidget(self.scroll, 1)
        self.on_run = None
        self.on_weekly = None
        self.weekBtn.clicked.connect(lambda: self.on_weekly and self.on_weekly())
        self.queueLbl = QLabel("")
        self.queueLbl.setObjectName("projMeta")
        self.queueLbl.setWordWrap(True)
        lay.insertWidget(1, self.queueLbl)
        self.on_flush = None
        self.flushBtn.clicked.connect(lambda: self.on_flush and self.on_flush())
        self.runBtn.clicked.connect(lambda: self.on_run and self.on_run())

    def render(self, rep, running=False):
        q = rep.get("queue") if isinstance(rep, dict) else None
        if isinstance(q, dict):
            counts = q.get("counts") or {}
            queued = counts.get("queued", 0) + counts.get("pending", 0)
            online = "متصل" if q.get("online") else "مفيش إنترنت"
            if queued:
                self.queueLbl.setText("طابور بدون إنترنت: %d طلب مستني، %s" % (queued, online))
            else:
                self.queueLbl.setText("الطابور فاضي (%s)" % online)
        else:
            self.queueLbl.setText("")
        self.runBtn.setEnabled(not running)
        if running:
            self.summary.setText("الفحص شغال… بيختبر كل ميزة فعلا، ممكن ياخد دقيقة.")
            return
        if not rep or not rep.get("items"):
            self.summary.setText("")
            while self.rows.count():
                it = self.rows.takeAt(0)
                w = it.widget()
                if w is not None:
                    w.hide()
                    w.deleteLater()
            # 213: ممنوع كارت جوه كارت — الصفحة نفسها جوه كارت القسم،
            # فالحالة الفاضية بلوك مسطح مش كارت تاني.
            empty_block(self.rows, "لسه مفيش فحص",
                        "الفحص الشامل بيختبر كل ميزة فعلاً على الجهاز ده، والنتيجة بتتكتب هنا سطر لكل ميزة.")
            return
        self.summary.setText(
            "آخر فحص: " + str(rep.get("generated_at", ""))[:19].replace("T", " ") +
            " | نسخة " + str(rep.get("version", "")) + " على " + str(rep.get("os", "")) +
            " — شغال: " + str(rep.get("pass", 0)) +
            "، فيه مشكلة: " + str(rep.get("fail", 0)) +
            "، مش متختبرش: " + str(rep.get("not_tested", 0)))
        while self.rows.count():
            it = self.rows.takeAt(0)
            w = it.widget()
            if w:
                w.hide()
                w.setParent(None)
                w.deleteLater()
        for it in rep.get("items"):
            row = QFrame()
            row.setObjectName("card")
            h = QHBoxLayout(row)
            h.setContentsMargins(14, 10, 14, 10)
            h.setSpacing(10)
            name = QLabel(str(it.get("name") or it.get("id") or ""))
            name.setObjectName("cellText")
            name.setWordWrap(True)
            h.addWidget(name, 2)
            detail = QLabel(str(it.get("detail") or ""))
            detail.setObjectName("projMeta")
            detail.setWordWrap(True)
            h.addWidget(detail, 3)
            status = str(it.get("status") or "not_tested")
            label = {"pass": "شغال", "fail": "فيه مشكلة"}.get(status, "مش متختبرش")
            kind = {"pass": "ok", "fail": "err"}.get(status, "warn")
            h.addWidget(Pill(label, kind))
            if it.get("verified_on_windows"):
                h.addWidget(Pill("متأكد على ويندوز", "ok"))
            self.rows.addWidget(row)
        self.rows.addStretch(1)


def auto_tooltips(root):
    """كل عنصر بيتعامل معاه المستخدم يقول هو بيعمل إيه، من نصه أو placeholder."""
    for wdg in root.findChildren(QWidget):
        if not isinstance(wdg, (QAbstractButton, QComboBox, QLineEdit, QTextEdit)):
            continue
        if (wdg.toolTip() or "").strip():
            continue
        label = ""
        if isinstance(wdg, QAbstractButton):
            label = (wdg.text() or "").strip()
        if not label and hasattr(wdg, "placeholderText"):
            label = (wdg.placeholderText() or "").strip()
        if not label and hasattr(wdg, "toPlainText"):
            label = (wdg.toPlainText() or "").strip()[:60]
        if not label and isinstance(wdg, QComboBox):
            label = (wdg.currentText() or "").strip()
        if not label and isinstance(wdg, QComboBox):
            label = "اختار من القايمة"
        if not label:
            label = (wdg.objectName() or "").strip()
        if label:
            wdg.setToolTip(label)



FEATURE_CARDS = (

        # (المعرّف، العنوان، المسار، طريقة النداء، حقل الإدخال، تلميح الحقل)
        # DUP/feat: العنوان الداخلي مايكررش عنوان الصفحة «دليل الميزات»
        ("M01", "الأدوات السريعة", "/api/features", "GET", "", ""),
        ("M02", "صندوق الأفكار", "/api/ideas", "POST", "idea", "اكتب الفكرة"),
        ("M03", "ترجمة أي رد", "/api/translate", "POST", "text", "النص اللي عايز تترجمه"),
        ("M04", "كشف الهلوسة في الردود", "/api/check/halluc", "POST", "text", "الرد اللي عايز تفحصه"),
        ("M05", "فحص المصادر واللينكات", "/api/sources/check", "POST", "text", "الرد اللي فيه لينكات"),
        ("M06", "التوثيق العربي جوه البرنامج", "/api/docs/ar", "GET", "", ""),
        ("M07", "صفحة النتيجة (scorecard)", "/api/scorecard", "GET", "project", "اسم المشروع"),
        ("M08", "الاختصارات", "/api/d/shortcuts", "GET", "", ""),
        ("M09", "الأصوات", "/api/d/sounds", "GET", "", ""),
        ("M10", "مؤشر السياق", "/api/context/meter", "GET", "project", "اسم المشروع"),
        ("M11", "تصدير PDF", "/api/export/pdf", "POST", "project", "اسم المشروع"),
        ("M12", "النسخة المحمولة", "/api/portable/export", "POST", "project", "اسم المشروع"),
        ("M13", "إعادة تشغيل الطلبات المسجلة", "/api/replay/list", "GET", "", ""),
        ("M14", "البنش (bench)", "/api/bench", "POST", "project", "اسم المشروع"),
        ("M16", "المراجعة الذاتية", "/api/selfreview/decide", "POST", "project", "اسم المشروع"),
        ("M17", "إعادة تسمية / نسخ / استيراد مشروع", "/api/project/rename", "POST", "old,new", "الاسم القديم,الجديد"),
        ("M18", "ميزانية المشروع (quota)", "/api/quota", "GET", "project", "اسم المشروع"),
        ("M19", "معاينة قبل الكتابة (run/dry)", "/api/run/dry", "POST", "prompt", "الطلب اللي عايز تشوفه قبل التنفيذ"),
    )


class FeaturePage(QWidget):
    """كل ميزة في النافذة الأصلية: مدخلاتها وزرها ونتيجتها من السيرفر."""

    CARDS = FEATURE_CARDS
    # النداء بيتم على خيط عامل والنتيجة بترجع بالإشارة دي، فمهما السيرفر اتأخر
    # النافذة مش بتتجمد (قبل كده النداء كان على خيط الواجهة بمهلة 120 ثانية).
    cardDone = Signal(str, object)

    def __init__(self):
        super().__init__()
        lay = QVBoxLayout(self)
        lay.setContentsMargins(32, 24, 32, 24)
        lay.setSpacing(12)
        t = QLabel("دليل الميزات")
        t.setObjectName("pageTitle")
        s = QLabel("19 أداة جوه البرنامج، كل واحدة بزرها ونتيجتها — من غير ما تفتح المتصفح")
        s.setObjectName("pageSub")
        # كل ميزة كانت موجودة في واجهة الويب وبس، بقت هنا في النافذة الأصلية بنفس
        # الاسم اللي المستخدم عارفه، وكل كارت فيه خانة الإدخال اللي الميزة محتاجاها
        # وزر واحد بينفّذ، والنتيجة أو سبب الفشل بيظهر تحت الكارت على طول من غير ما
        # حد يفتح حاجة تانية. ولو السيرفر رفض الطلب، الرسالة بتقول إيه اللي فشل
        # وسبب السيرفر والخطوة الجاية، ومفيش كارت بيدّعي النجاح من غير رد حقيقي.
        lay.addWidget(t)
        lay.addWidget(s)
        # حالة الميزة الأخيرة في سطر ثابت فوق القايمة: الكارت ممكن يكون بره الشاشة
        # بعد ما المستخدم يدوس، فلازم يلاقي ردّ ظاهر في نفس اللحظة.
        self.status = QLabel("")
        self.status.setObjectName("projMeta")
        self.status.setWordWrap(True)
        self.status.setMinimumWidth(1)
        self.status.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        lay.addWidget(self.status)

        box = QScrollArea()
        box.setWidgetResizable(True)
        box.setFrameShape(QFrame.NoFrame)
        inner = QWidget()
        self.col = QVBoxLayout(inner)
        self.col.setContentsMargins(0, 0, 0, 0)
        self.col.setSpacing(10)
        self.out = {}
        self.cardDone.connect(self._on_card_done)
        for cid, title, path, verb, field, hint in self.CARDS:
            self.col.addWidget(self._card(cid, title, path, verb, field, hint))
        self.col.addStretch(1)
        box.setWidget(inner)
        lay.addWidget(box, 1)

    def _card(self, cid, title, path, verb, field, hint):
        card = QFrame()
        card.setObjectName("card")
        cl = QVBoxLayout(card)
        cl.setContentsMargins(16, 12, 16, 12)
        cl.setSpacing(8)
        row = QHBoxLayout()
        row.setSpacing(8)
        name = QLabel(title)
        name.setObjectName("projName")
        row.addWidget(name)
        row.addStretch(1)
        box = QLineEdit()
        box.setPlaceholderText(hint or "اختياري")
        box.setMinimumWidth(140)
        box.setMaximumWidth(260)
        if field:
            row.addWidget(box)
        btn = QPushButton("نفّذ")
        btn.setObjectName("ghostBtn")
        btn.setToolTip(title + " — بينادي " + path)
        row.addWidget(btn)
        cl.addLayout(row)
        out = QLabel("")
        out.setObjectName("projMeta")
        out.setWordWrap(True)
        out.setMinimumWidth(1)
        out.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)
        cl.addWidget(out)
        self.out[cid] = out

        def run(_=False, cid=cid, path=path, verb=verb, field=field, out=out, title=title, box=box, hint=hint):
            raw = (box.text() or "").strip()
            # 19: مفيش طلب بيتشحن ناقص. الكارت بيقول الناقص قبل ما يبعت أي حاجة.
            if field == "old,new":
                parts = [x.strip() for x in raw.split(",")]
                if len(parts) < 2 or not parts[0] or not parts[1]:
                    msg = "محتاج اسمين: الاسم القديم والجديد بينهم فاصلة. مثال: demo,demo2. مفيش طلب اتبعت."
                    out.setText(msg)
                    self.status.setText(title + " — " + msg)
                    return
                if parts[0] == parts[1]:
                    msg = "الاسم القديم والجديد زي بعض (" + parts[0] + "). غيّر واحد منهم. مفيش طلب اتبعت."
                    out.setText(msg)
                    self.status.setText(title + " — " + msg)
                    return
                payload = {"old": parts[0], "new": parts[1]}
            elif field:
                if not raw:
                    msg = "محتاج " + (hint or field) + " الأول. مفيش طلب اتبعت."
                    out.setText(msg)
                    self.status.setText(title + " — " + msg)
                    return
                payload = {field: raw} if verb != "GET" else None
            else:
                payload = {} if verb != "GET" else None
            url = path + ("?project=" + urllib.parse.quote(raw) if verb == "GET" and field and raw else "")
            out.setText("جاري التنفيذ… " + path + " (مهلة 120 ثانية)")
            self.status.setText(title + " — جاري التنفيذ… " + path + " (مهلة 120 ثانية)")
            threading.Thread(target=self._call, args=(cid, url, payload),
                             name="zx-feature-" + cid, daemon=True).start()

        btn.clicked.connect(run)
        return card


    def _call(self, cid, url, payload):
        """بيتنفذ على خيط عامل، ومبيرجّعش أي widget."""
        self.cardDone.emit(cid, api(url, payload, timeout=120))

    def _on_card_done(self, cid, r):
        out = self.out.get(cid)
        if out is None:
            return
        titles = dict((c[0], (c[1], c[2])) for c in self.CARDS)
        title, path = titles.get(cid, (cid, ""))
        if r is None:
            msg = api_fail_text(path)
            out.setText(msg)
            self.status.setText(title + " — " + msg)
            return
        if isinstance(r, dict) and r.get("error"):
            msg = ("فشل: %s — السبب من السيرفر: %s — الخطوة الجاية: %s"
                   % (title, str(r.get("error"))[:200], next_step_for(LAST_ERROR.get("status"))))
            out.setText(msg)
            self.status.setText(msg)
            return
        txt = json.dumps(r, ensure_ascii=False)
        out.setText(txt[:600] + ("…" if len(txt) > 600 else ""))
        self.status.setText(title + " — تم الرد: " + txt[:200] + ("…" if len(txt) > 200 else ""))


class ArabicDialogs(QObject):
    """أزرار الديالوج الافتراضية عربي: Qt بيرسم OK/Cancel بالإنجليزي مهما كانت الواجهة.

    بدل ما نلف على كل QMessageBox وQInputDialog في الكود، بنمسك الحدث وقت ظهور أي
    ديالوج أو صندوق أزرار ونغيّر نص الأزرار القياسية بس. أي ديالوج جديد يتضاف بعد
    كده بياخد نفس المعاملة من غير سطر زيادة.
    """

    NAMES = {
        "Ok": "موافق", "Cancel": "إلغاء", "Yes": "أيوه", "No": "لأ",
        "Save": "حفظ", "SaveAll": "حفظ الكل", "Close": "إغلاق", "Apply": "تطبيق",
        "Reset": "إرجاع", "RestoreDefaults": "الافتراضي", "Discard": "تجاهل",
        "Help": "مساعدة", "Open": "فتح", "Retry": "جرّب تاني", "Ignore": "تجاهل",
        "Abort": "إلغاء الأمر", "YesToAll": "أيوه للكل", "NoToAll": "لأ للكل",
    }

    def __init__(self, parent=None):
        super().__init__(parent)
        S = QDialogButtonBox.StandardButton
        self.map = {}
        for name, ar in self.NAMES.items():
            v = getattr(S, name, None)
            if v is not None:
                self.map[getattr(v, "value", v)] = ar

    def localize(self, obj):
        """بيغيّر نص الأزرار القياسية بس، ويسيب أي زرار المتغير نصّه زي ما هو."""
        try:
            if isinstance(obj, QMessageBox):
                for b in obj.buttons():
                    sb = obj.standardButton(b)
                    t = self.map.get(getattr(sb, "value", sb))
                    if t:
                        b.setText(t)
            elif isinstance(obj, QDialogButtonBox):
                for b in obj.buttons():
                    sb = obj.standardButton(b)
                    t = self.map.get(getattr(sb, "value", sb))
                    if t:
                        b.setText(t)
        except Exception:
            pass  # ديالوج مقفول أو اتشال: مفيش حاجة نعملها

    def eventFilter(self, obj, ev):
        try:
            if ev.type() in (QEvent.Show, QEvent.Polish):
                self.localize(obj)
                if isinstance(obj, (QMessageBox, QDialogButtonBox)):
                    # الأزرار ممكن تتضاف بعد الظهور بلحظة: نعيد بعد دورة الأحداث
                    QTimer.singleShot(0, lambda o=obj: self.localize(o))
        except Exception:
            pass
        return False


class MainWindow(QMainWindow):
    # الرد بيوصل من خيط تاني، والإشارة دي بترجّعه لخيط الواجهة عشان الرسم يبقى آمن.
    # قبل كده send_msg كان بينادي /api/chat/send على خيط الواجهة نفسه، فالنافذة كلها كانت
    # بتتجمد طول ما الموديل شغال (لحد 300 ثانية) وأي كليك ما بيعملش حاجة.
    sendDone = Signal(object)
    chatDelta = Signal(str)
    # 166: انتظار المزود المجاني بيتبعت من خيط القراءة، فلازم يعدي بإشارة لخيط الواجهة
    chatWait = Signal(object)
    planDone = Signal(object)
    # فشل أي نداء بيترجع لخيط الواجهة بالإشارة دي، مش يتنفذ على خيط العامل.
    apiError = Signal(str)

    def __init__(self):
        super().__init__()
        self.setWindowTitle("زينوكس — Zaynox")
        self.setWindowIcon(QIcon(logo_pixmap(64, THEMES["نهار Day"])))
        self.setLayoutDirection(Qt.RightToLeft)
        self.resize(1100, 760)
        self.setMinimumSize(860, 560)  # Windows Snap needs a resizable frame with a sane floor
        # شاشة 1044×788 مع شريط المهام أصغر من 760 + شريط العنوان، فآخر الصفحة كان
        # بيقع تحت شريط المهام: صف «ابعت» وزرار «ولّد الخطة» بيتقطعوا. المقاس بقى
        # من المساحة المتاحة فعلاً، والحد الأدنى بيتقلّص معاها.
        try:
            scr = self.screen() or QApplication.primaryScreen()
            av = scr.availableGeometry() if scr is not None else None
        except Exception:
            av = None
        if av is not None and av.width() > 320 and av.height() > 320:
            self.resize(min(1100, av.width()), min(760, av.height()))
            self.setMinimumSize(min(860, av.width()), min(560, av.height()))
            self.move(av.x() + max(0, (av.width() - self.width()) // 2),
                      av.y() + max(0, (av.height() - self.height()) // 2))

        central = QWidget()
        self.setCentralWidget(central)
        lay = QHBoxLayout(central)
        lay.setContentsMargins(0, 0, 0, 0)
        lay.setSpacing(0)

        self.stack = QStackedWidget()
        self.sidebar = Sidebar(self.goto, self._theme_chosen)
        # غلاف واحد لكل زرار: أي دوسة لازم يبان لها رد على الشاشة في 5 ثواني،
        # مهما كان السبب (شبكة، مفتاح ناقص، سيرفر بطيء). مش إصلاح لكل زرار لوحده.
        QApplication.instance().installEventFilter(self)
        # 69: الربط بالإشارة نفسها مش بحدث الماوس بس. الضغطة البرمجية (click)
        # مابتبعثش MouseButtonPress، فكان فيه أزرار بترد ساعات وساعات لأ.
        for pg in getattr(self, "pages", {}).values():
            self._wire_page_buttons(pg)
        lay.addWidget(self.sidebar)
        lay.addWidget(self.stack, 1)

        self.home = HomePage()
        # 202: «ناقصك إيه» في الرئيسية بيفتح صفحة الموديلات (نفس الاقتراحات بتفاصيلها)
        self.home.sugGo.clicked.connect(lambda: self.goto("models"))
        self.chat = ChatPage()
        self.spec = SpecsPage()
        self.ops = OpsPage()
        self.owner = OwnerPage()
        self.plan = PlanPage()
        self.models = ModelsPage()
        self.gates = GatesPage()
        self.rules = RulesPage()
        self.mkt = MarketingPage()
        self.mktch = ChannelsPage()
        self.err = ErrorsPage()
        self.kit = KitPage()
        self.docs = DocsPage()
        self.score = ScorePage()
        self.res = ResultsPage()
        self.sett = SettingsPage()
        # حقول الإعدادات بتقصر بدل ما تدفع الصف بره الصفحة (زرار «احفظ» و«اعمل نسخة»
        # و«شيل» كانوا بيطلعوا بره الشاشة عند 900×620 لأن الصف أوسع من المتاح)
        for _le in self.sett.findChildren(QLineEdit):
            _le.setMinimumWidth(60)
            _le.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Fixed)
        self.status = StatusPage()
        self.guard = GuardPage()
        self.friends = FriendsPage()
        self.feat = FeaturePage()
        self.pages = {"home": self.home, "chat": self.chat, "spec": self.spec,
                      "plan": self.plan, "models": self.models,
                      "gates": self.gates, "rules": self.rules,
                      "mkt": self.mkt, "mktch": self.mktch, "kit": self.kit, "err": self.err, "res": self.res,
                      "ops": self.ops, "friends": self.friends,
                      "owner": self.owner, "status": self.status,
                      "sett": self.sett, "feat": self.feat,
                      "docs": self.docs, "score": self.score, "guard": self.guard}
        for key, pg in self.pages.items():
            if not pg.objectName():
                pg.setObjectName(key + "Page")
            # D22: عنوان الصفحة الفرعي كان بيتقص في «الفحوصات» و«النتائج والنسخ» على
            # بعض المقاسات. سطر مرن بيلتف أحسن من نص بيتقطع.
            try:
                for _l in pg.findChildren(QLabel):
                    if _l.objectName() == "pageSub" and not _l.wordWrap():
                        _l.setWordWrap(True)
                        _l.setMinimumWidth(1)
                    # نصوص الجداول والحالات الفاضية كانت بتفرض حد أدنى على عرض
                    # الصفحة: النص الطويل من غير لف بيمنع الكارت من إنه يضيق،
                    # فالصفحة تطلع أوسع من النافذة والزرار يقع بره الشاشة.
                    elif _l.objectName() in ("emptyTitle", "tableHead", "cellText", "section") and not _l.wordWrap():
                        _l.setWordWrap(True)
                        _l.setMinimumWidth(1)
                # كل زرار في الصفحة له اسم مقروء: قارئ الشاشة والأتمتة يشوفوه،
                # واللي مش عنده اسم صريح بياخد نصه الظاهر
                for _b in pg.findChildren(QAbstractButton):
                    if not _b.accessibleName().strip():
                        _t = " ".join(_b.text().replace("\u25b8", "").replace("\u25be", "").split())
                        if _t:
                            _b.setAccessibleName(_t)
                        elif _b.toolTip():
                            _b.setAccessibleName(_b.toolTip())
            except Exception:
                pass
        # التقسيمة الجديدة: 7 صفحات، كل واحدة جواها أقسام بعناوين. الصفحات القديمة
        # كلها موجودة جوه الأقسام بنفس الأسماء ونفس الوظايف، والـAPI زي ما هو.
        self.nav_pages = {}
        self.page_alias = {}
        for _key, _title, _sections in NAV_SECTIONS:
            if not _sections:
                self.nav_pages[_key] = self.pages.get(_key)
                self.page_alias[_key] = _key
                continue
            wrap = SectionPage(_title)
            wrap.setObjectName(_key + "Page")
            for _old, _st, _ss in _sections:
                _pg = self.pages.get(_old)
                if _pg is None:
                    continue
                wrap.add_section(_st, _ss, make_section(_pg, _st))
                self.page_alias[_old] = _key
            wrap.finish()
            dedupe_project_pickers(wrap)
            self.nav_pages[_key] = wrap
        for _key, _pg in self.nav_pages.items():
            if _pg is not None:
                self.stack.addWidget(_pg)
        # 66: النافذة كانت بتفتح على أول صفحة اتحطت في الـstack (من غير اسم)
        # بدل الرئيسية.
        self.current_key = "home"
        self.current_page = "home"
        self.stack.setCurrentWidget(self.nav_pages.get("home", self.home))
        # أي نداء للسيرفر بيفشل بيوصل هنا: رسالة السيرفر زي ما هي مش «جرّب تاني».
        # بنمررها بإشارة لأن api() بتتنادى من خيوط تانية، وQt بتمنع لمس
        # الودجتس من غير خيط الواجهة (كانت بتطبع «different thread» وتقفل).
        global API_ERROR_HANDLER
        self.apiError.connect(self.on_api_error)
        self.chatDelta.connect(self._on_chat_delta)
        self.chatWait.connect(self._on_chat_wait)
        # 170: نبضة على خيط الواجهة. لو اتأخرت أكتر من ثانية، يبقى فيه حاجة ماسكة الخيط،
        # والسطر بيقول كام بالظبط — بدل ما نقول «الواجهة متجمدة» من غير رقم.
        self._install_render_timing()
        self._ui_beat = time.monotonic()
        self._ui_beat_timer = QTimer(self)
        self._ui_beat_timer.timeout.connect(self._on_ui_beat)
        self._ui_beat_timer.start(400)
        API_ERROR_HANDLER = self.apiError.emit
        # أزرار الديالوج الافتراضية عربي (OK/Cancel) في كل ديالوج، من مكان واحد
        self._arDialogs = ArabicDialogs(self)
        app0 = QApplication.instance()
        if app0 is not None:
            app0.installEventFilter(self._arDialogs)
        # 25: عنوان الصفحة الفرعي كان بيتزغط جنب مربع المشروع لحد ما يتقطع
        # (بقى عرضه 25 بكسل في صفحة الشات). بنشيله من صف العنوان وبنحطه تحته
        # على سطر لوحده بعرض الصفحة، من مكان واحد لكل الصفحات.
        for pg in self.pages.values():
            auto_tooltips(pg)
            lbl = getattr(pg, "msg", None)
            if lbl is not None and hasattr(lbl, "setWordWrap"):
                lbl.setWordWrap(True)
                lbl.setMinimumWidth(1)
                lbl.setSizePolicy(QSizePolicy.Ignored, QSizePolicy.Minimum)

        self.subtitles = []
        for pg in self.pages.values():
            lay = pg.layout()
            for lbl in pg.findChildren(QLabel):
                if lbl.objectName() != "pageSub":
                    continue
                lbl.setWordWrap(True)
                lbl.setMinimumWidth(1)
                self.subtitles.append(lbl)
                head = None
                for h in pg.findChildren(QHBoxLayout):
                    if h.indexOf(lbl) >= 0:
                        head = h
                        break
                if head is None or lay is None:
                    continue
                pos = 1
                for i in range(lay.count()):
                    if lay.itemAt(i).layout() is head:
                        pos = i + 1
                        break
                head.removeWidget(lbl)
                lay.insertWidget(pos, lbl)
        self.sendDone.connect(self._on_send_done)  # the reply comes back on the UI thread
        self.planDone.connect(self._on_plan_done)
        self._sending = False
        self.plan.on_gen = self.gen_plan
        self.plan.on_spec = lambda: self.goto("spec")
        self.plan.on_project = self.pick_project
        self.models.on_add = self.account_add
        self.models.on_test = self.account_test
        self.models.on_discover = self.discover_free
        self.models.on_check_all = self.check_all_accounts
        self.models.on_delete = self.account_delete
        self.sett.onAccessMode = self.access_set_mode
        self.sett.onAccessPath = self.access_set_path
        self.models.on_toggle = self.account_toggle
        self.models.on_refresh = lambda: self.refresh(sync=True)
        self.models.on_rotate = self.provider_rotate

        self.current_project = None
        self.home.on_open = self.open_project
        self.home.on_create = self.create_project
        self.sett.on_simple = self.simple_mode
        self.sett.on_hook = self.webhook_save
        self.sett.on_backup = self.backup_drive
        self.sett.on_idle_switch = self.idle_switch
        self.ops.on_idle_save = self.idle_save
        self.ops.on_idle_propose = self.idle_propose
        self.ops.on_idle_do = self.idle_do
        self.chat.on_speak = self.chat_speak
        self.chat.on_branch = self.chat_branch
        self.plan.on_retry = self.plan_retry
        self.home.on_import = self.home_import
        self.home.on_clone = self.home_clone
        self.home.on_compare = self.home_compare
        self.home.on_ideas = self.home_ideas
        self.chat.on_send = self.send_msg
        self.chat.on_rate = self.send_feedback
        self.ops.on_review = self.project_review
        self.ops.on_search = self.project_search
        self.ops.on_pkg = self.export_package
        self.ops.on_ghsave = self.github_save_token
        self.ops.on_ghimport = self.github_import
        self.ops.on_ghexport = self.github_export
        self.ops.on_ab = self.run_ab
        self.ops.on_prio = self.set_priority
        self.ops.on_skimport = self.skills_import
        self.ops.on_sktoggle = self.skills_toggle
        self.ops.on_gwkey = self.save_gateway_key
        self.status.on_flush = self.flush_queue
        self.chat.on_export = self.chat_export
        self.chat.on_project = self.pick_project
        self.spec.on_generate = self.spec_generate
        self.spec.on_approve = self.spec_approve
        self.spec.on_plan = self.spec_plan
        self.spec.on_project = self.pick_project
        self.gates.on_project = self.pick_project
        self.gates.on_run = self.run_gates
        self.rules.on_project = self.pick_project
        self.rules.on_save = self.save_rules
        self.rules.on_export_rules = self.rules_export
        self.rules.on_import_rules = self.rules_import
        self.mkt.on_project = self.pick_project
        self.err.on_project = self.pick_project
        self.res.on_view = self.store_view
        self.res.on_pack = self.store_pack
        self.res.on_export = self.store_export
        self._status_report = None
        self.status.on_run = self.status_run
        self.status.on_weekly = self.weekly_report
        self.sett.on_save_upd = self.upd_save
        self.sett.on_save_every = self.upd_every
        self.sett.on_apply = self.upd_apply
        self.sett.on_save_settings = self.settings_save
        self.sett.on_rollback = self.upd_rollback
        self.sett.on_diag = self.diag_download
        self.sett.on_linux_install = self.linux_install
        self.ops.on_run = self.run_action
        self.ops.on_repair = self.run_repair
        self.guard.on_start = self.guard_start
        self.guard.on_stop = self.guard_stop
        self.ops.on_open_folder = self.open_project_folder
        self.ops.on_project = self.pick_project
        self.ops.on_file = self.run_file_view
        self.models.on_probe = self.models_probe
        self.friends.on_approve = self.friend_approve
        self.friends.on_revoke = self.friend_revoke
        self.gates_result = None
        self.gates_running = False
        self.owner.on_register = self.owner_register
        self.owner.on_unlock = self.owner_unlock

        # كل صفحة تعرف تودّي لصفحة تانية، عشان الحالة الفاضية يبقى فيها زرار حقيقي
        for pg in self.pages.values():
            try:
                pg.on_goto = self.goto
            except Exception:
                pass
        self.fit_page_edges()
        self.goto("home")
        # 173: سؤال سريع من أي صفحة. الاختصار ده شغال جوه البرنامج كله (ApplicationShortcut)
        # وبيرفع النافذة ويفتح المحادثة ويركّز على صندوق الكتابة.
        # z264: الاختصار العام من بره البرنامج (Ctrl+Alt+J) مبني في GlobalHotkey على
        # ويندوز بـRegisterHotKey، وحالته الحقيقية بتتعرض في الإعدادات (مش مخترعة).
        # 169: لوحة أوامر على Ctrl+K من أي صفحة
        self.palSc = QShortcut(QKeySequence("Ctrl+K"), self)
        self.palSc.activated.connect(self.open_palette)
        self.quickSc = QShortcut(QKeySequence("Ctrl+J"), self)
        self.quickSc.setContext(Qt.ApplicationShortcut)
        self.quickSc.activated.connect(self.quick_ask)
        # 173: نفس الفعل من بره البرنامج (وانت في أي برنامج تاني) — الاختصار العام.
        self.hotkey = GlobalHotkey()
        # z265: المصدر بيتسجل في اللوج، فتست ويندوز يقدر يتأكد إن النداء جه من
        # الاختصار العام فعلًا مش من أي طريق تاني.
        self.hotkey.pressed.connect(lambda: self.quick_ask("hotkey"))
        self.hotkey.start()
        # 184: نافذة مصغرة فوق كل النوافذ (Ctrl+Shift+M)
        self.mini = MiniWindow(self)
        self.miniSc = QShortcut(QKeySequence("Ctrl+Shift+M"), self)
        self.miniSc.setContext(Qt.ApplicationShortcut)
        self.miniSc.activated.connect(self.mini.toggle)
        self.timer = QTimer(self)
        self.timer.timeout.connect(self.refresh)
        self._last_winevent = 0.0
        self.backend_state = "starting"
        self._refresh_busy = False
        self._refresh_done.connect(self._on_refresh_data)
        self.sidebar.verLbl.setText("زينوكس")
        self.home.render([], False, "", note="بيجهز كل حاجة…")
        self.starter = BackendStarter()
        self.starter.done.connect(self._backend_ready)

    _refresh_done = Signal(object)

    def start_backend_async(self, bp):
        self._backend_path = bp
        self.starter.start(bp, PORT)

    def _backend_ready(self, res):
        global PORT, BASE
        if res.get("ok"):
            PORT, BASE = res["port"], "http://127.0.0.1:" + res["port"]
            self.backend_state = "online"
            note = ""  # 213: مفيش كلام عن المحرك على الشاشة
            self.home.render([], True, "", note=note)
            logline("backend ready: " + str(res))
            set_boot_phase(False)
            self.timer.start(4000)
            self.refresh()
            # z276: إشعارات الإقلاع (نسخة قديمة ماسكة البورت) تبان للمستخدم في
            # مكانها الثابت، مش تتكتب في اللوج بس.
            try:
                for msg in take_startup_notices():
                    self.chat.show_error(msg, "info")
                    self.home.render([], True, "", note=msg)
            except Exception as e:
                logline("could not show the startup notices: " + str(e))
            # اللي اتأجل وقت الإقلاع بيتنفذ دلوقتي (مقاس النافذة المحفوظ)
            if getattr(self, "_geomPending", False):
                self._geomPending = False
                try:
                    self._restore_geom()
                except Exception:
                    pass
        else:
            self.backend_state = "offline"
            self.sidebar.verLbl.setText("زينوكس")  # 213: مفيش كلام عن المحرك على الشاشة
            # التفاصيل (نص النظام ومسار السجل) في اللوج، والمستخدم بياخد جملة واحدة
            logline("backend failed: " + str(res))
            set_boot_phase(False)
            self.home.render([], False, "", note=engine_fail_text(res))
            QTimer.singleShot(10000, self._retry_backend)

    def _retry_backend(self):
        if self.backend_state != "online":
            self.starter.start(self._backend_path, PORT)

    def on_api_error(self, text):
        """فشل نداء: السبب الحقيقي يظهر في سطر الأخطاء تحت الشات وفي صفحة الحالة."""
        self.last_api_error = text
        # 65: الشات بيعرض خطأ النداء اللي المستخدم عمله هو بس. فشل تحديث خلفي
        # لصفحة تانية مايقعدش في صندوق أخطاء الشات.
        pg = self.pages.get(getattr(self, "current_key", ""))
        lbl = getattr(pg, "msg", None) if pg is not None else None
        if lbl is not None and hasattr(lbl, "setText"):
            try:
                lbl.setText(text)
            except Exception:
                pass

    def reset_view_state(self, reason=""):
        """حالة العرض المتروكة بترجع لأصلها عند تغيير المشروع أو فتح صفحة.

        152: نص بحث متروك في الشات كان بيفلتر كل الرسايل فيبقى الشات فاضي
        (Q141/Q144)، ونص بحث متروك في المزودين كان بيخلي القايمة صفر صفوف
        (Q185)، ومراجع فقاعات قديمة كانت تفضل في الـlayout (DUP/chat).
        مسار واحد للتنضيف بدل تصليح كل عرض لوحده.
        """
        try:
            ch = getattr(self, "chat", None)
            if ch is not None:
                box = getattr(ch, "searchIn", None)
                if box is not None and box.text():
                    box.blockSignals(True)
                    box.clear()
                    box.blockSignals(False)
                ch._noProv = None
                ch._streamLab = None
                ch.render(getattr(ch, "_all_msgs", []) or [], self.backend_state == "online")
        except Exception:
            pass
        try:
            md = getattr(self, "models", None)
            if md is not None:
                md._searchText = ""
                sbox = getattr(md, "_searchBox", None)
                if sbox is not None and sbox.text():
                    sbox.blockSignals(True)
                    sbox.clear()
                    sbox.blockSignals(False)
                cnt = getattr(md, "_searchCount", None)
                if cnt is not None:
                    cnt.setText("")
        except Exception:
            pass

    def _fix_focus_order(self, wrap=None):
        """221: المحتوى قبل الشريط الجانبي، وأي سكرول خارج سلسلة التركيز."""
        try:
            for sc in self.findChildren(QScrollArea):
                if sc.focusPolicy() != Qt.NoFocus:
                    sc.setFocusPolicy(Qt.NoFocus)
        except Exception:
            pass
        try:
            root = wrap if wrap is not None else self.stack.currentWidget()
            if root is None:
                return

            def chain_of(w):
                out = []
                for c in w.findChildren(QWidget):
                    try:
                        if ((int(c.focusPolicy()) & int(Qt.TabFocus)) and c.isEnabled()
                                and c.window() is self):
                            out.append(c)
                    except Exception:
                        pass
                return out

            seq = chain_of(root) + chain_of(self.sidebar)
            for a, b in zip(seq, seq[1:]):
                QWidget.setTabOrder(a, b)
        except Exception:
            pass

    def goto(self, key):
        # لوحة «ضيف حساب» طبقة فوق المحتوى: أي تنقل بيقفلها، وإلا تغطي الصفحة
        try:
            self.models._close_add()
        except Exception:
            pass
        pgx = self.pages.get(key)
        if pgx is not None:
            self._wire_page_buttons(pgx)
        # سطر «جاري التنفيذ» مايفضلش معلّق على صفحة سبتها
        old = getattr(self, "_zxStatusCur", None)
        if old is not None:
            try:
                old.setText("")
                old.hide()
            except Exception:
                pass
            self._zxStatusCur = None
        # 152: أول ما الصفحة تتفتح، حالة العرض المتروكة بتترجع لأصلها
        _prev = getattr(self, "current_key", None)
        if _prev != key and key in ("chat", "models"):
            try:
                self.reset_view_state("open:" + key)
            except Exception:
                pass
        self.current_key = key
        target = self.page_alias.get(key, key)
        self.current_page = target
        self.sidebar.set_active(target)
        pg = self.pages.get(key)
        if pg is not None:
            auto_tooltips(pg)  # الصفحات اللي عناصرها بتتبني وقت العرض
        wrap = self.nav_pages.get(target) or self.nav_pages.get("home") or self.home
        self.stack.setCurrentWidget(wrap)
        # 221: ترتيب Tab = المحتوى الأول وبعده الشريط الجانبي، ومفيش وقفة على
        # سكرول من غير أي إشارة بصرية. الترتيب الافتراضي كان بيبدأ بالشريط
        # الجانبي لأنها بتتبني قبل الصفحات، وكل QScrollArea كانت بتاخد وقفة.
        self._fix_focus_order(wrap)
        # 202 (بند 55): انتقال خفيف بدل القفزة الجافة، وبيتقفل مع «تقليل الحركة»
        self._motion_anim = fade_in(wrap)
        # الارتفاعات بتتحسب تاني عند كل تنقل: القسم اللي كان فاضي وقت الرندر
        # بيكبر لما بياناته توصل، فبيبقى ارتفاعه القديم ويتراكب
        try:
            _fit_sections(self)
        except Exception:
            pass
        sc = getattr(wrap, "scroll", None)
        try:
            if key == target and sc is not None:
                sc.verticalScrollBar().setValue(0)
        except Exception:
            pass
        # الصفحة القديمة بقت قسم جوه صفحة: بننزل عليه عشان مايتوهش
        try:
            if pg is not None and sc is not None and getattr(wrap, "sections", None):
                for _t, _w in wrap.sections.items():
                    if _w is pg:
                        # صفحة كاملة جواها سكرول خاص بيها (زي الإعدادات): بنحط أولها
                        # على أول الشاشة، مش ensureWidgetVisible اللي بيقص أول كارت
                        _own = _w.findChildren(QScrollArea)
                        if _own:
                            for _sa in _own:
                                _sa.verticalScrollBar().setValue(0)
                            sc.verticalScrollBar().setValue(
                                _w.mapTo(sc.widget(), QPoint(0, 0)).y())
                        else:
                            sc.ensureWidgetVisible(_w, 0, 12)
                        break
        except Exception:
            pass
        # الرئيسية بتفتح من أولها: أي نزول تلقائي على قسم بيسيب شرائح الحالة
        # وزرار «مشروع جديد» مقطوعين فوق عند 900×620
        try:
            if target == "home" and sc is not None:
                sc.verticalScrollBar().setValue(0)
        except Exception:
            pass

    def quick_ask(self, source="ui"):
        """173: Ctrl+J من أي صفحة — رفع النافذة وفتح المحادثة على صندوق الكتابة.

        z265: source بيقول النداء جه منين (hotkey = الاختصار العام من بره البرنامج،
        ui = الاختصار الداخلي أو غيره)، وبيتسجل في اللوج عشان التست يتأكد من المصدر.
        """
        logline("173: quick ask from " + str(source))
        self.showNormal()
        self.raise_()
        self.activateWindow()
        self.goto("chat")
        box = getattr(self.chat, "input", None) or getattr(self.chat, "inp", None)
        if box is not None:
            box.setFocus()
        # 173: the same trigger the page polls, so every way of asking for the box
        # (this hotkey, the tray, a local tool) goes through one path.
        api("/api/quickask/open", {})

    def quick_ask_from_mini(self, text):
        """184: السؤال من النافذة المصغرة بيمشي على نفس مسار السؤال السريع بتاع الصفحة."""
        r = api("/api/quick-ask", {"text": text}, timeout=120)
        if r and not r.get("error"):
            self.mini.show_last((r.get("answer") or "").strip() or "مفيش رد")
        else:
            self.mini.show_last("فشل: " + str((r or {}).get("error") or "مفيش رد من المحرك")[:200])

    # ---- غلاف الزرار: ردّ ظاهر في 5 ثواني لأي زرار ---------------------
    def eventFilter(self, obj, ev):
        try:
            if ev.type() == QEvent.MouseButtonPress and isinstance(obj, QAbstractButton):
                self._watch_button(obj)
        except Exception:
            pass
        return super().eventFilter(obj, ev)

    def _page_text(self, pg, skip=None):
        return " | ".join(l.text() for l in pg.findChildren(QLabel)
                          if l.text().strip() and l is not skip)

    def _wire_page_buttons(self, pg):
        """أي زرار في الصفحة، حتى اللي بيتبني وقت العرض، بيتربط بالإشارة مرة واحدة."""
        for btn in pg.findChildren(QAbstractButton):
            if getattr(btn, "_zxWired", False):
                continue
            btn._zxWired = True
            try:
                btn.clicked.connect(lambda _=False, b=btn: self._watch_button(b))
            except Exception:
                pass

    def _status_near(self, btn, pg):
        """سطر الحالة جنب الزرار اللي اتداس عليه، من غير ما يغيّر تصميم الصفحة.

        السطر عنصر عايم جوه الصفحة نفسه (مش جوه أي layout)، فمابيزوّدش ارتفاع
        الصفوف ولا بيزحزح أي زرار.
        """
        lab = getattr(pg, "_zxFloat", None)
        if lab is None:
            lab = QLabel(pg)
            lab.setObjectName("projMeta")
            lab.setWordWrap(False)
            lab.hide()
            pg._zxFloat = lab
        return lab

    def _place_status(self, lab, btn, pg):
        try:
            lab.adjustSize()
            pt = btn.mapTo(pg, btn.rect().bottomLeft())
            x = max(4, min(pt.x(), pg.width() - lab.width() - 4))
            y = min(pt.y() + 3, max(0, pg.height() - lab.height() - 4))
            lab.move(x, y)
            lab.show()
            lab.raise_()
        except Exception:
            pass

    def _watch_button(self, btn):
        pg = self.stack.currentWidget()
        if pg is None:
            return
        # أي دوسة ممكن تفتح لوحة أو تضيف صفوف جوه القسم: الارتفاعات بتتحسب تاني
        # بعدها، وإلا القسم يفضل على ارتفاعه القديم والزرار الجديد يتقص ومش بيوصل
        for _d in (120, 420):
            QTimer.singleShot(_d, lambda: _fit_sections(self))
        if btn.property("zxSelfStatus"):
            return  # الزرار بيكتب نتيجته بنفسه
        name = (btn.text() or "").strip() or btn.objectName() or "زرار"
        lab = self._status_near(btn, pg)
        btn._zxStatus = lab
        pg._zxStatusCur = lab
        self._place_status(lab, btn, pg)
        before = self._page_text(pg, skip=lab)
        # الرد الفوري: السطر بيظهر في نفس لحظة الدوس، مش عند الـ5 ثواني.
        # بعد كده لو مفيش أي تغيير في الصفحة، الرسالة بتتدرّج عند 5 و15.
        lab.setText("جاري التنفيذ…")
        self._place_status(lab, btn, pg)
        # الرسم اللي بيحصل بعد الدوس مايغطّيش السطر
        QTimer.singleShot(80, lambda: lab.isVisible() and lab.raise_())
        QTimer.singleShot(5000, lambda: self._slow_button(pg, name, before, 5))
        QTimer.singleShot(15000, lambda: self._slow_button(pg, name, before, 15))

    def _slow_button(self, pg, name, before, secs):
        try:
            if self.stack.currentWidget() is not pg:
                return
            lab = getattr(pg, "_zxStatusCur", None) or self.action_status(pg)
            if self._page_text(pg, skip=lab) != before:
                # العملية خلصت أو الحالة اتغيّرت: «جاري التنفيذ» بيتشال فورًا
                lab.setText("")
                lab.hide()
                return
            if secs <= 5:
                msg = "لسه مستني رد…"
            else:
                msg = "لسه بينفذ…"
            lab.setText(msg)
        except Exception:
            pass

    def _clear_button_status(self):
        """الزرار خلّص ونتيجته اتكتبت: سطر «جاري التنفيذ» بيتشال فورًا.

        من غير كده كان بيقعد جنب النتيجة 5 ثواني، والصفحة بتقول حاجتين متضادتين.
        """
        pg = self.stack.currentWidget()
        lab = getattr(pg, "_zxStatusCur", None) if pg is not None else None
        if lab is not None:
            try:
                lab.setText("")
                lab.hide()
            except Exception:
                pass

    def action_status(self, pg):
        """سطر حالة ثابت أول الصفحة، بيتعمل أول مرة تحتاجه بس."""
        lab = getattr(pg, "_actionStatus", None)
        if lab is None:
            lab = QLabel("")
            lab.setObjectName("projMeta")
            lab.setWordWrap(True)
            lab.setMinimumWidth(1)
            lay = pg.layout()
            if lay is not None:
                lay.insertWidget(0, lab)
            pg._actionStatus = lab
        return lab

    def layout_debug(self):
        """تقرير قياسات السايدبار على الجهاز الحقيقي.

        بيتطبع ويتكتب في layout-debug.txt لما ZAYNOX_LAYOUT_DEBUG=1. الغرض إننا
        نعرف على ويندوز مين اللي بيقص بالظبط: الزرار ولا الحاوية ولا الخط ولا الـDPI،
        بدل ما نعيد نفس الحساب على جهاز تاني بخط تاني.
        """
        out = ["== ZAYNOX LAYOUT DEBUG =="]
        try:
            scr = self.screen() or QApplication.primaryScreen()
            dpr = self.devicePixelRatioF()
            out.append("window=%dx%d dpr=%.2f" % (self.width(), self.height(), dpr))
            out.append("screen=%s logical_dpi=%.1fx%.1f avail=%dx%d"
                       % (scr.name(), scr.logicalDotsPerInchX(), scr.logicalDotsPerInchY(),
                          scr.availableGeometry().width(), scr.availableGeometry().height()))
        except Exception as e:
            out.append("screen_error=%s" % e)
        sb = self.sidebar
        try:
            f = sb.nav["home"].font()
            out.append("nav_font family=%s px=%d pt=%.1f weight=%d"
                       % (f.family(), f.pixelSize(), f.pointSizeF(), f.weight()))
            hf = sb.groups["الإدارة"]["head"].font()
            out.append("head_font family=%s px=%d pt=%.1f weight=%d"
                       % (hf.family(), hf.pixelSize(), hf.pointSizeF(), hf.weight()))
        except Exception as e:
            out.append("font_error=%s" % e)
        out.append("sidebar width=%d min=%d max=%d" % (sb.width(), sb.minimumWidth(), sb.maximumWidth()))
        try:
            out.append("nav_viewport=%d hscroll=%s"
                       % (sb.scroll.viewport().width(), sb.scroll.horizontalScrollBar().isVisible()))
        except Exception:
            pass
        rows = [(b.text(), b, "item") for b in sb.nav.values()]
        rows += [(g["head"].text(), g["head"], "head") for g in sb.groups.values()]
        for text, b, kind in rows:
            fm = b.fontMetrics()
            adv = fm.horizontalAdvance(text)
            out.append("nav kind=%s text=%r w=%d h=%d min=%d hint=%d adv=%d px=%d %s"
                       % (kind, text, b.width(), b.height(), b.minimumWidth(),
                          b.sizeHint().width(), adv, b.font().pixelSize(),
                          "CLIPPED" if b.width() < adv + 20 else "ok"))
        out.append("== END ==")
        txt = "\n".join(out)
        print(txt, flush=True)
        try:
            base = os.environ.get("COMPANYAPP_HOME") or tempfile.gettempdir()
            with open(os.path.join(base, "layout-debug.txt"), "w", encoding="utf-8") as fh:
                fh.write(txt + "\n")
        except Exception:
            pass
        return txt

    def _refit_nav(self):
        try:
            self.sidebar.sync_nav()
        except Exception:
            pass

    def showEvent(self, e):
        super().showEvent(e)
        # العرض ما يتقاسش صح غير بعد ما النافذة تظهر والخط يتطبق. على ويندوز
        # التطبيق بيتأخر لوقت الظهور، فأي حساب قبل كده كان بيطلع صغير ويقص العنوان.
        QTimer.singleShot(0, self._refit_nav)
        QTimer.singleShot(250, self._refit_nav)

    def resizeEvent(self, e):
        super().resizeEvent(e)
        self._refit_nav()

        if os.environ.get("ZAYNOX_LAYOUT_DEBUG") == "1":
            QTimer.singleShot(1200, self.layout_debug)
            QTimer.singleShot(3500, self.layout_debug)
            # ملف الصفوف بصيغة السكربت (اسم الصف + y + ok/CLIPPED) — سموك الناشر بيتنقل بيه.
            # بيتكتب كمان فورًا بعد التخطيط، عشان الملف يبقى موجود حتى لو المؤقت اتأخر.
            QTimer.singleShot(1400, self._dump_nav_rows)
            try:
                QApplication.processEvents()
                self._dump_nav_rows()
            except Exception as e:
                print("[nav-rows] early dump failed", e)

    def _dump_nav_rows(self):
        """كل الصفوف بتتفتح قبل الـdump عشان كل زرار يبقى ليه y حقيقي يتضغط عليه."""
        try:
            for gtitle, _keys in NAV_GROUPS:
                self.sidebar.toggle_group(gtitle, force=True)
            QApplication.processEvents()
        except Exception as e:
            print("[nav-rows] expand failed", e)
        self.sidebar.dump_nav_rows()

    def _theme_chosen(self, name):
        """z234: اختيار المستخدم للثيم بيتحفظ، مش يضيع عند القفل."""
        self.apply_theme(name, save=True)

    def apply_theme(self, name, save=False):
        if name not in THEMES:
            name = list(THEMES.keys())[0]
        self.sidebar.themeBox.blockSignals(True)
        self.sidebar.themeBox.setCurrentText(name)
        self.sidebar.themeBox.blockSignals(False)
        self.setStyleSheet(qss(THEMES[name]))
        try:
            self.sidebar.sync_nav()
        except Exception:
            pass
        self.sidebar.logoLabel.setPixmap(logo_pixmap(40, THEMES[name]))
        self.fit_page_text()
        if save:
            api("/api/uiprefs", {"theme": name})

    def fit_page_edges(self):
        """شريط التمرير على حرف النافذة بدل ما يبقى جوه هامش 30 بكسل.

        الحشو اللي كان على layout الصفحة بيتنقل للمحتوى: العناصر التانية بتتلف
        في غلاف بحشو، والسكرول بيفضل على الحرف. بيتنفذ مرة واحدة.
        """
        if getattr(self, "_edges_done", False):
            return
        self._edges_done = True
        for pg in list(getattr(self, "nav_pages", {}).values()):
            lay = pg.layout()
            if lay is None:
                continue
            m = lay.contentsMargins()
            if m.left() < 8 or m.right() < 8:
                continue
            scroll = getattr(pg, "scroll", None)
            if not isinstance(scroll, QScrollArea):
                continue
            if not any(lay.itemAt(i).widget() is scroll for i in range(lay.count())):
                continue
            L, R = m.left(), m.right()
            lay.setContentsMargins(0, m.top(), 0, m.bottom())
            i = 0
            while i < lay.count():
                it = lay.itemAt(i)
                w = it.widget()
                if w is scroll:
                    i += 1
                    continue
                if w is not None:
                    holder = QWidget()
                    hl = QVBoxLayout(holder)
                    hl.setContentsMargins(L, 0, R, 0)
                    hl.setSpacing(0)
                    lay.takeAt(i)
                    hl.addWidget(w)
                    lay.insertWidget(i, holder)
                else:
                    l2 = it.layout()
                    if l2 is not None:
                        lm = l2.contentsMargins()
                        l2.setContentsMargins(lm.left() + L, lm.top(), lm.right() + R, lm.bottom())
                i += 1
            body = scroll.widget()
            if body is not None and body.layout() is not None:
                bm = body.layout().contentsMargins()
                body.layout().setContentsMargins(bm.left() + L, bm.top(), bm.right() + R, bm.bottom())

    def fit_page_text(self):
        """عنوان الصفحة ووصفها بيلفّوا بدل ما يتقصّوا ويتراكبوا على اللي تحتهم.

        كان الوصف الطويل بيترسم سطرين جوه ارتفاع سطر واحد، فبيدخل في وش أول زرار
        في الصفحة. الكلام هنا واحد لكل الصفحات، مش ترقيع صفحة صفحة.
        """
        for lbl in self.findChildren(QLabel):
            if lbl.objectName() in ("pageTitle", "pageSub"):
                # العنوان والوصف على حرف المحتوى نفسه، مش في النص
                lbl.setAlignment(Qt.AlignRight | Qt.AlignVCenter)
                lbl.setWordWrap(True)
                lbl.setMinimumWidth(1)
                lbl.setSizePolicy(QSizePolicy.Preferred, QSizePolicy.Minimum)

    def access_set_mode(self, mode):
        """81: تغيير وضع الوصول. «الجهاز كله» بيسأل الأول، والسيرفر بيرفض من غير تأكيد."""
        r = api("/api/access/mode", {"mode": mode})
        if r is None and (LAST_ERROR or {}).get("status") == 409:
            why = (LAST_ERROR or {}).get("text") or "الجهاز كله بيفتح ملفات بره فولدرات المشروع."
            ok = QMessageBox.question(self, "فتح الجهاز كله",
                                      why + "\n\nمتأكد إنك عايز تفتح كل ملفات الجهاز للبرنامج؟",
                                      QMessageBox.Yes | QMessageBox.No, QMessageBox.No)
            if ok == QMessageBox.Yes:
                r = api("/api/access/mode", {"mode": mode, "confirm_whole_machine": True})
        if r is None:
            self.sett.accMsg.setText("مقدرتش أغيّر الوضع: " + api_fail_text("/api/access/mode"))
        else:
            self.sett.accMsg.setText("الوضع اتغيّر.")
        self.sett.render_access(api("/api/access") or {})
        self.sett.render_simple(api("/api/simple-mode") or {})
        # A96: عنوان الشبكة الحقيقي وقت التحميل، مش مخزّن من قبل
        try:
            self.sett.render_lan(api("/api/d/lan") or {})
        except Exception:
            pass
        self.sett.render_hook(api("/api/webhook/done") or {})

    def access_set_path(self, action, path):
        """81: ضيف/شيل فولدر في الوضع المخصص."""
        if not path:
            self.sett.accMsg.setText("اكتب مسار فولدر الأول.")
            return
        r = api("/api/access/paths", {"action": action, "path": path})
        if r is None:
            self.sett.accMsg.setText("مقدرتش أعدّل القايمة: " + api_fail_text("/api/access/paths"))
        else:
            self.sett.accMsg.setText("القايمة اتعدّلت.")
        self.sett.render_access(api("/api/access") or {})

    def _remember_project(self, name):
        """198: آخر مشروع — البرنامج بيفتح عليه تاني."""
        if name:
            api("/api/lastproject", {"project": name})

    def _restore_geom(self):
        """194: حجم ومكان النافذة من uiprefs، وأي مقاس بره الشاشة بيترجع للافتراضي."""
        p = api("/api/uiprefs") or {}
        if not p:
            # المحرك لسه بيقوم: بنأجل المقاس لحد ما يجهز بدل ما نعرض خطأ أول فتحة
            self._geomPending = True
            return
        # z234: الثيم المحفوظ بيتطبق أول ما النافذة تظهر
        _th = p.get("theme")
        if isinstance(_th, str) and _th in THEMES:
            try:
                self.apply_theme(_th)
            except Exception:
                pass
        win = p.get("window") if isinstance(p.get("window"), dict) else p
        try:
            w, h = int(win.get("w") or win.get("win_w") or 0), int(win.get("h") or win.get("win_h") or 0)
            x, y = int(win.get("x") or win.get("win_x") or 0), int(win.get("y") or win.get("win_y") or 0)
        except Exception:
            return
        if w < 860 or h < 560:
            return
        scr = self.screen() or QApplication.primaryScreen()
        av = scr.availableGeometry() if scr is not None else None
        if av is not None:
            w, h = min(w, av.width()), min(h, av.height())
            x = min(max(x, av.x()), av.x() + max(0, av.width() - w))
            y = min(max(y, av.y()), av.y() + max(0, av.height() - h))
        self.resize(w, h)
        self.move(x, y)

    def _save_geom(self):
        g = self.geometry()
        api("/api/uiprefs", {"win_w": int(g.width()), "win_h": int(g.height()),
                             "win_x": int(g.x()), "win_y": int(g.y())})

    def showEvent(self, e):
        # 194: أول عرض بياخد المقاس المحفوظ (لو موجود)
        if not getattr(self, "_geomRestored", False):
            self._geomRestored = True
            try:
                self._restore_geom()
            except Exception:
                pass
        super().showEvent(e)

    def closeEvent(self, e):
        # 194: المقاس بيتحفظ عند القفل، والبرنامج بيقراه تاني أول ما يفتح
        try:
            self._save_geom()
        except Exception:
            pass
        super().closeEvent(e)

    def open_project(self, name):
        self.current_project = name
        self._remember_project(name)
        try:
            self.reset_view_state("open_project")
        except Exception:
            pass
        self.goto("chat")
        self.refresh()

    def palette_items(self):
        """169: كل عنصر هنا بيعمل حاجة فعلًا — تنقل لصفحة أو يفتح اللي بيتعمل."""
        items = []
        for key, label in NAV_FLAT:
            items.append((label, (lambda k=key: self.goto(k))))
        # الصفحات اللي جوه الأقسام (الموديلات، الخطة، المواصفات…) — قسم/صفحة
        for _k, _title, _secs in NAV_SECTIONS:
            for _sk, _sl, _sd in _secs:
                if _sk in getattr(self, "pages", {}):
                    items.append(("%s — %s" % (_title, _sl), (lambda k=_sk: self.goto(k))))
        items += [
            ("مشروع جديد", self.create_project),
            ("استورد فولدر كمشروع", self.home_import),
            ("قارن مشروعين", self.home_compare),
            ("اقترح أفكار مشاريع", self.home_ideas),
            ("وضع الوصول", lambda: self.goto("sett")),
            ("افحص الموديلات", lambda: self.goto("models")),
            ("أصلح مشروع موجود", self.run_repair),
            ("قوالب جاهزة (بوت، حجز، فواتير)", self.templates_dialog),
            ("الحارس — راقب المشروع وصلّحه لو بقى أحمر", lambda: self.goto("guard")),
        ]
        return items

    def open_palette(self):
        """169: لوحة أوامر — بحث في الصفحات والأوامر، والاختصارات من /api/d/shortcuts."""
        dlg = QDialog(self)
        dlg.setWindowTitle("أوامر سريعة")
        lay = QVBoxLayout(dlg)
        lay.setContentsMargins(16, 14, 16, 14)
        lay.setSpacing(8)
        search = QLineEdit()
        search.setPlaceholderText("اكتب اسم صفحة أو أمر…")
        lay.addWidget(search)
        lst = QListWidget()
        lst.setMinimumHeight(240)
        lay.addWidget(lst)
        items = self.palette_items()

        def fill(q=""):
            lst.clear()
            q = (q or "").strip().lower()
            for label, fn in items:
                if q and q not in label.lower():
                    continue
                it = QListWidgetItem(label)
                it.setData(Qt.UserRole, items.index((label, fn)))
                lst.addItem(it)
            if lst.count():
                lst.setCurrentRow(0)

        fill()
        search.textChanged.connect(fill)
        # الاختصارات المعرّفة من السيرفر، مع أي تعارض بيقول عليه
        sc = api("/api/d/shortcuts") or {}
        rows = sc.get("shortcuts") or []
        if rows:
            hint = " · ".join("%s: %s" % (r.get("keys"), r.get("desc")) for r in rows[:7])
            conf = sc.get("conflicts") or []
            if conf:
                hint += "  |  تعارض: " + "؛ ".join(conf)
            hl = QLabel(hint)
            hl.setObjectName("projMeta")
            hl.setWordWrap(True)
            hl.setMinimumWidth(1)
            lay.addWidget(hl)

        def run(idx=None):
            row = lst.currentRow() if idx is None else idx
            if row < 0 or row >= lst.count():
                return
            label = lst.item(row).text()
            fn = dict(items).get(label)
            dlg.accept()
            if callable(fn):
                fn()

        lst.itemActivated.connect(lambda it: run(lst.row(it)))
        search.returnPressed.connect(lambda: run())
        dlg.resize(520, 420)
        search.setFocus()
        dlg.exec()

    def webhook_save(self, url):
        """196: حفظ رابط الإشعار، والنتيجة من السيرفر."""
        r = api("/api/webhook/done", {"url": (url or "").strip()})
        if isinstance(r, dict) and r.get("ok"):
            self.sett.render_hook(r)
        else:
            self.sett.hookNote.setText("آخر محاولة اترفضت: " + ((LAST_ERROR or {}).get("text") or "") +
                                       " — الرابط المحفوظ زي ما هو.")
            # الخانة ترجع للقيمة المحفوظة فعلًا، عشان ماتبانش كأنها اتحفظت
            self.sett.render_hook(api("/api/webhook/done") or {})

    def backup_drive(self, path):
        """186: نسخة كاملة على مسار الفلاشة اللي المستخدم كتبه."""
        path = (path or "").strip()
        if not path:
            self.sett.driveNote.setText("اكتب مسار الفلاشة الأول")
            return
        self.sett.driveNote.setText("بيعمل النسخة…")
        r = api("/api/backup/drive", {"path": path})
        if isinstance(r, dict) and r.get("ok"):
            # الوصف من اللي حصل فعلًا: المسار اللي اتكتب، مش كلمة «فلاشة» على أي مسار
            self.sett.driveNote.setText("النسخة اتحفظت في: %s (%s ملف)" % (r.get("file") or path, r.get("files")))
        else:
            self.sett.driveNote.setText((LAST_ERROR or {}).get("text") or "النسخة مافيش نجحت")

    def idle_save(self, on, projects, minutes, budget):
        """149: حفظ إعدادات وقت الفراغ، والخانات بترجع للي السيرفر قاله فعلًا."""
        r = api("/api/idle/config", {"enabled": bool(on), "projects": list(projects or []),
                                     "idle_minutes": int(minutes), "daily_budget": int(budget)})
        ok = isinstance(r, dict) and r.get("ok")
        cur = api("/api/idle/config") or {}
        self.ops.render_idle(cur, api("/api/idle/batches") or {}, force=True)
        try:
            self.sett.render_idle_switch(bool((cur.get("config") or {}).get("enabled")))
        except Exception:
            pass
        if ok:
            self.ops.idleMsg.setText("اتحفظ.")
        else:
            self.ops.idleMsg.setText("مقدرتش أحفظ: " + ((LAST_ERROR or {}).get("text") or "السيرفر مارضاش") +
                                     ". الإعدادات اللي فوق هي المحفوظة زي ما هي.")

    def idle_propose(self):
        """149: طلب اقتراح واحد للمشروع الحالي، بيتخصم من ميزانية اليوم."""
        p = self.current_project
        if not p:
            self.ops.idleMsg.setText("اختار مشروع الأول من فوق.")
            return
        self.ops.idleMsg.setText("بيراجع المشروع… طلب موديل واحد بيتخصم من ميزانية اليوم")
        r = api("/api/idle/propose", {"project": p})
        if isinstance(r, dict) and r.get("ok"):
            self.ops.idleMsg.setText("الاقتراح جاهز. راجع الفرق تحت، ووافق على اللي توافق عليه بس.")
        else:
            self.ops.idleMsg.setText((LAST_ERROR or {}).get("text") or "مقدرتش أجيب اقتراح دلوقتي")
        self.ops.render_idle(api("/api/idle/config") or {}, api("/api/idle/batches") or {}, force=True)

    def idle_do(self, bid, act, paths):
        """149: موافقة على الملفات المحددة، رفض الدفعة، أو تراجع عن التطبيق."""
        ep = {"approve": "/api/idle/approve", "reject": "/api/idle/reject", "undo": "/api/idle/undo"}.get(act)
        if not ep:
            return
        body = {"id": bid}
        if act == "approve":
            body["paths"] = list(paths or [])
        r = api(ep, body)
        if isinstance(r, dict) and r.get("ok"):
            self.ops.idleMsg.setText({"approve": "اتطبّق على الملفات المحددة.",
                                      "reject": "الدفعة اترفضت، ومفيش أي ملف اتغيّر.",
                                      "undo": "رجعت عن التطبيق، والملفات رجعت زي ما كانت."}.get(act, "تمام"))
        else:
            self.ops.idleMsg.setText((LAST_ERROR or {}).get("text") or "ماحصلش")
        self.ops.render_idle(api("/api/idle/config") or {}, api("/api/idle/batches") or {}, force=True)

    def idle_switch(self, on):
        """149: مفتاح الإعدادات، وبيحافظ على المشاريع والميزانية المحفوظة."""
        cur = api("/api/idle/config") or {}
        cf = cur.get("config") or {}
        r = api("/api/idle/config", {"enabled": bool(on),
                                     "projects": cf.get("projects") or [],
                                     "idle_minutes": int(cf.get("idle_minutes") or 15),
                                     "daily_budget": int(cf.get("daily_budget") or 2)})
        cur2 = api("/api/idle/config") or {}
        self.ops.render_idle(cur2, api("/api/idle/batches") or {}, force=True)
        try:
            self.sett.render_idle_switch(bool((cur2.get("config") or {}).get("enabled")))
        except Exception:
            pass
        if isinstance(r, dict) and r.get("ok"):
            self.sett.idleSetNote.setText("اتحفظ. التفاصيل والموافقة على الدفعات في صفحة «التشغيل».")
        else:
            self.sett.idleSetNote.setText("مقدرتش أحفظ: " + ((LAST_ERROR or {}).get("text") or "السيرفر مارضاش") +
                                          "، والحالة زي ما هي.")

    def simple_mode(self, on):
        """150: تشغيل/قفل وضع الشرح المبسّط، والحالة بتتقرا من رد السيرفر."""
        r = api("/api/simple-mode", {"on": bool(on)})
        if isinstance(r, dict) and r.get("ok"):
            self.sett.render_simple(r)
        else:
            self.sett.render_simple({"on": not on, "note": (LAST_ERROR or {}).get("text") or "مقدرتش أحفظ الاختيار"})

    def chat_speak(self, text):
        """144: الرد بيتقرا بصوت الجهاز من /api/tts. لو الجهاز مفيهوش صوت، بنقول الحقيقة."""
        text = (text or "").strip()
        if not text:
            return
        try:
            _url = safe_url("http://127.0.0.1:" + str(PORT) + "/api/tts")
            req = urllib.request.Request(_url, data=json.dumps({"text": text}).encode("utf-8"),
                                         headers={"Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=30) as resp:
                ctype = (resp.headers.get("Content-Type") or "")
                body = resp.read()
        except Exception as e:
            self.chat.show_error("مقدرتش أجيب الصوت دلوقتي (%s)" % str(e)[:80])
            return
        if ctype.startswith("audio/") and body[:4] == b"RIFF" and len(body) > 44:
            if not HAVE_AUDIO or QMediaPlayer is None:
                self.chat.show_error("الصوت جاهز بس مشغل الصوت مش موجود في النسخة دي، فمش هقدر أشغله.")
                return
            path = os.path.join(tempfile.gettempdir(), "zaynox-tts.wav")
            try:
                with open(path, "wb") as f:
                    f.write(body)
            except Exception as e:
                self.chat.show_error("مقدرتش أكتب ملف الصوت (%s)" % str(e)[:60])
                return
            try:
                if getattr(self, "_player", None) is None:
                    self._audio_out = QAudioOutput(self)
                    self._player = QMediaPlayer(self)
                    self._player.setAudioOutput(self._audio_out)
                from PySide6.QtCore import QUrl
                self._player.setSource(QUrl.fromLocalFile(path))
                self._player.play()
            except Exception as e:
                self.chat.show_error("الصوت اتجاب بس التشغيل فشل (%s)" % str(e)[:60])
            return
        note = ""
        try:
            note = (json.loads(body.decode("utf-8")) or {}).get("note") or ""
        except Exception:
            note = ""
        self.chat.show_error(note or "مفيش صوت متسطّب على الجهاز ده، فمش هقدر أقرا الرد بصوت.")

    def chat_branch(self, mid):
        """141: مشروع جديد من المحادثة لحد الرسالة دي. الرقم جاي من /api/chat/history."""
        if not self.current_project:
            self.chat.show_error("اختار مشروع الأول")
            return
        if not mid:
            self.chat.show_error("الرسالة دي مش معاها رقم من السيرفر — حدّث الصفحة وجرب تاني")
            return
        name, ok = ask_text(self, "فرّع المحادثة", "اسم المشروع الجديد:")
        if not ok or not name.strip():
            return
        r = api("/api/chat/branch", {"from": self.current_project, "up_to": int(mid), "to": name.strip()})
        if isinstance(r, dict) and r.get("ok"):
            self._last_refresh_sig = None
            self.refresh(sync=True)
            self.chat.show_error(str(r.get("ok")), kind="info")
        else:
            self.chat.show_error((LAST_ERROR or {}).get("text") or "التفريع مافيش نجح")

    def plan_retry(self, num):
        """152: إعادة نقطة فاشلة بتوضيح من المالك — نفس مسار الويب."""
        if not self.current_project:
            return
        note, ok = QInputDialog.getText(self, "حاول تاني بتوضيح", "إيه اللي كان ناقص أو غلط؟")
        if not ok or not note.strip():
            return
        r = api("/api/plan/retry", {"project": self.current_project, "num": int(num or 0), "note": note.strip()})
        if isinstance(r, dict) and r.get("ok"):
            self.plan.msg.setText(str(r.get("ok")))
            self._last_refresh_sig = None
            self.refresh(sync=True)
        else:
            self.plan.msg.setText((LAST_ERROR or {}).get("text") or "الإعادة مافيش نجحت")

    def home_import(self):
        """158: استيراد فولدر موجود على الجهاز كمشروع. المسار والاسم من المستخدم."""
        path, ok = QInputDialog.getText(self, "استورد فولدر", "مسار الفولدر على الجهاز:")
        if not ok or not path.strip():
            return
        path = path.strip()
        _def = os.path.basename(path.rstrip("/")) or "مشروع-مستورد"
        name, ok2 = ask_text(self, "استورد فولدر", "اسم المشروع الجديد:", text=_def)
        if not ok2 or not name.strip():
            return
        name = name.strip()
        r = api("/api/projects/import-folder", {"project": name, "path": path})
        err = LAST_ERROR or {}
        if int(err.get("status") or 0) == 409:
            q = QMessageBox.question(self, "المشروع فيه ملفات",
                                     "المشروع " + name + " فيه ملفات بالفعل. أكتب فوق اللي موجود؟")
            if q != QMessageBox.Yes:
                return
            r = api("/api/projects/import-folder", {"project": name, "path": path, "overwrite": True})
            err = LAST_ERROR or {}
        if isinstance(r, dict) and r.get("ok"):
            _m = str(r.get("ok"))
            if r.get("skipped"):
                _m += " — اتخطى %s ملف (مفاتيح أو مجلدات بناء)" % r.get("skipped")
            self.home.msg.setText(_m)
            self._last_refresh_sig = None
            self.refresh(sync=True)
        else:
            _t = (err or {}).get("text") or ""
            self.home.msg.setText(_t or ("الاستيراد مافيش نجح. لو الفولدر بره فولدرات المشروع، "
                                         "اسمح له من «وضع الوصول» في الإعدادات وجرب تاني."))

    def home_clone(self, name):
        """181: نسخة كاملة من مشروع باسم تاني."""
        if not name:
            return
        new, ok = ask_text(self, "انسخ المشروع", "اسم النسخة:", text=name + "-نسخة")
        if not ok or not new.strip():
            return
        new = new.strip()
        r = api("/api/project/clone", {"from": name, "to": new})
        if isinstance(r, dict) and r.get("ok") is not False and not (LAST_ERROR or {}).get("status"):
            self.home.msg.setText("اتعملت نسخة: " + new)
            self._last_refresh_sig = None
            self.refresh(sync=True)
        else:
            _t = (LAST_ERROR or {}).get("text") or ""
            self.home.msg.setText(_t or "النسخ مافيش نجح — جرّب اسم تاني، ولو المشروع شغال وقّفه الأول")

    def home_compare(self):
        """156: مقارنة أرقام مشروعين من /api/runs/compare."""
        names = [p.get("name", "") for p in (getattr(self, "_projects_cache", None) or []) if p.get("name")]
        if len(names) < 2:
            self.home.msg.setText("محتاج مشروعين على الأقل علشان تقارن")
            return
        a, ok = QInputDialog.getItem(self, "قارن مشروعين", "المشروع الأول:", names, 0, False)
        if not ok:
            return
        b, ok2 = QInputDialog.getItem(self, "قارن مشروعين", "المشروع التاني:", names, min(1, len(names) - 1), False)
        if not ok2:
            return
        r = api("/api/runs/compare", {"project_a": a, "project_b": b}) or {}
        d = r.get("diff") or {}
        if not d:
            self.home.msg.setText((LAST_ERROR or {}).get("text") or "المقارنة مافيش نجحت")
            return
        sa, sb = d.get("a") or {}, d.get("b") or {}
        txt = (d.get("summary") or "") + "\n\n" + "\n".join([
            "%s: %s/%s مهمة، %s حدث، %s فشل" % (sa.get("label") or a, sa.get("accepted", 0), sa.get("total", 0), sa.get("events", 0), sa.get("failures", 0)),
            "%s: %s/%s مهمة، %s حدث، %s فشل" % (sb.get("label") or b, sb.get("accepted", 0), sb.get("total", 0), sb.get("events", 0), sb.get("failures", 0)),
            "الفرق في المهام المقبولة: %+d، وفي الأحداث: %+d" % (int(d.get("accepted_delta") or 0), int(d.get("event_delta") or 0)),
        ])
        if d.get("better"):
            txt += "\nالأفضل: " + str(d.get("better"))
        QMessageBox.information(self, "مقارنة المشروعين", txt)

    def home_ideas(self):
        """160: مولّد أفكار — مكالمة واحدة، مفيش حفظ تلقائي، والحفظ بضغطة على الفكرة."""
        dlg = QDialog(self)
        dlg.setWindowTitle("اقترح أفكار مشاريع")
        dl = QVBoxLayout(dlg)
        dl.setContentsMargins(18, 16, 18, 16)
        dl.setSpacing(8)
        hint = QLabel("اكتب موضوع أو سوق، والبرنامج بيطلب أفكار من الموديل المجاني مرة واحدة. مفيش حاجة بتتحفظ لوحدها.")
        hint.setObjectName("projMeta")
        hint.setWordWrap(True)
        hint.setMinimumWidth(1)
        dl.addWidget(hint)
        topic = QLineEdit()
        topic.setPlaceholderText("مثلاً: أدوات للمحاسبين في مصر")
        dl.addWidget(topic)
        go = QPushButton("اقترح أفكار")
        go.setObjectName("primaryBtn")
        dl.addWidget(go)
        res = QVBoxLayout()
        res.setSpacing(8)
        dl.addLayout(res)
        st = QLabel("")
        st.setObjectName("projMeta")
        st.setWordWrap(True)
        st.setMinimumWidth(1)
        dl.addWidget(st)
        close = QPushButton("قفل")
        close.setObjectName("ghostBtn")
        close.clicked.connect(dlg.close)
        dl.addWidget(close)

        def _save(text, row_lbl, btn):
            r = api("/api/ideas", {"text": text})
            if isinstance(r, dict) and r.get("ok") is not False and not (LAST_ERROR or {}).get("status"):
                btn.setText("اتحفظت ✓")
                btn.setEnabled(False)
                row_lbl.setText("اتحفظت في صندوق الأفكار")
            else:
                row_lbl.setText((LAST_ERROR or {}).get("text") or "الحفظ مافيش نجح")

        def _go():
            while res.count():
                it = res.takeAt(0)
                w = it.widget()
                if w is not None:
                    w.hide()
                    w.deleteLater()
            t = topic.text().strip()
            if not t:
                st.setText("اكتب موضوع الأول")
                return
            st.setText("بيجيب الأفكار…")
            r = api("/api/ideas/generate", {"topic": t}) or {}
            ideas = r.get("ideas") or []
            if not ideas:
                _err = LAST_ERROR or {}
                if int(_err.get("status") or 0) == 0:
                    st.setText("مفيش رد من الموديل دلوقتي. اتأكد إن فيه مزود شغال من صفحة الموديلات، وجرب تاني.")
                else:
                    st.setText(_err.get("text") or r.get("note") or "مفيش أفكار رجعت")
                return
            st.setText(r.get("note") or "مكالمة واحدة. دوس «احفظ» على اللي يعجبك.")
            for it in ideas:
                txt = it if isinstance(it, str) else str(it.get("text") or it.get("idea") or it)
                row = QWidget()
                rl = QHBoxLayout(row)
                rl.setContentsMargins(0, 0, 0, 0)
                rl.setSpacing(8)
                lb = QLabel(txt)
                lb.setObjectName("cellText")
                lb.setWordWrap(True)
                lb.setMinimumWidth(1)
                rl.addWidget(lb, 1)
                sm = QLabel("")
                sm.setObjectName("projMeta")
                rl.addWidget(sm)
                sb2 = QPushButton("احفظ")
                sb2.setObjectName("ghostBtn")
                sb2.clicked.connect(lambda _=False, t2=txt, s2=sm, b2=sb2: _save(t2, s2, b2))
                rl.addWidget(sb2)
                res.addWidget(row)

        go.clicked.connect(lambda: _go())
        dlg.resize(560, 460)
        dlg.exec()

    def create_project(self):
        """مشروع جديد بالاسم اللي صاحبه يكتبه، مش اسم ثابت جوه الكود."""
        # أي رفض بيقول سببه في نفس الديالوج (كان بيرجع صامت لو الاسم عربي أو فيه مسافة)
        prompt = "اسم المشروع (عربي أو إنجليزي):"
        while True:
            name, ok = ask_text(self, "مشروع جديد", prompt)
            if not ok:
                return
            name = (name or "").strip()
            # العربي مسموح زي الإنجليزي بالظبط: الرفض بس للي بيكسر اسم الفولدر
            why = project_name_error(name)
            if why:
                prompt = why + "\nاسم المشروع:"
                continue
            existing = set()
            for pr in (api("/api/projects") or []):
                if isinstance(pr, dict) and pr.get("name"):
                    existing.add(pr["name"])
            if name in existing:
                prompt = "فيه مشروع بالاسم ده بالفعل. اختار اسم تاني.\nاسم المشروع:"
                continue
            break
        r = api("/api/projects/create", {"Name": name})
        if not r or r.get("error"):
            why = str((r or {}).get("error") or "").strip() or api_fail_text("/api/projects/create")
            QMessageBox.warning(self, "مشروع جديد", "فشل إنشاء المشروع: " + why)
            return
        self.current_project = name
        self._remember_project(name)
        self.goto("chat")
        self.refresh()

    def pick_project(self, name):
        if name:
            self.current_project = name
            self._remember_project(name)
            self.gates_result = None
            try:
                self.reset_view_state("pick_project")
            except Exception:
                pass
            self.refresh()

    def spec_generate(self):
        if not self.current_project:
            self.spec.actMsg.setText("اعمل مشروع الأول من «الشات» أو «الرئيسية»")
            return
        self.spec.actMsg.setText("بولّد المواصفات…")
        QApplication.processEvents()
        r = api("/api/spec/generate", {"Project": self.current_project}, timeout=280)
        if not r or r.get("error"):
            self.spec.actMsg.setText(fail_text(r, "/api/spec/generate", "توليد المواصفات"))
        else:
            self.spec.actMsg.setText("اتولّدت ✓")
            # 36: الموافقة تتفتح في نفس اللحظة، مش بعد ما الـrefresh يلف تاني
            self.spec.approveBtn.setEnabled(True)
        self._last_refresh_sig = None
        self.refresh()

    def spec_approve(self):
        if not self.current_project:
            self.spec.actMsg.setText("اختار مشروع الأول")
            return
        proj = self.current_project

        def work():
            return api("/api/spec/approve", {"Project": proj}, timeout=10)

        def done(r):
            if not r or r.get("error"):
                m = "فشلت الموافقة: " + str((r or {}).get("error", "مفيش رد"))[:200]
            else:
                m = "اتوافق عليها ✓"
            self._last_refresh_sig = None
            self.refresh()
            keep_status(self.spec, "actMsg", self._stamp(m))

        self._bg_run(work, done, btns=(getattr(self.spec, "approveBtn", None),),
                     busy="بوافق على المواصفات…",
                     say=lambda t: keep_status(self.spec, "actMsg", t))

    def spec_plan(self):
        if not self.current_project:
            self.spec.actMsg.setText("اختار مشروع الأول")
            return
        proj = self.current_project
        self._bg_run(lambda: api("/api/plan/generate", {"Project": proj}, timeout=280),
                     self._spec_plan_done, busy="بولّد الخطة… النافذة شغالة",
                     say=lambda t: keep_status(self.spec, "actMsg", t))

    def _spec_plan_done(self, r):
        if not r or r.get("error"):
            self.spec.actMsg.setText("فشل توليد الخطة: " + str((r or {}).get("error", "مفيش رد من الموديل"))[:200])
        elif not r.get("added"):
            self.spec.actMsg.setText("الخطة طلعت فاضية (0 نقطة) — رد الموديل مش مفهوم، جرب تاني")
        else:
            self.spec.actMsg.setText("الخطة اتولّدت ✓ (" + str(r["added"]) + " نقطة)")
        self._last_refresh_sig = None
        self.refresh()

    def account_add(self, provider, label, key, extra=None):
        if not provider or not key:
            self.models.addMsg.setText("اكتب المزود والمفتاح الأول")
            return
        self.models.addMsg.setText("بيحفظ ويفحص المفتاح…")
        QApplication.processEvents()
        def work():
            return api("/api/account/add", {"Provider": provider, "Label": label, "Key": key, "Extra": extra or {}}, timeout=30)

        def done(r):
            ok = bool(r and not r.get("error"))
            if ok:
                m = str(r.get("message") or "اتضاف ✓")
                if r.get("free_models"):
                    m += " — اتلاقوا " + str(r["free_models"]) + " موديل"
                if r.get("note"):
                    m += "\n" + str(r["note"])
                self.models.keyIn.clear()
                self.models.labelIn.clear()
            else:
                m = "فشل: " + str((r or {}).get("error", "مفيش رد"))
            self._last_refresh_sig = None
            self.refresh()
            keep_status(self.models, "addMsg", self._stamp(m))

        self._bg_run(work, done, busy="بربط الحساب…",
                     say=lambda t: keep_status(self.models, "addMsg", t))

    def discover_free(self):
        self.models.addMsg.setText("بيكتشف الموديلات المجانية من OpenRouter…")
        QApplication.processEvents()
        r = api("/api/discover/free-models", timeout=30)
        if not r or r.get("error"):
            self.models.addMsg.setText("الاكتشاف فشل: " + str((r or {}).get("error", "مفيش رد"))[:150])
            return
        self.models._discover = r.get("models") or []
        self.models.addMsg.setText("اتلاقى " + str(r.get("count", 0)) + " موديل مجاني من " + str(r.get("total_catalog", "?")) + " في الكتالوج العام")
        self._last_refresh_sig = None
        self.refresh()

    def account_toggle(self, aid):
        """تفعيل/إيقاف حساب من غير مسح مفتاحه."""
        r = api("/api/account/toggle?id=" + str(aid))
        if r is None or r.get("error"):
            self.models.addMsg.setText(api_fail_text("/api/account/toggle", next_step="دوس الزرار تاني، ولو كرر افتح صفحة الحالة."))
        else:
            self.models.addMsg.setText("اتغيّرت حالة الحساب ✓")
        self._last_refresh_sig = None
        self.refresh()

    def provider_rotate(self, pid):
        """تبديل الحسابات: يوزّع الطلبات على حسابات المزود بدل حساب واحد."""
        r = api("/api/provider/rotate?id=" + str(pid))
        if r is None or r.get("error"):
            self.models.addMsg.setText(api_fail_text("/api/provider/rotate", next_step="دوس الزرار تاني، ولو كرر افتح صفحة الحالة."))
        else:
            self.models.addMsg.setText("التبديل بين الحسابات اتغيّر ✓")
        self._last_refresh_sig = None
        self.refresh()

    def check_all_accounts(self):
        self.models.addMsg.setText("بيفحص كل الحسابات…")
        QApplication.processEvents()
        r = api("/api/accounts/check-all", {}, timeout=120)
        if not r or r.get("error"):
            self.models.addMsg.setText("الفحص فشل: " + str((r or {}).get("error", "مفيش رد"))[:150])
            return
        self.models._check_all = r.get("rows") or []
        ok = sum(1 for x in self.models._check_all if x.get("ok"))
        self.models.addMsg.setText("الفحص خلص: " + str(ok) + "/" + str(r.get("count", 0)) + " حساب شغال")
        self._last_refresh_sig = None
        self.refresh()

    def chat_export(self):
        """تصدير المحادثة: بيكتب ملف جوه مجلد المشروع وبيقول مكانه في سطر.

        الزرار ده كان بيرجع من غير أي كلام لما مفيش مشروع مختار، فالدوسة كانت
        بتبان كإنها مابتزبطش. دلوقتي بيدوّر على المشروع (المختار، وبعده اللي في
        القايمة)، ولو مفيش ولا واحد بيقول الحاجة الوحيدة الناقصة.
        """
        proj = (self.current_project or "").strip()
        if not proj and self.chat.projBox.currentIndex() >= 0:
            # الـplaceholder («اختار مشروع») مش اسم مشروع: القايمة الفاضية كانت
            # بتقراه كإنه اختيار، فيروح الطلب باسم مش موجود
            t = (self.chat.projBox.currentText() or "").strip()
            if t and t != self.chat.projBox.placeholderText().strip():
                proj = t
        if not proj:
            self.chat.show_error("مفيش مشروع مختار — اختار مشروع من القايمة اللي فوق، "
                                 "والتصدير هيكتب ملف chat-export.md جوه مجلد المشروع.", "error")
            self._clear_button_status()
            return
        r = api("/api/chat/export?project=" + urllib.parse.quote(proj), timeout=15)
        path = str((r or {}).get("path") or "").strip()
        if path:
            n = r.get("messages")
            extra = (" (%s رسالة)" % n) if isinstance(n, int) else ""
            # الوقت في السطر مقصود: كل دوسة ليها أثر ظاهر، حتى لو الملف هو هو،
            # ومكانش كده الدوسة التانية كانت بتبان كإنها ماعملتش حاجة
            self.chat.show_error("اتصدّرت محادثة %s الساعة %s في: %s%s"
                                 % (proj, time.strftime("%H:%M:%S"), path, extra), "info")
            self._clear_button_status()
            return
        why = str((r or {}).get("error") or "").strip()
        if why:
            why = "التصدير فشل: " + why[:240]
        else:
            # api_fail_text بتبدأ بـ«فشل:» بنفسها، فمفيش داعي نكررها
            why = api_fail_text("/api/chat/export", next_step="دوس تاني، ولو كرر افتح صفحة الحالة.")
        self.chat.show_error(why, "error")
        self._clear_button_status()

    def rules_export(self):
        r = api("/api/rules/export", timeout=15)
        if r and r.get("path"):
            self.rules.msg.setText("اتصدّرت في: " + str(r["path"]))
        else:
            self.rules.msg.setText("التصدير فشل")

    def rules_import(self):
        r = api("/api/rules/import", {}, timeout=15)
        if r and not r.get("error"):
            msg = "اتستوردت " + str(r.get("imported", 0)) + " قاعدة ✓"
        else:
            msg = "الاستيراد فشل: " + str((r or {}).get("error", ""))[:120]
        self._last_refresh_sig = None
        self.refresh()  # الصفحة بتتبني من جديد، فالرسالة بتتكتب بعدها
        keep_status(self.rules, "msg", msg)

    def project_review(self):
        p = self.current_project or ""
        r = api("/api/selfreview?project=" + p, timeout=60) if p else api("/api/selfreview", timeout=60)
        if not r:
            self.ops.revLbl.setText("المراجعة فشلت")
            return
        props = r.get("proposals") or []
        n = r.get("count") or len(props)
        note = r.get("note") or ""
        first = ""
        for pr in props[:3]:
            first += "\n• " + str(pr.get("title") or pr.get("kind") or "")[:90]
        self.ops.revLbl.setText(("لقيت %d اقتراح" % n) + ((" — " + note) if note else "") + first)

    def project_search(self, q):
        if not q:
            self.ops.srchLbl.setText("اكتب كلمة الأول")
            return
        p = self.current_project or ""
        if not p:
            self.ops.srchLbl.setText("اختار مشروع الأول")
            return
        r = api("/api/semsearch?project=" + p + "&q=" + urllib.parse.quote(q) + "&limit=8", timeout=30)
        if not r or r.get("error"):
            self.ops.srchLbl.setText("البحث فشل: " + str((r or {}).get("error", ""))[:80])
            return
        hits = r.get("results") or r.get("hits") or []
        if not hits:
            self.ops.srchLbl.setText("مفيش نتائج للكلمة دي")
            return
        out = ""
        for h in hits[:6]:
            out += "\n• " + str(h.get("path") or h.get("file") or "")[:60] + " — " + str(h.get("snippet") or "")[:90]
        self.ops.srchLbl.setText(out.strip())

    def export_package(self):
        p = self.current_project or ""
        if not p:
            self.ops.ghLbl.setText("اختار مشروع الأول")
            return
        try:
            with urllib.request.urlopen(safe_url(BASE + "/api/project/export-package?project=" + p), timeout=120) as r:
                data = r.read()
        except urllib.error.HTTPError as e:
            # z228: سبب السيرفر هو اللي بيفيد، مش «HTTP Error 500» بس
            why = ""
            try:
                why = e.read().decode("utf-8", "replace")
            except Exception:
                why = ""
            why = why.strip()[:200]
            self.ops.ghLbl.setText("التصدير فشل: " + (why or ("السيرفر رد %s" % getattr(e, "code", ""))))
            return
        except Exception as e:
            self.ops.ghLbl.setText("التصدير فشل: " + str(e)[:80])
            return
        # z228: رد فاضي مش حزمة. قبل كده كان بيتكتب ملف صفر بايت والرسالة تقول اتحفظت.
        if not data:
            self.ops.ghLbl.setText("التصدير رجع فاضي — مفيش ملف اتحفظ. جرّب تاني.")
            return
        # 71: الحزمة بتتحفظ على طول في مجلد المشروع، والمسار بيظهر على الشاشة.
        # الديالوج كان بيخلّي الزرار يبان صامت لما مابيفتحش.
        out_dir = os.path.join(os.path.expanduser("~"), "Downloads")
        if not os.path.isdir(out_dir):
            out_dir = os.path.expanduser("~")
        # z228: اسم المشروع ممكن يبقى فيه شرطة أو نقطتين، والملف مايطلعش بره مجلد التنزيل
        safe_name = os.path.basename(p.replace("\\", "/")).strip() or "project"
        safe_name = safe_name.replace(":", "_").replace("..", "_")
        path = os.path.join(out_dir, safe_name + "-package.zip")
        try:
            with open(path, "wb") as f:
                f.write(data)
        except Exception as e:
            self.ops.ghLbl.setText("التصدير فشل: " + str(e)[:80])
            return
        self.ops.ghLbl.setText("اتحفظت: " + path + " (" + str(len(data) // 1024) + " كيلو)")

    def github_save_token(self, tok):
        if not tok:
            self.ops.ghLbl.setText("اكتب التوكن الأول")
            return
        r = api("/api/github/token", {"token": tok}, timeout=15)
        if r and r.get("ok"):
            self.ops.ghTokenIn.clear()
            self.ops.ghLbl.setText("التوكن اتحفظ مشفر ✓")
        else:
            self.ops.ghLbl.setText("حفظ التوكن فشل")

    def github_import(self, repo):
        if not repo:
            self.ops.ghLbl.setText("اكتب owner/repo")
            return
        r = api("/api/github/import", {"repo": repo, "project": self.current_project or repo.split("/")[-1], "overwrite": False}, timeout=180)
        if r and r.get("ok"):
            self.ops.ghLbl.setText("اتسحب %s ملف للمشروع %s" % (r.get("files"), r.get("project")))
        else:
            self.ops.ghLbl.setText("الاستيراد فشل: " + str((r or {}).get("error", ""))[:100])

    def github_export(self, repo):
        if not repo:
            self.ops.ghLbl.setText("اكتب owner/repo")
            return
        if not self.current_project:
            self.ops.ghLbl.setText("اختار مشروع الأول")
            return
        proj = self.current_project

        def work():
            return api("/api/github/export", {"repo": repo, "project": proj, "message": "تحديث من زينوكس", "allow_public": False}, timeout=180)

        def done(r):
            if r and (r.get("ok") or r.get("commit")):
                keep_status(self.ops, "ghLbl", self._stamp("اتصدّر ✓ " + str(r.get("commit") or "")[:40]))
            else:
                keep_status(self.ops, "ghLbl", self._stamp("التصدير فشل: " + str((r or {}).get("error", ""))[:120]))

        self._bg_run(work, done, btns=(getattr(self.ops, "ghExportBtn", None),),
                     busy="بصدّر لـ GitHub…",
                     say=lambda t: keep_status(self.ops, "ghLbl", t))

    def _sk_say(self, msg):
        """رسالة الاستيراد في المكان اللي المستخدم (والفحص) بيشوفه: جانب الزرار.

        مكان واحد بس: قبل كده كانت بتتكتب في سطرين، فالرسالة كانت بتظهر مرتين
        على الشاشة تحت بعض."""
        wdg = getattr(self.ops, "skMsg", None)
        if wdg is not None:
            wdg.show()
        self.ops._skMsg = msg
        keep_status(self.ops, "skMsg", msg)

    def skills_import(self, repo):
        if not repo:
            self._sk_say("مفيش استيراد: خانة المستودع فاضية — اكتب owner/name الأول")
            return
        self._sk_say("بستورد… ممكن ياخد شوية")
        r = api("/api/skills/import", {"repo": repo}, timeout=240)
        if r and r.get("ok"):
            msg = "%d مهارة جديدة من %s، الرخصة: %s، متوقفة لحد ما تفعّلها" % (
                r.get("added", 0), repo, r.get("license", "?"))
        else:
            msg = "الاستيراد فشل: " + str((r or {}).get("error", ""))[:120]
        self.refresh_skills()
        # النص بيتكتب بعد إعادة الرسم، وإلا الصفحة الجديدة بتمسحه فيبان الزرار كأنه ماعملش حاجة
        self._sk_say(msg)

    def _uicall_init(self):
        """جسر لخيط الواجهة: أي نتيجة بترجع من خيط عامل بتتكتب من هنا بس."""
        if not hasattr(self, "_uicall"):
            self._uicall = UiCall()

    def _stamp(self, msg):
        """وقت المحاولة في آخر سطر الحالة.

        الدوسة التانية بتطلع نفس النص بالظبط، فالشاشة مابتتغيّرش والزرار بيبان
        كأنه ماعملش حاجة. الوقت بيخلي كل دوسة تبان، وبيقول الحقيقة: امتى حصلت.
        """
        # الميلي ثانية مقصودة: نفس العملية مرتين في نفس الثانية لازم تبان برضه
        return str(msg) + " · " + time.strftime("%H:%M:%S") + ".%03d" % int(time.time() * 1000 % 1000)

    def _bg_run(self, work, done, btns=(), busy=None, say=None):
        """شغل ممكن ياخد وقت من غير ما يجمّد النافذة.

        الأثر الأول بيظهر فورًا (الزرار بيتقفل أو سطر الحالة بيتكتب) قبل أي نداء،
        والنداء بيتنفذ على خيط، والنتيجة بترجع على خيط الواجهة عبر UiCall.
        """
        self._uicall_init()
        for b in btns:
            if b is not None:
                b.setEnabled(False)
        if busy and say:
            say(busy)
        QApplication.processEvents()

        def finish(res):
            for b in btns:
                if b is not None:
                    b.setEnabled(True)
            done(res)

        def run():
            try:
                res = work()
            except Exception as e:
                res = {"error": str(e)}
            self._uicall.call(lambda: finish(res))

        threading.Thread(target=run, name="zx-bg", daemon=True).start()

    def _sk_busy(self, busy, msg=None):
        """قفل أزرار المهارات وسطر «جاري…» فورًا، قبل أي نداء ممكن ياخد وقت."""
        for name in ("skOnBtn", "skOffBtn", "skImportBtn"):
            b = getattr(self.ops, name, None)
            if b is not None:
                b.setEnabled(not busy)
        if msg:
            self._sk_say(msg)
        QApplication.processEvents()

    def skills_toggle(self, coll, enabled):
        if not coll:
            # الرسالة بتقول الفعل نفسه: «فعّل» و«وقّف» كانوا بيكتبوا نفس الجملة،
            # فالدوسة التانية كانت بتبان كأنها ماعملتش حاجة
            self._sk_say("اختار مجموعة الأول قبل ما تفعّلها" if enabled
                         else "اختار مجموعة الأول قبل ما توقفها")
            return
        self._uicall_init()
        verb = "اتفعّلت" if enabled else "اتوقفت"
        # الأثر الأول فورًا: الزرار بيتقفل وسطر «جاري…» بيظهر قبل أي نداء، والنداء
        # نفسه بيتنفذ على خيط تاني فالواجهة مابتعلّقش. قبل كده كان المستخدم بيدوس
        # ومفيش أي حاجة بتحصل لثواني.
        self._sk_busy(True, ("بفعّل مهارات " if enabled else "بوقف مهارات ") + coll + "…")

        def work():
            r = api("/api/skills/toggle", {"collection": coll, "enabled": enabled}, timeout=20)
            if r and r.get("ok"):
                msg = "%s %s مهارة في %s" % (verb, r.get("changed"), coll)
            else:
                msg = (("التفعيل فشل: " if enabled else "الإيقاف فشل: ")
                       + str((r or {}).get("error", ""))[:80])
            # كل لمس للواجهة على خيط الواجهة، مش على خيط الشغل
            self._uicall.call(lambda: self._skills_toggled(msg))

        threading.Thread(target=work, name="zx-skills-toggle", daemon=True).start()

    def _skills_toggled(self, msg):
        """النتيجة على خيط الواجهة: ملخص المكتبة بيتحدّث، والنتيجة بتظهر جنب الزرار.

        قبل كده كانت بتتكتب في skLbl وrefresh_skills بتكتب فوقه ملخص المكتبة،
        فالنتيجة كانت بتتمسح والدوسة كانت بتبان كأنها ماعملتش أي حاجة.
        """
        try:
            self.refresh_skills()
        finally:
            self._sk_busy(False)
        self._sk_say(self._stamp(msg))

    def save_gateway_key(self, key):
        if not key:
            self.ops.gwLbl.setText("اكتب المفتاح الأول")
            return
        r = api("/api/gateway/key", {"key": key}, timeout=15)
        if r and r.get("ok"):
            self.ops.gwKeyIn.clear()
            self.ops.gwLbl.setText("المفتاح اتحفظ مشفر ✓ (الجهاز المحلي مش محتاجه)")
        else:
            self.ops.gwLbl.setText(fail_text(r, "/api/gateway/key", "حفظ المفتاح"))

    def refresh_compress(self, st=None):
        # 170: في مسار الرسم البيانات بتيجي جاهزة من _fetch (خيط الشغل)، والنداء
        # المباشر بيفضل للحالات اللي بعد إجراء من المستخدم.
        if st is None:
            st = api("/api/compress/stats") or {}
        runs = st.get("runs", 0)
        if runs:
            self.ops.cmpLbl.setText("ضغط نتائج الأدوات: %s عملية، اتوفر %s حرف من %s (%s%%)" % (
                runs, st.get("saved", 0), st.get("chars_before", 0), round(st.get("saved_pct", 0), 1)))
        else:
            self.ops.cmpLbl.setText("ضغط نتائج الأدوات: لسه مفيش عملية اتسجلت")

    def refresh_skills(self, lib=None, inj=None):
        if lib is None:
            lib = api("/api/skills/library") or {}
        items = lib.get("items") or []
        colls = sorted({s.get("collection") for s in items if s.get("collection")})
        cur = self.ops.skCollBox.currentText()
        self.ops.skCollBox.clear()
        self.ops.skCollBox.addItems(colls or ["(مفيش مهارات)"])
        if cur in colls:
            self.ops.skCollBox.setCurrentText(cur)
        if inj is None:
            inj = (api("/api/skills/injected?limit=1") or {}).get("items") or []
        line = "مكتبة المهارات: %d مهارة، %d مفعّلة" % (lib.get("count", 0), lib.get("enabled", 0))
        if inj:
            last = inj[-1]
            line += " | آخر حقن: " + "، ".join(last.get("names") or []) + " (≈%s توكن)" % last.get("tokens_est", 0)
        self.ops.skLbl.setText(line)

    def run_ab(self, a, b, prompt):
        if not prompt:
            self.ops.abLbl.setText("اكتب سؤال المقارنة الأول")
            return
        self.ops.abLbl.setText("بجرب الموديلين…")
        r = api("/api/ab/run", {"project": self.current_project or "", "prompt": prompt,
                                "model_a": a or "auto", "model_b": b or "auto-light"}, timeout=180)
        if not r or r.get("error"):
            self.ops.abLbl.setText("المقارنة فشلت: " + str((r or {}).get("error", ""))[:100])
            return
        rec = r.get("record") or {}
        ra, rb = rec.get("a") or {}, rec.get("b") or {}
        self.ops.abLbl.setText("A: %s (%s ms) — B: %s (%s ms). الفايز: %s" % (
            str(ra.get("requested") or a)[:30], ra.get("ms", "?"),
            str(rb.get("requested") or b)[:30], rb.get("ms", "?"),
            str(rec.get("verdict") or "متعادل")))

    def set_priority(self, n):
        if not self.current_project:
            self.ops.prioLbl.setText("اختار مشروع الأول")
            return
        r = api("/api/priority/set", {"project": self.current_project, "priority": n}, timeout=15)
        if r and (r.get("ok") or r.get("project")):
            self.ops.prioLbl.setText("أولوية %s اتحفظت" % n)
        else:
            self.ops.prioLbl.setText(fail_text(r, "/api/priority/set", "حفظ الأولوية"))

    def flush_queue(self):
        r = api("/api/queue/flush", {}, timeout=60)
        if r and r.get("sent") is not None:
            if not r.get("online"):
                self.status.queueLbl.setText("مفيش إنترنت دلوقتي، الطابور مستني")
            else:
                self.status.queueLbl.setText("اتنفذ من الطابور: %s طلب" % r.get("sent"))
        else:
            self.status.queueLbl.setText("تنفيذ الطابور فشل")
        self.refresh_all() if hasattr(self, "refresh_all") else None

    def weekly_report(self):
        # 72: الديالوج كان بيعلّق الزرار. النتيجة بتظهر على الشاشة والملف بيتحفظ.
        self.status.summary.setText("بجهّز ملخص الأسبوع…")
        QApplication.processEvents()
        r = api("/api/report/weekly", timeout=20)
        if r is None:
            self.status.summary.setText(api_fail_text("/api/report/weekly", next_step="دوس تاني، ولو كرر افتح صفحة الحالة."))
            return
        if r.get("path"):
            body = str(r.get("content", ""))[:600]
            self.status.summary.setText("ملخص الأسبوع اتحفظ في " + str(r["path"]) + "\n" + body)
        else:
            self.status.summary.setText("ملخص الأسبوع ماطلعش: " + str(r.get("error") or "السيرفر مارجّعش تقرير")[:200])

    def send_feedback(self, rating, note):
        r = api("/api/feedback", {"project": self.current_project or "", "rating": rating, "note": note}, timeout=10)
        if r and r.get("ok"):
            self.chat.rateMsg.setText("اتسجل ✓")
            self.chat.rateNote.clear()
        else:
            self.chat.rateMsg.setText("فشل: " + str((r or {}).get("error", ""))[:60])

    def open_project_folder(self):
        if not self.current_project:
            self.ops.stateLbl.setText("اختار مشروع الأول")
            return
        from PySide6.QtGui import QDesktopServices
        from PySide6.QtCore import QUrl
        QDesktopServices.openUrl(QUrl.fromLocalFile(self._project_dir()))
        self.ops.stateLbl.setText("اتفتح فولدر المشروع في مدير الملفات")

    def _project_dir(self):
        # the backend knows the real root: chat export returns a path inside it
        r = api("/api/chat/export?project=" + (self.current_project or ""), timeout=15)
        p = str((r or {}).get("path", ""))
        if p:
            import os as _os
            return _os.path.dirname(p)
        return "."

    def account_test(self, provider, key, extra=None):
        if not provider or not key:
            self.models.addMsg.setText("اكتب المزود والمفتاح الأول")
            return
        self.models.addMsg.setText("بيجرب الاتصال بالمزود…")
        QApplication.processEvents()
        r = api("/api/account/check", {"Provider": provider, "Key": key, "Extra": extra or {}}, timeout=30)
        if r and r.get("ok"):
            self.models.addMsg.setText("الاتصال تمام ✓ — " + str(r.get("models", 0)) + " موديل (" + str(r.get("useful", 0)) + " نافع). دوس «ضيف حساب +» عشان يتحفظ.")
        else:
            self.models.addMsg.setText("الفحص فشل: " + str((r or {}).get("error", "مفيش رد")))

    def account_delete(self, acc_id):
        """حذف حساب: الرفض بيتقال بسببه، مش يعدي في صمت."""
        r = api("/api/account/delete?id=" + acc_id, timeout=10)
        if r is None or (isinstance(r, dict) and r.get("ok") is False):
            self.models._metaMsg = "الحساب ماتحذفش: " + fail_text(r, "/api/account/delete", "الحذف")
        else:
            self.models._metaMsg = "الحساب اتشال."
        self.models._last_refresh_sig = None
        self.refresh()

    def owner_register(self, username, password):
        # z230: الدوسة بخانة فاضية كانت بتسكت خالص. المستخدم يفتكر الزرار بايظ.
        if not username:
            self.owner.phraseLbl.setText("اكتب اسم المستخدم الأول، وبعدها اضغط «سجّل الملكية» تاني.")
            return
        if not password:
            self.owner.phraseLbl.setText("اكتب باسورد للملكية (١٢ حرف على الأقل)، وبعدها اضغط «سجّل الملكية» تاني.")
            return
        r = api("/api/owner/register", {"Username": username, "Password": password}, timeout=10)
        # 32: الرفض كان بيعدي في صمت (الباسورد قصير مثلاً). دلوقتي السبب بيظهر.
        if r and r.get("phrase"):
            warn = r.get("warning", "احفظ العبارة دي — مش هتظهر تاني")
            self.owner.phraseLbl.setText(" ".join(r["phrase"]) + "\n\n" + warn)
        else:
            self.owner.phraseLbl.setText(fail_text(r, "/api/owner/register", "تسجيل الملكية"))
        self.refresh()

    def owner_unlock(self, password):
        if not password:
            return
        r = api("/api/owner/unlock", {"Password": password}, timeout=10)
        ok = bool(r and r.get("ok"))
        # 47: 403 معناه «مفيش مالك متسجل» مش «الباسورد غلط». نص السيرفر هو اللي يظهر.
        self.owner.unMsg.setText("اتفتح ✓" if ok else fail_text(r, "/api/owner/unlock", "فتح الملكية"))
        if ok:
            self.owner.unPassIn.clear()
        self.refresh()

    def templates_dialog(self):
        """z256: وضع «قوالب» — تختار قالب، البرنامج يطلّعه في المشروع الحالي،
        والفحوصات الحقيقية هي اللي تقول جاهز. الخطوات اليدوية بتتقال بعد ما يطلع
        أخضر، مش كشرط قبله."""
        if not self.current_project:
            keep_status(self.ops, "stateLbl", "اختار مشروع الأول")
            self.ops.stateLbl.setText("اختار مشروع الأول")
            return
        rows = (api("/api/templates") or {}).get("templates") or []
        if not rows:
            keep_status(self.ops, "stateLbl", "مفيش قوالب متاحة من الباك-إند")
            self.ops.stateLbl.setText("مفيش قوالب متاحة من الباك-إند")
            return
        dlg = QDialog(self)
        dlg.setWindowTitle("قوالب جاهزة")
        lay = QVBoxLayout(dlg)
        lay.setContentsMargins(16, 14, 16, 14)
        lay.setSpacing(8)
        lst = QListWidget()
        lst.setMinimumHeight(150)
        for r in rows:
            it = QListWidgetItem("%s — %s" % (r.get("name") or r.get("id"), r.get("description") or ""))
            it.setData(Qt.UserRole, r.get("id"))
            lst.addItem(it)
        if lst.count():
            lst.setCurrentRow(0)
        lay.addWidget(lst)
        res = QLabel("")
        res.setObjectName("projMeta")
        res.setWordWrap(True)
        res.setMinimumWidth(240)
        lay.addWidget(res)
        btns = QHBoxLayout()
        applyBtn = QPushButton("طلّع القالب")
        applyBtn.setObjectName("primaryBtn")
        closeBtn = QPushButton("قفل")
        closeBtn.setObjectName("ghostBtn")
        btns.addWidget(applyBtn)
        btns.addWidget(closeBtn)
        lay.addLayout(btns)
        closeBtn.clicked.connect(dlg.accept)

        def do_apply():
            it = lst.currentItem()
            if it is None:
                return
            tid = it.data(Qt.UserRole)
            applyBtn.setEnabled(False)
            res.setText("بطّلّع القالب وبشغّل الفحوصات الحقيقية…")
            QApplication.processEvents()
            r = api("/api/templates/apply", {"template": tid, "project": self.current_project}, timeout=180)
            applyBtn.setEnabled(True)
            res.setText(template_result_text(r))
            res.setMinimumWidth(240)
            keep_status(self.ops, "stateLbl", template_result_text(r, short=True))
            self.ops.stateLbl.setText(template_result_text(r, short=True))
            self._last_refresh_sig = None
            self.refresh()

        applyBtn.clicked.connect(do_apply)
        dlg.exec()

    def run_repair(self):
        """z253: وضع «إصلاح مشروع موجود». بيشخّص الأول (صفر نداءات موديل لو المشروع
        سليم)، ولو فيه فحص أحمر بتبدأ الحلقة، والعدّاد «محاولة ٢ من ٦» بيتكتب هنا
        وفي سجل التشغيل مع كل محاولة."""
        page = self.ops
        if not self.current_project:
            keep_status(page, "stateLbl", "اختار مشروع الأول")
            page.stateLbl.setText("اختار مشروع الأول")
            return
        keep_status(page, "stateLbl", "بشخّص المشروع بفحوصات حقيقية…")
        page.stateLbl.setText("بشخّص المشروع بفحوصات حقيقية…")
        if hasattr(page, "repairNote"):
            page.repairNote.hide()
        QApplication.processEvents()

        def done(r):
            if r is None or r.get("error"):
                why = (LAST_ERROR.get("text") or "").strip() or "السيرفر مردّش بسبب واضح"
                msg = "الإصلاح مابدأش: " + why
                page.stateLbl.setText(msg)
                page._stickyState = msg
                page._stickyKeep = True
                self._last_refresh_sig = None
                return
            d = (r or {}).get("diagnosis") or {}
            msg = str(d.get("message") or "").strip()
            started = bool((r or {}).get("started"))
            if not started:
                keep_status(page, "stateLbl", msg or "مفيش حاجة تتصلح")
                page.stateLbl.setText(msg or "مفيش حاجة تتصلح")
                page._stickyState = msg
                page._stickyKeep = True
            else:
                head = "بدأنا الإصلاح: " + (msg or "فيه فحص أحمر")
                keep_status(page, "stateLbl", head + " — العدّاد بيتكتب هنا مع كل محاولة")
                page.stateLbl.setText(head + " — العدّاد بيتكتب هنا مع كل محاولة")
                page._stickyState = head
                page._stickyKeep = False
                if hasattr(page, "repairNote"):
                    red = d.get("red") or []
                    lines = [("• " + str(c.get("name") or "")) for c in red[:4]]
                    page.repairNote.setText("\n".join(lines))
                    page.repairNote.setVisible(bool(lines))
            self._last_refresh_sig = None
            self.refresh()

        self._bg_run(lambda: api("/api/repair/start", {"project": self.current_project}, timeout=180),
                     done, btns=(page.repairBtn,),
                     busy="بشخّص المشروع… الفحص الحقيقي بياخد وقت",
                     say=lambda t: page.stateLbl.setText(t))

    def guard_start(self):
        """z263: بدء الحارس من الشاشة على المشروع الحالي.

        النداء بيرجع فورًا: الخدمة بتعمل أول دورة فحص في الخلفية، فالشاشة
        مابتستناش فحص كامل. الحالة الحقيقية بتيجي بعد كده من /api/guard/status.
        """
        page = self.guard
        if not self.current_project:
            msg = "اختار مشروع الأول — الحارس بيفحص مشروع محدد"
            keep_status(page, "stateLbl", msg)
            page.stateLbl.setText(msg)
            return
        keep_status(page, "stateLbl", "بشغّل الحارس على «" + self.current_project + "»…")
        page.stateLbl.setText("بشغّل الحارس على «" + self.current_project + "»…")
        QApplication.processEvents()
        r = api("/api/guard/start", {"project": self.current_project}, timeout=60)
        if r is None or r.get("error"):
            why = str((r or {}).get("error") or "").strip()
            if not why:
                why = api_fail_text("/api/guard/start") if r is None else "الخدمة مردّتش بسبب واضح"
            msg = "الحارس مابدأش: " + why
        else:
            msg = str(r.get("message") or "الحارس بدأ")
        keep_status(page, "stateLbl", msg)
        page.stateLbl.setText(msg)
        self._last_refresh_sig = None
        self.refresh()

    def guard_stop(self):
        """z263: إيقاف الحارس من الشاشة."""
        page = self.guard
        keep_status(page, "stateLbl", "بوقّف الحارس…")
        page.stateLbl.setText("بوقّف الحارس…")
        QApplication.processEvents()
        r = api("/api/guard/stop", {}, timeout=60)
        if r is None or r.get("error"):
            why = str((r or {}).get("error") or "").strip()
            if not why:
                why = api_fail_text("/api/guard/stop") if r is None else "الخدمة مردّتش بسبب واضح"
            msg = "الإيقاف فشل: " + why
        else:
            msg = str(r.get("message") or "الحارس وقف")
        keep_status(page, "stateLbl", msg)
        page.stateLbl.setText(msg)
        self._last_refresh_sig = None
        self.refresh()

    def run_gates(self):
        if not self.current_project:
            # 153: الزرار كان بيدوس ومفيش أي رد خالص لما مفيش مشروع
            self.gates.render([], ran=False)
            empty_state(self.gates.listLay, "اختار مشروع الأول",
                        "الفحوصات بتشتغل على مشروع معيّن. اختار المشروع من القايمة فوق "
                        "وبعدها دوس «شغّل الفحوصات».")
            return
        self.gates_running = True
        self.gates.render([], ran=False, running=True)
        QApplication.processEvents()
        r = api("/api/gates?project=" + self.current_project, timeout=280)
        self.gates_running = False
        if r is None:
            # z225: الرد غايب ≠ فحص فاضي. مفيش نتيجة تتخزن ومفيش كلام إن الفحص خلص.
            self.gates_result = None
            self.gates.render([], ran=False, failed=True)
            return
        self.gates_result = r.get("gates", [])
        self.gates.render(self.gates_result, ran=True)

    def save_rules(self, scope):
        text = self.rules.coreText.toPlainText() if scope == "core" else self.rules.projText.toPlainText()
        proj = self.current_project or ""

        def work():
            return api("/api/rules/set", {"Scope": scope, "Project": proj, "Text": text}, timeout=15)

        def done(r):
            ok = bool(r and not r.get("error"))
            if ok:
                m = "اتحفظت ✓"
            else:
                why = str((r or {}).get("error") or "").strip()
                if not why:
                    why = api_fail_text("/api/rules/set") if r is None else "البرنامج رفض الحفظ من غير نص سبب في الرد"
                m = why if why.startswith("فشل") else "فشل الحفظ: " + why
            self.refresh()
            keep_status(self.rules, "msg", self._stamp(m))

        self._bg_run(work, done, busy="بحفظ القواعد…",
                     say=lambda t: keep_status(self.rules, "msg", t))

    def gen_plan(self):
        """توليد الخطة من صفحة الخطة نفسها، في خيط، والحالة بتظهر على طول."""
        if not self.current_project:
            self.plan.msg.setText("اختار مشروع الأول من القايمة فوق.")
            return
        self.plan.msg.setText("بيولّد الخطة… النافذة شغالة، تقدر تتنقل.")
        proj = self.current_project

        def work():
            r = api("/api/plan/generate", {"Project": proj}, timeout=300)
            self.planDone.emit(r)

        threading.Thread(target=work, name="zx-plan-gen", daemon=True).start()

    def _on_plan_done(self, r):
        if r is None:
            self.plan.msg.setText(api_fail_text("/api/plan/generate"))
        elif r.get("error"):
            self.plan.msg.setText("فشل توليد الخطة: " + str(r.get("error"))[:160])
        else:
            n = r.get("items") or r.get("count") or 0
            self.plan.msg.setText("الخطة اتولدت" + (" (" + str(n) + " نقطة)" if n else "") + " ✓")
        self._last_refresh_sig = None
        self.refresh()

    def _disclose_public_provider(self):
        """سطر واحد، مرة واحدة: من غير حساب الرسالة بتروح مزود عام مجاني."""
        if not getattr(self, "_no_accounts", False) or getattr(self, "_pub_disclosed", False):
            return
        self._pub_disclosed = True
        self.chat.show_note("الرد جاي من مزود عام مجاني، والرسالة بتتبعتله. "
                            "ضيف مفتاح من صفحة الموديلات لو عايز تختار المزود بنفسك.")

    def send_msg(self, text):
        """الشات من غير ما تجمّد النافذة: الطلب في خيط، والحالة بتظهر على طول."""
        if not text.strip():
            self.chat.show_error("اكتب رسالة الأول")
            return
        if self._sending:  # رسالة واحدة في المرة: الضغط التاني مش بيبعت رسالة تانية
            self.chat.show_error("مستني الرد اللي قبله", "info")
            return
        if not self.current_project:
            # مفيش مشروع: ما نعملش واحد باسم من عندنا، نطلب الاسم
            self.chat.show_error("اعمل مشروع الأول من الرئيسية: + مشروع جديد")
            return
        proj = self.current_project
        self._sending = True
        self.chat.clear_error()
        # 156: من غير أي حساب، أول رسالة بتروح مزود عام مجاني — لازم المستخدم
        # يعرف إن نص رسالته بيتبعت له، سطر واحد وقت الإرسال مش بانر ولا إعداد.
        self._disclose_public_provider()
        self.chat.show_pending(text)
        self.chat.stream_begin()

        # 153: إجمالي الانتظار (المسار المتدفق + المسار العادي) مقفول عند 90 ثانية،
        # وبعد 20 ثانية الشاشة تقول إن الرد واخد وقت أطول من المتوقع. قبل كده كان
        # ممكن تفضل «بيفكر…» أكتر من 70 ثانية والنداء نفسه مهلته 300.
        self._send_t0 = time.monotonic()
        self._send_deadline = self._send_t0 + 90
        self._slow_note()

        def work():
            # D03: الرد بيتبعت على أجزاء، فالفقاعة بتكبر وهو نازل
            r = self._stream_send(proj, text, deadline=self._send_deadline)
            if r is None and time.monotonic() < self._send_deadline:
                left = max(5.0, self._send_deadline - time.monotonic())
                # المسار الجديد ماوصلش: نرجع للمسار العادي بدل ما الرسالة تضيع
                r = api("/api/chat/send", {"Project": proj, "Text": text}, timeout=int(left))
            self.sendDone.emit((r, dict(LAST_ERROR)))

        threading.Thread(target=work, name="zx-chat-send", daemon=True).start()

    def _slow_note(self):
        """بعد 20 ثانية: جملة واحدة تقول إن الرد واخد وقت أطول من المتوقع."""
        def check():
            try:
                if not getattr(self, "_sending", False):
                    return
                el = time.monotonic() - getattr(self, "_send_t0", time.monotonic())
                if el >= 20 and getattr(self, "_sending", False):
                    # 166: لو فيه سبب معروف للانتظار (فاصل المزود المجاني) مانمسحهوش
                    # بسطر عام — السبب أهم من التقدير.
                    if not getattr(self, "_waitNote", None):
                        self.chat.show_error(
                            "الرد واخد وقت أطول من المتوقع. بنستنى لحد ٩٠ ثانية وبعدها بنوقف.",
                            "info")
                    return
                QTimer.singleShot(5000, check)
            except Exception:
                pass
        QTimer.singleShot(20000, check)

    def _stream_send(self, proj, text, deadline=None):
        """بيقرأ رد الشركة وهو نازل، ويرجّع dict فيه reply أو None لو المسار مش متاح."""
        import json as _json
        payload = _json.dumps({"Project": proj, "Text": text}).encode("utf-8")
        # بنطلب الرد كـSSE صريح، فالسيرفر يبعته أجزاء وهو نازل
        req = urllib.request.Request(BASE + "/api/chat/stream", data=payload,
                                     headers={"Content-Type": "application/json",
                                              "Accept": "text/event-stream"})
        reply = ""
        got_any = False
        trunc_note = ""  # z273: سبب القطع اللي السيرفر بيبعته في حدث النهاية
        # 168: الطلب بيتسجل بوقته هنا (عميل)، والمحرك بيسجل وصوله في update.log.
        # الفجوة بين نهاية رد وبداية الطلب اللي بعده كانت 92 ثانية ومحدش عارف فين،
        # والسطرين دول بيقولوا: الفجوة عند العميل ولا عند المحرك.
        logline("chat send at " + time.strftime("%H:%M:%S") + "." + ("%03d" % (int(time.time() * 1000) % 1000)))
        # 172: كل قفزة في الطريق ليها وقت: أول جزء وصل للواجهة، ونهاية الستريم
        _t_first = None
        _t_start = time.monotonic()
        try:
            _left = 90.0
            if deadline is not None:
                _left = max(5.0, deadline - time.monotonic())
            with urllib.request.urlopen(req, timeout=_left) as resp:
                # 156: اسم المزود اللي بيرد، عشان رسالة المهلة تسمّيه بدل ما تقول
                # «مفيش رد من السيرفر» والمحرك شغال
                try:
                    self._last_stream_prov = str(resp.headers.get("X-Gateway-Provider") or "")
                except Exception:
                    self._last_stream_prov = ""
                for raw in resp:
                    line = raw.decode("utf-8", "replace").strip()
                    if not line.startswith("data:"):
                        continue
                    d = line[5:].strip()
                    if not d or d == "[DONE]":
                        continue
                    try:
                        obj = _json.loads(d)
                    except Exception:
                        continue
                    if not isinstance(obj, dict):
                        continue
                    # 165: المزود المجاني بيستنى 46 ثانية بين الطلبات، والانتظار ده كان
                    # ساكت على الشاشة (المستخدم شاف 94 ثانية والمزود رد في 247ms).
                    if obj.get("wait"):
                        wd = obj.get("wait") if isinstance(obj.get("wait"), dict) else {}
                        note = str(wd.get("note") or "").strip()
                        if note:
                            # مش خطأ ومش نجاح: سطر عادي بيقول إيه اللي بيستنى.
                            # بالإشارة لأننا على خيط القراءة مش خيط الواجهة.
                            self.chatWait.emit((note, int(wd.get("sec") or 0)))
                        continue
                    if _t_first is None and (obj.get("choices") or obj.get("reply")):
                        _t_first = time.monotonic() - _t_start
                        logline("chat stream ui: first_piece=%dms" % int(_t_first * 1000))
                    if obj.get("choices"):
                        piece = ((obj["choices"][0].get("delta") or {}).get("content") or "")
                        if piece:
                            got_any = True
                            reply += piece
                            self.chatDelta.emit(piece)
                    elif obj.get("reply"):
                        cand = str(obj["reply"])
                        # الحدث الأخير فيه الرد كامل: بناخد الأطول (الأجزاء اللي قبله)
                        if len(cand) >= len(reply):
                            reply = cand
                        got_any = True
                        # z273: السيرفر بيقول إن الرد مقطوع وليه
                        trunc_note = str(obj.get("truncated_note") or "").strip()
                        # 173: الرد كامل عندنا — مانستناش قفل الاتصال. قبل كده كان
                        # بيستنى لحد ما السيرفر يقفل، والرد كان جاهز من زمان.
                        break
                    elif obj.get("error"):
                        # 156: نص الخطأ النضيف اللي السيرفر بعته (مفيش JSON خام)
                        return {"error": str(obj.get("error") or "").strip()}
        except Exception as e:
            # 156: المهلة معناها إن المزود مردش، مش إن المحرك مش موجود
            if "timed out" in str(e).lower() or "timeout" in str(e).lower():
                prov = str(getattr(self, "_last_stream_prov", "") or "")
                if prov:
                    msg = "المزود " + prov + " مردش في الوقت المحدد."
                else:
                    # 157: مفيش اسم مزود معروف (محدش بدأ يرد أصلاً) — مانقولش
                    # «المزود» من غير اسم، بنقول الحقيقة
                    msg = "مفيش مزود رد في الوقت المحدد."
                msg += " الخطوة الجاية: جرّب تاني، ولو اتكرر بدّل المزود من صفحة الموديلات."
                return {"error": msg, "local": True}
            return None
        if not got_any and not reply:
            return None
        out = {"reply": reply}
        if trunc_note:
            out["truncated_note"] = trunc_note
        return out

    def _on_chat_delta(self, piece):
        try:
            self.chat.stream_add(piece)
        except Exception:
            pass

    # 166: سطر الانتظار بيفضل حي طول ما بنستنى، وبيرجع يقول كام ثانية فاضلة.
    # قبل كده كان بيظهر مرة واحدة وبعد 20 ثانية سطر «واخد وقت أطول» بيمسحه،
    # فالمستخدم اللي بيبص على الشاشة بعد شوية مايشوفش السبب.
    def _install_render_timing(self):
        """171: كل صفحة بتسجل وقت رسمها، والصفحات البطيئة بتتكتب في اللوج بالاسم.

        أول رسم في جلسة جديدة كان بياخد 83 ثانية على ويندوز (كل الودجتس بتتبني أول مرة)،
        وأول ما نعرف أنهي صفحة هي اللي بتاخد الوقت ده نقدر نعالجها هي بالتحديد.
        """
        global CURRENT_STEP
        for name, pg in list(getattr(self, "pages", {}).items()):
            orig = getattr(pg, "render", None)
            if orig is None or getattr(orig, "_timed", False):
                continue

            def make(orig=orig, name=name):
                def wrapped(*a, **k):
                    global CURRENT_STEP
                    t0 = time.monotonic()
                    prev = CURRENT_STEP
                    CURRENT_STEP = "رسم " + name
                    try:
                        return orig(*a, **k)
                    finally:
                        dt = (time.monotonic() - t0) * 1000
                        CURRENT_STEP = prev
                        if dt > 250:
                            logline("render slow: %s %dms" % (name, int(dt)))
                wrapped._timed = True
                return wrapped
            try:
                pg.render = make()
            except Exception:
                pass

    def _on_ui_beat(self):
        now = time.monotonic()
        gap = now - getattr(self, "_ui_beat", now)
        self._ui_beat = now
        if gap > 1.2:
            logline("ui freeze: %dms (خيط الواجهة كان مشغول: %s)" % (int(gap * 1000), CURRENT_STEP or "مش معروف"))

    def _on_chat_wait(self, payload):
        try:
            note, sec = payload if isinstance(payload, tuple) else (str(payload or ""), 0)
        except Exception:
            note, sec = (str(payload or ""), 0)
        note = str(note or "").strip()
        if not note:
            return
        try:
            self._waitNote = (note, time.monotonic() + max(0, int(sec or 0)), int(sec or 0))
            self.chat.show_note(note)
            if getattr(self, "_waitTimer", None) is None:
                self._waitTimer = QTimer(self)
                self._waitTimer.timeout.connect(self._tick_chat_wait)
            self._waitTimer.start(1000)
        except Exception:
            pass

    def _tick_chat_wait(self):
        wn = getattr(self, "_waitNote", None)
        if not wn:
            if getattr(self, "_waitTimer", None) is not None:
                self._waitTimer.stop()
            return
        note, deadline, sec0 = wn
        try:
            if not sec0:
                return  # طابور: الرسالة نفسها كفاية
            left = int(round(deadline - time.monotonic()))
            if left > 1:
                self.chat.show_note("المزود المجاني بيسمح بطلب كل ٤٦ ثانية. فاضل " + str(left) + " ثانية وبنبعت.")
            else:
                self.chat.show_note("المزود المجاني: بنبعت الطلب دلوقتي.")
        except Exception:
            pass

    def _clear_chat_wait(self):
        self._waitNote = None
        if getattr(self, "_waitTimer", None) is not None:
            try:
                self._waitTimer.stop()
            except Exception:
                pass

    def _on_send_done(self, payload):
        """بيتنفذ على خيط الواجهة بعد ما الرد يوصل."""
        r, err = payload if isinstance(payload, tuple) else (payload, None)
        self._sending = False
        self._clear_chat_wait()
        self.chat.clear_pending()
        self.chat.stream_end()
        if r is None:
            self.chat.show_error(chat_fail_text())
        elif r.get("error"):
            if r.get("local"):
                # 156: المهلة من عندنا: مفيش فقاعة في المحادثة، فالسطر الأحمر بيقول
                # السبب والخطوة باسم المزود
                self.chat.show_error(str(r.get("error") or ""))
            else:
                # البرنامج بيكتب الخطأ نفسه في المحادثة كفقاعة، فما نكررش نفس الكلام هنا (24)
                self.chat.clear_error()
        else:
            self.chat.clear_error()
        self._last_refresh_sig = None
        self.refresh()

    def store_view(self, path):
        from urllib.parse import quote
        text, err = api_text("/api/store/view?path=" + quote(path), timeout=15)
        self.res.show_file(path, text if err is None else ("خطأ: " + str(err)), ok=err is None)

    def store_pack(self):
        self._uicall_init()
        busy = "بضغط الملفات القديمة…"
        # الأثر الأول فورًا: الزرار بيتقفل والسطر بيقول «بضغط…» قبل أي شغل،
        # والشغل نفسه على خيط تاني فالنافذة مابتعلّقش لثواني.
        self.res._stickyMsg = busy
        keep_status(self.res, "msg", busy)
        btn = getattr(self.res, "packBtn", None)
        if btn is not None:
            btn.setEnabled(False)
        QApplication.processEvents()

        def work():
            r = api("/api/store/pack", {}, timeout=60)
            if r is None:
                msg = api_fail_text("/api/store/pack", next_step="دوس تاني، ولو كرر افتح صفحة الحالة.")
            elif r.get("error"):
                msg = "فشل الضغط: " + str(r.get("error"))
            else:
                msg = ("اتضغط " + str(r.get("packed_files", 0)) + " ملف: من " +
                       fmt_bytes(r.get("original_bytes")) + " لـ " + fmt_bytes(r.get("packed_bytes")))
                sk = int(r.get("skipped_files") or 0)
                if sk:
                    msg += (" · اتخطى " + str(sk) + " ملف أكبر من " + fmt_bytes(r.get("max_file_bytes")) +
                            " (" + fmt_bytes(r.get("skipped_bytes")) + ") وسابهم زي ما هم")
                errs = r.get("errors") or []
                if errs:
                    msg += " · فشل " + str(len(errs)) + " ملف: " + str(errs[0])[:120]
                if not r.get("packed_files") and not sk and not errs:
                    # نفس شكل سطر الشغل بالحرف: العدد موجود دايماً حتى لو صفر،
                    # فأي حد بيقرا السطر يعرف اتعمل إيه بالظبط.
                    msg = "اتضغط 0 ملف — مفيش ملفات أقدم من ساعة"
            # وقت المحاولة في آخر السطر: الضغط شغلة متكررة، والملفات بتخلص من أول مرة،
            # فمن غير الوقت الدوسة التانية بتطلع بنفس الكلام وتبان كأنها ماعملتش حاجة.
            msg += " · " + time.strftime("%H:%M:%S")
            self._uicall.call(lambda: self._store_packed(msg))

        threading.Thread(target=work, name="zx-store-pack", daemon=True).start()

    def _store_packed(self, msg):
        """النتيجة على خيط الواجهة: الزرار يرجع شغال، والرسالة تفضل بعد إعادة الرسم."""
        btn = getattr(self.res, "packBtn", None)
        if btn is not None:
            btn.setEnabled(True)
        self.res._stickyMsg = msg
        self.refresh()
        keep_status(self.res, "msg", msg)

    def store_export(self):
        r = api("/api/store/export", {}, timeout=60)
        if r is None:
            msg = api_fail_text("/api/store/export", next_step="دوس تاني، ولو كرر افتح صفحة الحالة.")
        elif r.get("error"):
            msg = "فشل التصدير: " + str(r.get("error"))
        else:
            msg = "اتطلع " + str(r.get("exported", 0)) + " ملف مقروء في " + str(r.get("folder", ""))
        self.res._stickyMsg = msg
        self.refresh()  # الصفحة بتتبني من جديد، فالرسالة بتتكتب بعدها
        keep_status(self.res, "msg", msg)

    def settings_save(self):
        cur = api("/api/settings") or {}
        cur["redact_pii"] = self.sett.piiChk.isChecked()
        cur["semantic_cache"] = self.sett.cacheChk.isChecked()
        cur["free_only"] = self.sett.freeChk.isChecked()
        r = api("/api/settings", cur, timeout=10)
        if r is None or r.get("error"):
            why = str((r or {}).get("error") or "مفيش رد")
            # z229: المفتاح مايفضلش على قيمة مش محفوظة. بنقرا المحفوظ فعلًا من
            # السيرفر وبنرجّع المفاتيح عليه، من غير ما نعيد رسم الصفحة كلها.
            saved = api("/api/settings") or {}
            if isinstance(saved, dict) and saved:
                for chk, key, dflt in ((self.sett.piiChk, "redact_pii", True),
                                       (self.sett.cacheChk, "semantic_cache", False),
                                       (self.sett.freeChk, "free_only", False)):
                    chk.blockSignals(True)
                    chk.setChecked(bool(saved.get(key, dflt)))
                    chk.blockSignals(False)
                why += " — والمفاتيح رجعت للي محفوظ"
            self.sett.settMsg.setText("خطأ في الحفظ: " + why)
        else:
            self.sett.settMsg.setText("اتحفظ")

    def upd_every(self, minutes):
        try:
            m = int(minutes)
        except (TypeError, ValueError):
            return
        r = api("/api/update/interval", {"minutes": m}, timeout=20)
        if not r or r.get("error"):
            self.sett.updMsg.setText(str((r or {}).get("error", "مقدرتش أحفظ الفاصل")))
            return
        self.sett.updMsg.setText(str(r.get("ok") or "اتحفظ"))
        self.refresh()

    def upd_save(self, repo, auto):
        # الأثر الأول فورًا: سطر الحالة بيقول «بفحص…» قبل أي نداء، والفحص على خيط
        keep_status(self.sett, "updMsg", "بحفظ وبفحص التحديث… النافذة شغالة")

        def work():
            return api("/api/update/check", {"repo": repo, "auto": auto}, timeout=60)

        def done(r):
            info = (r or {}).get("info") or {}
            if r is None or r.get("error"):
                m = "خطأ: " + str((r or {}).get("error", "مفيش رد"))
            elif info.get("rate_limited"):
                m = str(info.get("message") or ("GitHub بيحدّ الطلبات مؤقتًا. الفحص الجاي الساعة " + str(info.get("next_check", ""))))
            elif info.get("error"):
                m = "خطأ في الفحص: " + str(info["error"])
            elif info.get("available"):
                m = "لقيت نسخة جديدة " + str(info.get("latest", "")) + " (عندك " + str(info.get("current", "")) + ")"
            else:
                m = "إنت على آخر نسخة (" + str(info.get("current", "")) + ")"
            # النص بعد إعادة الرسم: الكتابة قبله بتمسحها الصفحة الجديدة
            self.refresh()
            keep_status(self.sett, "updMsg", self._stamp(m))

        self._bg_run(work, done, btns=(getattr(self.sett, "saveBtn", None),),
                     busy="بحفظ وبفحص التحديث… النافذة شغالة",
                     say=lambda t: keep_status(self.sett, "updMsg", t))

    def upd_apply(self):
        if swap_probe_active():
            # the helper is checking this very build: a second swap here would fight it
            logline("update apply refused: this build is a swap probe")
            self.sett.updState.setText("النسخة دي شغالة تحت فحص التبديل — مش هتحدّث نفسها. استنى الفحص يخلص.")
            self.sett._sticky = self.sett.updState.text()
            return
        self.sett.updState.setText("بيبدأ التنزيل والتثبيت…")
        QApplication.processEvents()
        r = api("/api/update/apply", {}, timeout=15)
        if r is None or r.get("error"):
            # مفيش رد مش معناه فشل: المحرك بيسلّم التبديل للمساعد وبعدين يقفل نفسه،
            # فالرد بيقطع. لو المساعد شغال، دي تسليمة والدور على النافذة تقفل.
            if swap_handed_off() and swap_helper_alive():
                self.sett.updState.setText("بيتم التبديل — البرنامج هيقفل ويرجع يفتح")
                QApplication.processEvents()
                exit_for_swap()
                return
            if swap_handed_off():
                # قفل وراه ومفيش مساعد: الخروج هنا كان هيخفي البرنامج من غير
                # تحديث ومن غير رسالة. بنقول الحقيقة ونفضل شغالين.
                logline("swap lock is fresh but no swap helper is running")
                self.sett.updState.setText(swap_stalled_text())
                self.sett._sticky = swap_stalled_text()
                return
            self.sett.updState.setText("خطأ: " + str((r or {}).get("error", "مفيش رد")))
        else:
            self.sett.updState.setText(str(r.get("ok", "بدأ")))
        self._last_refresh_sig = None
        self.refresh()

    def status_run(self):
        self.status.render(self._status_report, running=True)
        QApplication.processEvents()
        rep = api("/api/selfcheck", {}, timeout=300)
        if rep and not rep.get("error"):
            self._status_report = rep
            self.status.render(rep)
        else:
            self.status.render(self._status_report)
            self.status.summary.setText("الفحص فشل: " + str((rep or {}).get("error", "مفيش رد")))

    def upd_rollback(self):
        m = "بسترجع النسخة القديمة…"
        self.sett.updMsg.setText(m)
        QApplication.processEvents()
        r = api("/api/update/rollback", {}, timeout=30)
        # z226: قبل كده أي رد مفيهوش error كان بيتقال عليه «تم»، وأي ok=True كان
        # بيتعرض «True» إنجليزي. الرجوع اللي فشل لازم يقول إنه فشل.
        if r is None:
            m = "مفيش رد من السيرفر — جرّب تاني، والنسخة اللي عندك زي ما هي."
        elif r.get("error"):
            m = "الرجوع مافيش نجح: " + str(r.get("error"))[:200]
        elif r.get("ok"):
            m = "رجعت النسخة القديمة ✓"
        else:
            m = "الرجوع مافيش نجح، والسيرفر ماقالش السبب. النسخة اللي عندك زي ما هي."
        self.sett.updMsg.setText(m)
        # النتيجة تفضل ظاهرة بعد ما الصفحة تترسم تاني
        self.sett._sticky = m
        self.refresh()

    def diag_download(self):
        text, err = api_text("/api/diag", timeout=15)
        if err is not None:
            self.sett.updMsg.setText("فشل تنزيل التقرير: " + str(err))
            return
        # z227: تقرير فاضي مش تقرير. قبل كده كان بيتكتب ملف فاضي والرسالة تقول اتحفظ.
        if not (text or "").strip():
            self.sett.updMsg.setText("التقرير رجع فاضي — مفيش حاجة تتكتب. جرّب تاني.")
            return
        try:
            path = os.path.expanduser("~/zaynox-diag.txt")
            # the report is Arabic: never let the Windows locale codec decide (cp1256 blew up
            # on the bullet characters with "'charmap' codec can't encode ... position 320-321")
            with open(path, "w", encoding="utf-8", errors="backslashreplace", newline="\n") as f:
                f.write(text)
            self.sett.updMsg.setText("التقرير اتحفظ في " + path)
        except Exception as e:
            self.sett.updMsg.setText("فشل حفظ التقرير: " + str(e))

    def linux_install(self):
        r = api("/api/linux/install", {}, timeout=30)
        self.sett.lxState.setText(str((r or {}).get("message") or (r or {}).get("error") or ""))

    def models_probe(self):
        btn = getattr(self.models, "probeBtn", None)
        msg = getattr(self.models, "addMsg", None)

        def done(r):
            self.refresh()
            keep_status(self.models, "addMsg", self._stamp(
                "الفحص خلص" if not (r or {}).get("error") else "الفحص فشل: " + str(r.get("error"))[:80]))

        self._bg_run(lambda: api("/api/models/probe", {}, timeout=30), done, btns=(btn,),
                     busy="بفحص الموديلات… النافذة شغالة",
                     say=lambda t: keep_status(self.models, "addMsg", t))

    def run_action(self, action):
        # 70: الأمر كان بيسكت لما ينجح، فالزرار يبان كأنه مابيعملش حاجة
        said = {"start": "بدأنا التشغيل.", "pause": "التشغيل واقف مؤقتًا. تقدر تكمّل في أي وقت.",
                "resume": "التشغيل كمّل.", "stop": "المشروع اتوقف. الشغل المحفوظ زي ما هو.",
                "stopall": "كل حاجة اتوقفت. الشغل المحفوظ زي ما هو."}.get(action, "تم.")
        if not self.current_project and action != "stopall":
            self.ops.stateLbl.setText("اختار مشروع الأول")
            return
        self.ops.stateLbl.setText("جاري التنفيذ…")
        QApplication.processEvents()
        r = api("/api/run/" + action, {"Project": self.current_project}, timeout=30)
        if r is None or r.get("error"):
            # 165: السيرفر بيرجّع سبب واضح (مفيش مواصفات / موافقة / خطة)، وكان بيضيع:
            # الشاشة كانت بتكتب سطر عام وبعدها إعادة الرسم بتمسحه، فالمستخدم شاف سكوت
            # والزرار كأنه مابيعملش حاجة.
            _act = {"start": "التشغيل", "pause": "الوقف المؤقت", "resume": "الكمّل",
                    "stop": "الوقف", "stopall": "وقف كل حاجة"}.get(action, "الأمر")
            if r is None:
                # الرد نفسه ضاع: السبب اللي سجله api()، واسم الأمر بالعربي مش اسم المسار
                why = (LAST_ERROR.get("text") or "").strip() or "السيرفر مردّش بسبب واضح"
                step = next_step_for(LAST_ERROR.get("status"), why)
                msg = _act + " فشل: " + why
                if step and "الخطوة الجاية" not in why:
                    msg += " — الخطوة الجاية: " + step
            else:
                msg = fail_text(r, "/api/run/" + action, _act)
            self.ops.stateLbl.setText(msg)
            self.ops._stickyState = msg
            self.ops._stickyKeep = True
        else:
            note = str((r or {}).get("message") or (r or {}).get("note") or "").strip()
            msg = said + (" " + note if note else "")
            self.ops.stateLbl.setText(msg)
            self.ops._stickyState = msg
            self.ops._stickyKeep = False
        self._last_refresh_sig = None
        self.refresh()

    def run_file_view(self, path):
        from urllib.parse import quote
        text, err = api_text("/api/run/file?project=" + (self.current_project or "") + "&path=" + quote(path), timeout=15)
        self.ops.show_file(path, text if err is None else ("خطأ: " + str(err)), ok=err is None)

    def friend_approve(self, name, device, machine, phrase):
        if not (name and device and machine and phrase):
            self.friends.show_result(False, "كمّل الاسم والـ Device ID وبصمة الجهاز وعبارة الملكية")
            return
        r = api("/api/friends/approve", {"name": name, "device": device, "machine": machine, "phrase": phrase.split()}, timeout=15)
        # 31: api() بترجع None لما السيرفر يرفض. قبل كده كان None بيتحول {} ويتقرأ كنجاح.
        if r is None:
            self.friends.show_result(False, api_fail_text("/api/friends/approve"))
            self.refresh()
            return
        r = r or {}
        if r.get("error") or r.get("message"):
            err = r.get("error")
            self.friends.show_result(False, str(err.get("message", err)) if isinstance(err, dict) else str(r.get("message", err)))
        else:
            code = str(r.get("code") or "").strip()
            # z231: من غير كود مفيش موافقة توصل لصاحبك، فممنوع تتقال «اتوقعت».
            if not code:
                self.friends.show_result(False, "الموافقة ماتسجلتش: السيرفر مارجّعش كود للجهاز، فمفيش حاجة تتبعت لصاحبك. جرّب تاني.")
            else:
                self.friends.show_result(True, "اتوقعت. " + str(r.get("note", "")), code)
        self.refresh()

    def friend_revoke(self, device):
        from PySide6.QtWidgets import QInputDialog
        phrase, ok = QInputDialog.getText(self, "إلغاء موافقة", "اكتب عبارة الملكية (16 كلمة) للتأكيد:")
        if not ok or not phrase.strip():
            return
        r = api("/api/friends/revoke", {"device": device, "phrase": phrase.strip().split()}, timeout=15)
        if r is None:
            self.friends.show_result(False, api_fail_text("/api/friends/revoke"))
            self.refresh()
            return
        r = r or {}
        if r.get("error") or r.get("message"):
            err = r.get("error")
            self.friends.show_result(False, str(err.get("message", err)) if isinstance(err, dict) else str(r.get("message", err)))
        else:
            self.friends.show_result(True, str(r.get("ok", "اتلغت")))
        self.refresh()

    def moveEvent(self, e):
        self._last_winevent = time.monotonic()
        super().moveEvent(e)

    def resizeEvent(self, e):
        self._last_winevent = time.monotonic()
        super().resizeEvent(e)
        # 90: ده الـresizeEvent الحقيقي (فيه واحد قديم فوق مبقى ميت)، فالخطافات بتتسجل هنا
        if os.environ.get("ZAYNOX_LAYOUT_DEBUG") == "1" and not getattr(self, "_dbg_scheduled", False):
            self._dbg_scheduled = True
            QTimer.singleShot(1200, self.layout_debug)
            QTimer.singleShot(3500, self.layout_debug)
            QTimer.singleShot(1400, self._dump_nav_rows)

    def fill_proj(self, box, names):
        """49: خانة المشروع مايفضلش مستطيل فاضي. لو مفيش مشاريع بتقول السبب والعمل."""
        box.blockSignals(True)
        box.clear()
        if names:
            box.addItems(names)
            box.setToolTip("اختار المشروع اللي بتشتغل عليه")
        else:
            box.addItem("اختار مشروع")
            box.setToolTip("مفيش مشاريع لسه — اعمل مشروع من «الرئيسية»، وبعدها القايمة دي هتتفتح")
        # 67: setCurrentText بنص مش موجود بيحط الفهرس على -1، فالمستطيل يفضل فاضي
        # على ويندوز. بنضمن إن فيه عنصر ظاهر دايماً.
        if box.currentIndex() < 0 and box.count():
            box.setCurrentIndex(0)
        box.blockSignals(False)

    def refresh(self, sync=False):
        for pg in getattr(self, "pages", {}).values():
            auto_tooltips(pg)
        if not sync and time.monotonic() - getattr(self, "_last_winevent", 0) < 0.4:  # a modal drag just happened: repaint nothing, retry shortly
            QTimer.singleShot(600, self.refresh)
            return
        if self._refresh_busy:
            return
        # 170: طول ما فيه رسالة في الطريق، الرسم التقيل بيتأجل لبعد الرد. الرسم هو اللي
        # بيمسك خيط الواجهة، ولما يكون ماسكه وقت الإرسال الضغطة التانية بتستنى.
        if not sync and getattr(self, "_sending", False) and getattr(self, "_skip_render_while_sending", True):
            self._render_deferred = True
            QTimer.singleShot(700, self.refresh)
            return
        self._refresh_busy = True
        proj = self.current_project
        if sync:
            _t0 = time.monotonic()
            _data = self._fetch(proj)
            _t1 = time.monotonic()
            self._apply_refresh(_data)
            _t2 = time.monotonic()
            _fit_sections(self)
            _t3 = time.monotonic()
            logline("refresh: fetch=%dms apply=%dms fit=%dms" %
                    ((_t1 - _t0) * 1000, (_t2 - _t1) * 1000, (_t3 - _t2) * 1000))
            self._refresh_busy = False
        else:
            def work():
                data = self._fetch(proj)
                self._refresh_done.emit(data)
            threading.Thread(target=work, daemon=True).start()

    def _fetch(self, proj):
        data = {}
        data["v"] = api("/api/version")
        data["projects"] = api("/api/projects") or []
        data["msgs"] = api("/api/chat/history?project=" + proj) if proj else []
        data["spec"] = api("/api/spec/get?project=" + proj) if proj else {}
        data["ledger"] = api("/api/ledger?project=" + proj) if proj else []
        data["status"] = api("/api/status") or {}
        data["core_rules"] = api("/api/rules/get") or {}
        data["proj_rules"] = api("/api/rules/get?scope=project&project=" + proj) if proj else {}
        data["mkt_stats"] = api("/api/marketing/stats?project=" + proj) if proj else None
        data["mkt_seo"] = api("/api/marketing/seo?project=" + proj) if proj else None
        data["errs"] = api("/api/errors?project=" + proj) if proj else None
        data["lessons"] = api("/api/lessons") or []
        data["store_stats"] = api("/api/store/stats") or {}
        data["store_list"] = api("/api/store/list") or []
        data["upd"] = api("/api/update/check") or {}
        # 65: فحص الحالة الكامل (selfcheck) مش من مسار تحديث الشات: كان بيفشل 404
        # ويفضل معلّق في سطر أخطاء الشات. بيتنفذ من صفحة الحالة لما تتفتح بس.
        data["selfcheck"] = {}
        data["linux"] = api("/api/linux/status") or {}
        data["owner"] = api("/api/owner/status") or {}
        data["friends"] = api("/api/friends/list") or {}
        data["ops"] = api("/api/ops") or {}
        data["run_state"] = api("/api/run/state?project=" + proj) if proj else {}
        data["run_events"] = api("/api/run/events?project=" + proj + "&after=0") if proj else []
        data["run_files"] = api("/api/run/files?project=" + proj) if proj else []
        data["usage_today"] = api("/api/usage/today") or {}
        data["cooldowns"] = api("/api/cooldowns") or {}
        data["routing"] = api("/api/routing/recent") or {}
        data["insights"] = api("/api/insights") or {}
        data["decisions"] = api("/api/decisions") or {}
        # z245: حالة مفتاح التشفير بتتقرا مع نفس الرسم، فالسطر يظهر أول ما يبقى فيه حاجة تقال
        try:
            self.models.render_key_note(api("/api/masterkey/status") or {})
        except Exception:
            pass
        data["project"] = proj

        # 170: نفس النداءات اللي الرسم محتاجها، بتتجاب هنا على خيط الشغل مش على خيط الواجهة
        _pre = {}
        try:
            _pre["/api/d/productivity?days=14"] = api("/api/d/productivity?days=14")
        except Exception:
            pass
        try:
            _pre["/api/d/cost-estimate?days=7"] = api("/api/d/cost-estimate?days=7")
        except Exception:
            pass
        try:
            _pre["/api/lastproject"] = api("/api/lastproject")
        except Exception:
            pass
        try:
            _pre["/api/chat/history?project=" + self.current_project] = api("/api/chat/history?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/spec/get?project=" + self.current_project] = api("/api/spec/get?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/ledger?project=" + self.current_project] = api("/api/ledger?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/plan/estimate?project=" + self.current_project] = api("/api/plan/estimate?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/status"] = api("/api/status")
        except Exception:
            pass
        try:
            _pre["/api/accounts/meta"] = api("/api/accounts/meta")
        except Exception:
            pass
        try:
            _pre["/api/usage/history?days=14"] = api("/api/usage/history?days=14")
        except Exception:
            pass
        try:
            _pre["/api/models/probe"] = api("/api/models/probe")
        except Exception:
            pass
        try:
            _pre["/api/suggest"] = api("/api/suggest")
        except Exception:
            pass
        try:
            _pre["/api/access"] = api("/api/access")
        except Exception:
            pass
        try:
            _pre["/api/rules/get"] = api("/api/rules/get")
        except Exception:
            pass
        try:
            _pre["/api/rules/get?scope=project&project=" + self.current_project] = api("/api/rules/get?scope=project&project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/marketing/stats?project=" + self.current_project] = api("/api/marketing/stats?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/marketing/seo?project=" + self.current_project] = api("/api/marketing/seo?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/errors?project=" + self.current_project] = api("/api/errors?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/lessons"] = api("/api/lessons")
        except Exception:
            pass
        try:
            _pre["/api/skills"] = api("/api/skills")
        except Exception:
            pass
        try:
            _pre["/api/tools/list"] = api("/api/tools/list")
        except Exception:
            pass
        try:
            _pre["/api/installers"] = api("/api/installers")
        except Exception:
            pass
        try:
            _pre["/api/runbook"] = api("/api/runbook")
        except Exception:
            pass
        try:
            _pre["/api/docs/ar"] = api("/api/docs/ar")
        except Exception:
            pass
        try:
            _pre["/api/scorecard"] = api("/api/scorecard")
        except Exception:
            pass
        try:
            _pre["/api/store/stats"] = api("/api/store/stats")
        except Exception:
            pass
        try:
            _pre["/api/store/list"] = api("/api/store/list")
        except Exception:
            pass
        try:
            _pre["/api/update/check"] = api("/api/update/check")
        except Exception:
            pass
        try:
            _pre["/api/linux/status"] = api("/api/linux/status")
        except Exception:
            pass
        try:
            _pre["/api/settings"] = api("/api/settings")
        except Exception:
            pass
        try:
            _pre["/api/queue/status"] = api("/api/queue/status")
        except Exception:
            pass
        try:
            _pre["/api/owner/status"] = api("/api/owner/status")
        except Exception:
            pass
        try:
            _pre["/api/friends/list"] = api("/api/friends/list")
        except Exception:
            pass
        try:
            _pre["/api/ops"] = api("/api/ops")
        except Exception:
            pass
        try:
            _pre["/api/guard/status"] = api("/api/guard/status")
        except Exception:
            pass
        try:
            _pre["/api/run/state?project=" + self.current_project] = api("/api/run/state?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/run/events?project=" + self.current_project + "&after=0"] = api("/api/run/events?project=" + self.current_project + "&after=0")
        except Exception:
            pass
        try:
            _pre["/api/run/files?project=" + self.current_project] = api("/api/run/files?project=" + self.current_project)
        except Exception:
            pass
        try:
            _pre["/api/idle/config"] = api("/api/idle/config")
        except Exception:
            pass
        try:
            _pre["/api/idle/batches"] = api("/api/idle/batches")
        except Exception:
            pass
        try:
            _pre["/api/skills/library"] = api("/api/skills/library")
        except Exception:
            pass
        try:
            _pre["/api/skills/injected?limit=1"] = api("/api/skills/injected?limit=1")
        except Exception:
            pass
        try:
            _pre["/api/compress/stats"] = api("/api/compress/stats")
        except Exception:
            pass
        data["_pre"] = _pre
        return data

    def _on_refresh_data(self, data):
        """الرندر وبعده ضبط ارتفاعات الأقسام."""
        # 168: نفس قياس المسار المتزامن، لأن ده المسار اللي البرنامج بيشتغل بيه فعلاً
        _t0 = time.monotonic()
        self._apply_refresh(data)
        _t1 = time.monotonic()
        try:
            QTimer.singleShot(0, lambda: _fit_sections(self))
        except Exception:
            pass
        logline("refresh(ui): apply=%dms" % ((_t1 - _t0) * 1000))

    def _apply_refresh(self, data):

        # 170: كل نداءات السيرفر اللي كانت هنا كانت بتتنفذ على خيط الواجهة — 40 نداء،
        # منهم فحص التحديث اللي بينزل على النت. على ويندوز ده جمّد النافذة 82 ثانية بعد
        # الإرسال. البيانات بقت بتتجاب في _fetch على خيط تاني، وهنا بتتعرض بس.
        _pre = data.get("_pre") or {}

        def _X(path):
            return _pre.get(path)
        try:
            sig = json.dumps(data, sort_keys=True, default=str)
        except Exception:
            sig = None
        if sig and sig == getattr(self, "_last_refresh_sig", None):
            self._refresh_busy = False
            return  # nothing changed: do not rebuild any widget
        if sig:
            self._last_refresh_sig = sig
        self._refresh_busy = False
        v = data["v"]
        projects = data["projects"]
        online = v is not None
        version = (v or {}).get("version", "")
        self.backend_state = "online" if online else "offline"
        # المحرك بيموت لما يسلّم التبديل (وكمان في التحديث التلقائي اللي مش النافذة
        # اللي طلبته). المساعد مستني النافذة تقفل، فلو فيه قفل تبديل حديث النافذة
        # بتخرج خروج حقيقي بدل ما تفضل عايشة والتبديل يفشل بعد 60 ثانية.
        if swap_probe_active() and not swap_handed_off():
            # the helper cleared the lock: the check is over and this build is the live one
            set_swap_probe(False)
            logline("swap probe finished: this build is live now")
        if not shot_mode() and not swap_probe_active() and not online and swap_handed_off():
            if swap_helper_alive():
                exit_for_swap()
                return
            # القفل موجود والمساعد مش عايش: مفيش خروج. مرة واحدة بس على الشاشة.
            if not getattr(self, "_swapStalledSaid", False):
                self._swapStalledSaid = True
                logline("swap lock is fresh but no swap helper is running")
                try:
                    self.sett.updMsg.setText(swap_stalled_text())
                except Exception:
                    pass
        # 154: الرقم ده رقم المحرك اللي رد فعلًا، مش رقم النافذة. لما الاتنين
        # يختلفوا (محرك قديم معلّق على البورت) السطر بيقولها بصراحة بدل ما يعرض
        # محرك غيرنا على إنه بتاعنا.
        _inst = expected_version()
        if version and _inst and str(version) != str(_inst):
            self.sidebar.verLbl.setText("زينوكس — محرك مختلف (" + str(version) + ")")
        else:
            # 213: اسم البرنامج ونسخته بس — من غير أي كلمة عن المحرك أو تشغيله
            self.sidebar.verLbl.setText(("زينوكس " + str(version)) if version else "زينوكس")
        self.home.render(projects, online, version)
        self._projects_cache = projects
        try:
            self.home.render_productivity(_X("/api/d/productivity?days=14") or {})
        except Exception:
            pass
        try:
            self.home.render_cost(_X("/api/d/cost-estimate?days=7") or {})
        except Exception:
            pass
        # 37: مستخدم جديد على حساب فاضي لازم يشوف «الموديلات» من غير ما يعرف إن
        # السايدبار بيتفتح. بنعملها مرة واحدة في أول تحديث، وبعدها القرار للمستخدم.
        if not getattr(self, "_adminOpenedOnce", False):
            self._adminOpenedOnce = True
            try:
                self.sidebar.open_admin_if_empty(not projects)
            except Exception:
                pass
        names = [p.get("name", "") for p in projects]
        cur = self.chat.projBox.currentText()
        self.fill_proj(self.chat.projBox, names)
        # 198: أول ما البرنامج يفتح بيرجع على آخر مشروع اشتغلت عليه
        if not self.current_project and names:
            lp = (_X("/api/lastproject") or {}).get("project") or ""
            if lp in names:
                self.current_project = lp
        want = self.current_project if self.current_project in names else (names[0] if names else "")
        if want:
            self.chat.projBox.setCurrentText(want)
            self.current_project = want
        self.chat.projBox.blockSignals(False)
        self.fill_proj(self.spec.projBox, names)
        if want:
            self.spec.projBox.setCurrentText(want)
        self.spec.projBox.blockSignals(False)
        msgs = _X("/api/chat/history?project=" + self.current_project) if self.current_project else []
        # 171: بيت طويل = آلاف الفقاعات أول رسم. آخر 300 رسالة كفاية للعرض،
        # والقديم بيوصل من البحث.
        _msgs = list(msgs or [])
        if len(_msgs) > 300:
            _msgs = _msgs[-300:]
        self.chat.render(_msgs, online)
        spec_data = _X("/api/spec/get?project=" + self.current_project) if self.current_project else {}
        self.spec.render(spec_data or {}, self.current_project)
        self.fill_proj(self.plan.projBox, names)
        if want:
            self.plan.projBox.setCurrentText(want)
        self.plan.projBox.blockSignals(False)
        ledger = _X("/api/ledger?project=" + self.current_project) if self.current_project else []
        est = _X("/api/plan/estimate?project=" + self.current_project) if self.current_project else {}
        self.plan.render(ledger or [], est or {})
        self.chat.render_context(self.current_project, ledger or [], data.get("run_files") or [],
                                 self.gates_result is not None, len(self.gates_result or []))
        st_models = _X("/api/status") or {}
        st_models["_usage_today"] = data.get("usage_today") or {}
        _meta_all = _X("/api/accounts/meta") or {}
        st_models["_meta"] = _meta_all.get("meta") or {}
        st_models["_meta_colors"] = _meta_all.get("colors") or {}
        st_models["_cooldowns"] = data.get("cooldowns") or {}
        st_models["_usage_hist"] = _X("/api/usage/history?days=14") or {}
        _sug_items = (_X("/api/suggest") or {}).get("items") or []
        self.models.render(st_models, _X("/api/models/probe") or {}, _sug_items)
        self.home.render_suggest(_sug_items)
        self.sett.render_access(_X("/api/access") or {})
        try:
            self.sett.render_hotkey(hotkey_state_text(self.hotkey))
        except Exception:
            pass
        # R01: من غير مزود، الشات بيقولها في فقاعة واضحة
        self._no_accounts = not bool(st_models.get("accounts"))
        # 157: الفقاعة دي وعد إن الشركة بترد. لو الرد الأخير فشل، الوعد غلط،
        # فما بتتقالش في نفس اللحظة اللي الرد فيها فشل.
        _last_failed = False
        for _m in reversed(list(data.get("msgs") or [])):
            if str(_m.get("who") or "") == "company":
                _last_failed = str(_m.get("text") or "").startswith("⚠")
                break
        if st_models.get("accounts") or _last_failed:
            self.chat.clear_no_provider()
        else:
            self.chat.show_no_provider()
        for pg in (self.gates, self.rules, self.mkt, self.err, self.ops):
            self.fill_proj(pg.projBox, names)
            if want:
                pg.projBox.setCurrentText(want)
            pg.projBox.blockSignals(False)
        self.gates.render(self.gates_result or [], ran=self.gates_result is not None, running=self.gates_running)
        core_rules = _X("/api/rules/get") or {}
        proj_rules = _X("/api/rules/get?scope=project&project=" + self.current_project) if self.current_project else {}
        self.rules.render(core_rules.get("text", ""), (proj_rules or {}).get("text", ""))
        if self.current_project:
            mkt_stats = _X("/api/marketing/stats?project=" + self.current_project)
            mkt_seo = _X("/api/marketing/seo?project=" + self.current_project)
            errs = _X("/api/errors?project=" + self.current_project)
        else:
            mkt_stats, mkt_seo, errs = None, None, None
        self.mkt.render(mkt_stats, mkt_seo)
        self.err.render(errs, _X("/api/lessons") or [])
        self.kit.render(_X("/api/skills") or {}, (_X("/api/tools/list") or {}).get("tools") or [],
                        (_X("/api/installers") or {}).get("installers") or [], _X("/api/runbook") or {})
        self.docs.render(_X("/api/docs/ar") or {})
        self.score.render(_X("/api/scorecard") or {})
        self.res.render(_X("/api/store/stats") or {}, _X("/api/store/list") or [])
        self.sett.render(_X("/api/update/check") or {}, _X("/api/linux/status") or {}, _X("/api/settings") or {})
        sc = data.get("selfcheck") or {}
        if sc.get("items"):
            self._status_report = sc
        qdata = _X("/api/queue/status") or {}
        rep = dict(self._status_report or {})
        if isinstance(qdata, dict) and qdata:
            rep["queue"] = qdata
        self.status.render(rep)
        owner_status = _X("/api/owner/status") or {}
        self.friends.render(owner_status, (_X("/api/friends/list") or {}).get("friends") or [])
        ops_data = _X("/api/ops") or {}
        run_state = _X("/api/run/state?project=" + self.current_project) if self.current_project else {}
        run_events = _X("/api/run/events?project=" + self.current_project + "&after=0") if self.current_project else []
        run_files = _X("/api/run/files?project=" + self.current_project) if self.current_project else []
        # 175: نداء فشل (None) مش معناها «مفيش تشغيل». قبل كده الشاشة كانت بتعرض
        # «مستني» و«مفيش تشغيل شغال» والباك-إند ميت، فالتشغيل المقطوع كان بيبان سكوت.
        backend_down = bool(self.current_project) and run_state is None
        self.guard.render(_X("/api/guard/status") or {})
        self.ops.render(ops_data.get("ops", []), ops_data.get("now", ""), run_state or {}, run_events or [], run_files or [], data.get("routing") or {}, data.get("insights") or {}, data.get("decisions") or {}, backend_down=backend_down)
        # 149: وقت الفراغ — الدفعات المستنية والإعدادات، والمفتاح في الإعدادات من نفس المصدر
        idle_cur = _X("/api/idle/config") or {}
        self.ops.render_idle(idle_cur, _X("/api/idle/batches") or {})
        try:
            self.sett.render_idle_switch(bool((idle_cur.get("config") or {}).get("enabled")))
        except Exception:
            pass
        try:
            self.refresh_skills((_X("/api/skills/library") or {}),
                                ((_X("/api/skills/injected?limit=1") or {}).get("items") or []))
            self.refresh_compress(_X("/api/compress/stats") or {})
        except Exception:
            pass
        self.owner.render(_X("/api/owner/status") or {})
        # سطر الحالة بيرجع بعد أي إعادة رسم: النص مخزّن على الصفحة مش على اللابل
        for _pg, _attr in ((self.rules, "msg"), (self.spec, "actMsg"), (self.models, "addMsg"),
                           (self.sett, "updMsg"), (self.ops, "ghLbl"), (self.ops, "skMsg"),
                           (self.guard, "stateLbl"), (self.res, "msg")):
            keep_status(_pg, _attr)


def main():
    global PORT, BASE
    backend = None
    bp = None
    args = sys.argv[1:]
    if "--port" in args:
        PORT = args[args.index("--port") + 1]
        BASE = "http://127.0.0.1:" + PORT
    if "--backend" in args:
        bp = args[args.index("--backend") + 1]
    if not bp and getattr(sys, "frozen", False):
        exe_dir = os.path.dirname(sys.executable)
        search_dirs = [exe_dir, getattr(sys, "_MEIPASS", exe_dir)]
        for d in search_dirs:
            for cand in ("zaynox-backend.exe", "zaynox-backend"):
                p = os.path.join(d, cand)
                if os.path.exists(p):
                    bp = p
                    break
            if bp:
                break
    # وضع التصوير لازم يتعرف قبل أي حاجة بتلمس المحرك أو التبديل
    set_shot_mode(("--shot" in args) or ("--pages" in args))
    app = QApplication(sys.argv)
    fnt = QFont()
    fnt.setFamilies([_load_app_font(), "Segoe UI", "Tahoma", "Arial"])
    fnt.setPointSize(10)
    app.setFont(fnt)
    if "--audit-in-process" in args:
        # أداة فحص داخلية على العملية المجمّدة نفسها: بتشتغل بس لما الفلاج يتحدد،
        # على home منفصل، وبتكتب ملف نتايج لوحده. مسار التشغيل العادي زي ما هو.
        import zaynox_audit
        sys.exit(zaynox_audit.run(sys.modules[__name__], app, args, bp))
    set_boot_phase(True)   # لحد ما المحرك يرد: مفيش خطأ اتصال بيوصل للشاشة
    w = MainWindow()
    w.apply_theme("نهار Day")
    if "--shot" in args or "--pages" in args:
        # مسار التصوير لازم يخلص بمهلة صريحة: قبل كده أي تعليق جوه الرندر كان
        # بيسيب العملية ساكتة من غير صورة ومن غير أي رسالة، واللي بيشغّلها
        # بيستنى لمهلة برّه (120 ثانية) ومايعرفش الصفحة ولا السبب.
        _page = args[args.index("--page") + 1] if "--page" in args else ""
        _pages = [x.strip() for x in (args[args.index("--pages") + 1] if "--pages" in args else "").split(",") if x.strip()]
        _out = args[args.index("--shot") + 1] if "--shot" in args else ""
        _dir = args[args.index("--shot-dir") + 1] if "--shot-dir" in args else ""
        if _pages and not _dir:
            # مسار --shot في وضع الصفحات المتعددة = مجلد (أو ملف نستخرج مجلده)
            if _out and os.path.isdir(_out):
                _dir = _out
            elif _out:
                _dir = os.path.dirname(os.path.abspath(_out)) or "."
            else:
                _dir = os.getcwd()
        if _pages:
            _page = ",".join(_pages)
            try:
                os.makedirs(_dir, exist_ok=True)
            except Exception as e:
                sys.stderr.write("--shot: مش قادر أعمل مجلد الصور %r: %s — خروج بكود 5\n" % (_dir, e))
                sys.stderr.flush()
                shot_stop_engine()
                os._exit(5)
        try:
            _shot_to = float(os.environ.get("ZAYNOX_SHOT_TIMEOUT", "60") or 60)
        except Exception:
            _shot_to = 60.0
        if _pages:
            _shot_to = max(_shot_to, 30.0 * len(_pages))
        def _shot_hang():
            try:
                sys.stderr.write("--shot: رندر صفحة %s ما خلصش في %g ثانية (مهلة ZAYNOX_SHOT_TIMEOUT) — خروج بكود 4\n"
                                 % (_page or "?", _shot_to))
                sys.stderr.flush()
            finally:
                shot_stop_engine()
                os._exit(4)
        _wd = threading.Timer(_shot_to, _shot_hang)
        _wd.daemon = True
        _wd.start()
        try:
            res = backend_start_sync(bp, PORT)
            set_boot_phase(False)
            w.backend_state = "online" if res.get("ok") else "offline"
            if "--theme" in args:
                w.apply_theme(args[args.index("--theme") + 1])
            if "--size" in args:
                _sz = str(args[args.index("--size") + 1]).lower().split("x")
                if len(_sz) == 2:
                    w.resize(max(320, int(_sz[0])), max(240, int(_sz[1])))
            w.show()
            w.refresh(sync=True)
            # z254: وضع التصوير بيختار المشروع قبل الرسم. قبل كده كان بيصوّر صفحة
            # التشغيل فاضية لأن مفيش مشروع مختار، والكارت مابيترسمش.
            _proj = args[args.index("--project") + 1] if "--project" in args else ""
            if _proj:
                w.current_project = _proj
                w.refresh(sync=True)
            if _page == "gates" and w.current_project:
                w.run_gates()
            def _settle(n=14, delay=0.03):
                # z254: صفحة بتتفتح بأنيميشن تلاشي؛ التصوير قبل ما يخلص بيلقط
                # محتوى شفاف = صورة فاضية. بنستنى الحركة تخلص قبل أي grab.
                for _i in range(n):
                    QApplication.processEvents()
                    time.sleep(delay)
            if _page:
                w.goto(_page)
            _settle()
            # z264: --scroll bottom (وضع التصوير بس): قسم طويل جوه صفحة من السبع
            # أول شاشة منه مش فيه اللي عايزين نصوره، فبننزل لآخر الصفحة قبل اللقطة.
            _scroll = args[args.index("--scroll") + 1] if "--scroll" in args else ""
            if _scroll:
                try:
                    _wrap = w.nav_pages.get(w.page_alias.get(_page, _page)) or w.nav_pages.get(_page)
                    _sc = getattr(_wrap, "scroll", None)
                    if _sc is not None:
                        if _scroll == "bottom":
                            _sc.verticalScrollBar().setValue(_sc.verticalScrollBar().maximum())
                        elif _scroll == "hotkey":
                            _sc.ensureWidgetVisible(w.sett.hotkeyLbl, 0, 70)
                except Exception:
                    pass
                _settle()
            if _pages:
                # نداء واحد، نافذة واحدة، محرك واحد: صورة لكل صفحة
                _bad = []
                for _p in _pages:
                    w.goto(_p)
                    _settle()
                    _f = os.path.join(_dir, "page-%s.png" % _p)
                    if not w.grab().save(_f) or not os.path.exists(_f) or os.path.getsize(_f) <= 0:
                        _bad.append(_p)
                        sys.stderr.write("--shot: صفحة %s مااتصورتش (الملف %s فاضي أو مش موجود)\n" % (_p, _f))
                        continue
                    sys.stdout.write("--shot: %s -> %s (%d بايت)\n" % (_p, _f, os.path.getsize(_f)))
                sys.stdout.flush()
                sys.stderr.flush()
                if _bad:
                    sys.stderr.write("--shot: صفحات فشلت: %s — خروج بكود 5\n" % ", ".join(_bad))
                    sys.stderr.flush()
                    shot_stop_engine()
                    os._exit(5)
            else:
                ok = w.grab().save(_out)
                if not ok or not os.path.exists(_out) or os.path.getsize(_out) <= 0:
                    sys.stderr.write("--shot: صفحة %s مااتصورتش (الملف %s فاضي أو مش موجود) — خروج بكود 5\n"
                                     % (_page or "?", _out))
                    sys.stderr.flush()
                    shot_stop_engine()
                    os._exit(5)
                sys.stdout.write("--shot: %s -> %s (%d بايت)\n" % (_page or "home", _out, os.path.getsize(_out)))
                sys.stdout.flush()
        except SystemExit:
            raise
        except BaseException:
            import traceback as _tb
            _tb.print_exc()
            sys.stderr.write("--shot: فشل رندر صفحة %s — خروج بكود 5\n" % (_page or "?"))
            sys.stderr.flush()
            shot_stop_engine()
            os._exit(5)
        finally:
            _wd.cancel()
        # مفيش محرك يتساب شغال ورا أي رنة تصوير، حتى في حالة النجاح
        shot_stop_engine()
        app.quit()
        sys.exit(0)
    w.show()
    w.start_backend_async(bp)
    code = app.exec()
    shutdown_backend()
    try:
        code = int(code)
    except Exception:
        code = -1
    if code < 0:
        # كيو تي بيرجّع -1 لما حلقة الأحداث نفسها ما تقومش (plugin المنصة، أو
        # إنشاء النافذة). الخروج الساكت بكود سالب كان بيبان كأنه انهيار غامض.
        sys.stderr.write("zaynox: app.exec() رجّع %d — حلقة الأحداث ماقامتش (plugin المنصة أو إنشاء النافذة). خروج بكود 6\n" % code)
        sys.stderr.flush()
        logline("event loop failed: app.exec() returned %d" % code)
        sys.exit(6)
    sys.exit(code)


if __name__ == "__main__":
    main()
