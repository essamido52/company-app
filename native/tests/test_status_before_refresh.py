"""z132: أي هاندلر بيكتب رسالة على الصفحة قبل refresh() بيمسحها الـrefresh.

الرسالة لازم تتكتب بعد إعادة البناء (keep_status). التست بيمسك أي هاندلر جديد
بيعمل كده، واللي لسه قديم مسجّل باسمه في KNOWN لحد ما يتصلح.
"""
import os
import re

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(os.path.dirname(HERE), "zaynox_native.py")

# الهاندلرات القديمة اللي لسه بتكتب الرسالة قبل refresh — لازم تقل، ماتزيدش.
KNOWN = {
    "spec_generate", "_spec_plan_done", "discover_free", "account_toggle",
    "provider_rotate", "check_all_accounts", "owner_register", "owner_unlock",
    "_on_plan_done", "upd_every", "upd_apply", "upd_rollback",
    "run_action",
}

src = open(SRC, encoding="utf-8").read()
bad = []
for block in re.split(r"\n    def ", src)[1:]:
    name = block.split("(")[0]
    if "self.refresh()" not in block:
        continue
    head = block[: block.find("self.refresh()")]
    if ".setText(" in head and "keep_status(" not in block:
        bad.append(name)

new = [b for b in bad if b not in KNOWN]
fixed = [k for k in KNOWN if k not in bad]
assert not new, "هاندلرات جديدة بتكتب الرسالة قبل refresh (هتتمسح): %s" % new
assert not fixed, "دول اتصلحوا، شيلهم من KNOWN: %s" % fixed
print("ok: مفيش هاندلر جديد بيكتب رسالة قبل refresh (%d معروف لسه)" % len(KNOWN))
print("PASS")
