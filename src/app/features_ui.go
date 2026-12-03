package app

// Features hub: one page inside the program that lists every feature added in the
// recent streams, says plainly whether it is connected/ready, and lets the owner
// run its read-only status call to see a real answer from the real engine.
// Nothing here is a placeholder: every card points at an endpoint that exists in
// this binary, and the button shows the endpoint's own response.
//
// The same catalog is served as JSON on /api/features so the help/docs page and
// the E2E run can read it instead of keeping a second hand-written list.

import (
	"encoding/json"
	"net/http"
)

type featureCard struct {
	Key   string   `json:"key"`
	Title string   `json:"title"`
	Desc  string   `json:"desc"`
	Group string   `json:"group"`
	Paths []string `json:"paths"` // endpoints behind the feature
	Probe string   `json:"probe"` // read-only endpoint the button calls ("" = no safe probe)
	Note  string   `json:"note"`  // honest state note shown under the title
}

type featureGroup struct {
	Name  string        `json:"name"`
	Cards []featureCard `json:"cards"`
}

// featureCatalog is the single source of truth for the hub and for /api/features.
func featureCatalog() []featureGroup {
	return []featureGroup{
		{Name: "المحرك والتشغيل", Cards: []featureCard{
			{Key: "stuck", Title: "كشف اللف في حلقة", Desc: "لما الموديل يعيد نفس المحاولة، البرنامج بيوقف ويقترح تغيير الطريقة بدل ما يحرق توكنز.", Paths: []string{"/api/stuck/check", "/api/stuck/status"}, Probe: "/api/stuck/status", Note: "متوصل في المحرك"},
			{Key: "archsplit", Title: "تقسيم الأدوار (مهندس/محرر)", Desc: "موديل قوي يخطط وموديل أرخص ينفذ، لما يكون في موديلين مسجلين.", Paths: []string{"/api/archsplit/plan", "/api/archsplit/status"}, Probe: "/api/archsplit/status", Note: "متوصل في المحرك"},
			{Key: "teamroles", Title: "أدوار الفريق", Desc: "توزيع المهام على أعضاء الفريق بأدوار واضحة قبل التشغيل.", Paths: []string{"/api/teamroles"}, Probe: "/api/teamroles", Note: "متوصل في برومبت البناء"},
			{Key: "roles", Title: "صلاحيات الدور للكتابة", Desc: "دور للقراءة بس مايقدرش يكتب ملفات، الحاجز بيشتغل قبل الكتابة الفعلية.", Paths: []string{"/api/roles", "/api/roles/check"}, Probe: "/api/roles", Note: "متوصل قبل كل كتابة"},
			{Key: "autoapprove", Title: "موافقة تلقائية", Desc: "قواعد تحدديها إنت، والكتابة اللي مطابقة ليها بتعدي من غير سؤال.", Paths: []string{"/api/autoapprove", "/api/autoapprove/check"}, Probe: "/api/autoapprove", Note: "متوصل قبل كل كتابة"},
			{Key: "triggers", Title: "مشغلات الأحداث", Desc: "لما ملف يتغير أو push يحصل، البرنامج بينفذ مهمة لوحده.", Paths: []string{"/api/triggers", "/api/triggers/fire"}, Probe: "/api/triggers", Note: "مراقب الملفات شغال"},
			{Key: "recipes", Title: "وصفات جاهزة", Desc: "خطوات محفوظة (أمر + مهمة) تتشغل بضغطة على أي مشروع.", Paths: []string{"/api/recipes", "/api/recipes/run"}, Probe: "/api/recipes", Note: "الأمر بيتسجل في سجل التشغيل"},
			{Key: "parallel", Title: "مشاريع متوازية", Desc: "أكتر من مشروع بيشتغلوا في نفس الوقت بحد أقصى تحدده.", Paths: []string{"/api/parallel/start", "/api/parallel/status"}, Probe: "/api/parallel/status", Note: "متوصل"},
		}},
		{Name: "البحث والملفات", Cards: []featureCard{
			{Key: "chatsearch", Title: "بحث في المحادثات", Desc: "بحث محلي (tf-idf) في كل محادثاتك من غير أي رفع لأي خدمة.", Paths: []string{"/api/search/chat", "/api/search/status"}, Probe: "/api/search/status", Note: "محلي بالكامل"},
			{Key: "doctext", Title: "قراءة نص الملفات", Desc: "docx / xlsx / pptx / pdf / نص: البرنامج يقرأ المحتوى ويبعته للموديل.", Paths: []string{"/api/doctext", "/api/doctext/status"}, Probe: "/api/doctext/status", Note: "pdf نص فقط، مفيش OCR"},
			{Key: "repopack", Title: "تجميع المشروع في ملف", Desc: "كل كود المشروع في ملف واحد مع احترام .gitignore، وفحص أسرار قبل التصدير.", Paths: []string{"/api/repopack", "/api/secretscan"}, Note: "محتاج مسار مشروع"},
			{Key: "semsearch", Title: "بحث دلالي", Desc: "بحث بالمعنى في ملفات المشروع مش بالكلمة الحرفية.", Paths: []string{"/api/semsearch", "/api/semsearch/reindex"}, Note: "محتاج كويري"},
			{Key: "docslookup", Title: "جلب توثيق المكتبات", Desc: "بس لما تسمح، وبيبعت اسم المكتبة بس، وبيحفظ النتيجة محليًا.", Paths: []string{"/api/docslookup"}, Note: "مقفول افتراضيًا"},
			{Key: "websearch", Title: "بحث الويب", Desc: "بحث ويب اختياري مع عرض المصادر، مقفول لحد ما تشغله.", Paths: []string{"/api/websearch", "/api/websearch/status"}, Probe: "/api/websearch/status", Note: "افتراضيًا مقفول"},
		}},
		{Name: "الجودة والفحص", Cards: []featureCard{
			{Key: "selfreview", Title: "مراجعة ذاتية", Desc: "البرنامج يراجع شغله ويقرر لو محتاج إصلاح قبل التسليم.", Paths: []string{"/api/selfreview", "/api/selfreview/history"}, Probe: "/api/selfreview/history", Note: "متوصل"},
			{Key: "evals", Title: "اختبارات جودة", Desc: "حالات اختبار محفوظة بتتقاس على الموديلات عشان تعرف الأفضل فعليًا.", Paths: []string{"/api/evals", "/api/evals/run"}, Probe: "/api/evals", Note: "متوصل"},
			{Key: "lintgate", Title: "بوابة الفحص", Desc: "الكود مايعديش لو الفحص (build/vet) فشل، والفشل بيشغل مشغل الأحداث.", Paths: []string{"/api/lintgate"}, Note: "محتاج كود"},
			{Key: "patterns", Title: "فحص الأنماط", Desc: "أنماط أخطاء معروفة في الكود مع قواعد تصلحها.", Paths: []string{"/api/patterns/scan", "/api/patterns/rules"}, Note: "محتاج مسار"},
			{Key: "structural", Title: "فحص البنية", Desc: "ملفات كبيرة، تكرار، واعتماديات مقلوبة قبل ما تتحول لمشكلة.", Paths: []string{"/api/structural"}, Note: "محتاج مسار"},
			{Key: "insights", Title: "دروس مستفادة", Desc: "كل فشل وسبب إصلاحه محفوظ كدرس يترجع للموديل بعد كده.", Paths: []string{"/api/lessons", "/api/insights"}, Probe: "/api/lessons", Note: "محلي"},
		}},
		{Name: "الحسابات والتكلفة", Cards: []featureCard{
			{Key: "accounts", Title: "حسابات ومزودين", Desc: "تضيف مفاتيحك، تفحصها، تشغلها وتقفلها، وتشوف استهلاكك.", Paths: []string{"/api/accounts/check-all", "/api/usage/today"}, Probe: "/api/usage/today", Note: "المفاتيح مشفرة محليًا"},
			{Key: "queue", Title: "طابور الطلبات", Desc: "الطلبات بتترتب وتتنفذ بالترتيب بدل ما تتزاحم.", Paths: []string{"/api/queue/status", "/api/queue/summary"}, Probe: "/api/queue/status", Note: "متوصل"},
			{Key: "bench", Title: "مقارنة الموديلات", Desc: "نفس المهمة على أكتر من موديل، ومقارنة بالنتيجة والسرعة.", Paths: []string{"/api/bench", "/api/ab/run"}, Note: "محتاج موديلات"},
			{Key: "marketing", Title: "تحليلات التسويق", Desc: "زوار الصفحات اللي البرنامج بيستضيفها، وفحص SEO حقيقي للـHTML.", Paths: []string{"/api/marketing/stats", "/api/marketing/seo"}, Probe: "/api/marketing/stats", Note: "محلي، مفيش نشر خارجي"},
		}},
		{Name: "التكامل والأمان", Cards: []featureCard{
			{Key: "github", Title: "GitHub استيراد/تصدير", Desc: "سحب مشروع من repo أو تصديره، بالتوكن بتاعك ومش بيتحفظ في الكود.", Paths: []string{"/api/github/status", "/api/github/import", "/api/github/export"}, Probe: "/api/github/status", Note: "التوكن في التخزين المشفر"},
			{Key: "owner", Title: "تسجيل المالك", Desc: "عبارة استرجاع بتتولد مرة واحدة، ومفتاحك مقفول بكلمة سر.", Paths: []string{"/api/owner/status", "/api/owner/register"}, Probe: "/api/owner/status", Note: "العبارة بتظهر مرة واحدة بس"},
			{Key: "skills", Title: "مكتبة المهارات", Desc: "مهارات بتتحقن في البرومبت حسب المهمة، مع فحص خطر قبل أي استيراد.", Paths: []string{"/api/skills/library", "/api/skills/risk-report"}, Probe: "/api/skills/library", Note: "محلي"},
			{Key: "gateway", Title: "البوابة والمفاتيح", Desc: "مفتاح بوابة محلي وتشفيره، والحالة تظهر بدون ما المفتاح يتطبع.", Paths: []string{"/api/gateway/status", "/api/gateway/key"}, Probe: "/api/gateway/status", Note: "المفتاح مايتطبعش"},
			{Key: "update", Title: "التحديث الذاتي", Desc: "فحص تحديث، تنزيل، تطبيق، ورجوع للنسخة القديمة لو حصلت مشكلة.", Paths: []string{"/api/update/check", "/api/update/rollback"}, Note: "الرجوع بيعيد تشغيل البرنامج"},
		}},
	}
}

func (g *Gateway) registerFeaturesUI(mux *http.ServeMux) {
	g.regAPI(mux, "/api/features", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ok": true, "groups": featureCatalog()})
	})
	g.regAPI(mux, "/features", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/features" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		cat, err := json.Marshal(featureCatalog())
		if err != nil {
			cat = []byte("[]")
		}
		w.Write([]byte(featuresPageHTML(string(cat))))
	})
}

// featuresPageHTML renders the hub. The catalog is passed in as JSON so the page
// has no second copy of the feature list.
func featuresPageHTML(catalogJSON string) string {
	return `<!doctype html><html lang="ar" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>كل الميزات</title>
<style>
:root{--bg:#0f1115;--card:#171a21;--line:#262b35;--txt:#e8eaf0;--dim:#9aa3b2;--ok:#2ecc71;--warn:#f0b429}
*{box-sizing:border-box}html,body{max-width:100%;overflow-x:hidden}body{margin:0;background:var(--bg);color:var(--txt);font-family:system-ui,"Segoe UI",Tahoma,sans-serif}
header{padding:18px 22px;border-bottom:1px solid var(--line);display:flex;gap:14px;align-items:baseline;flex-wrap:wrap}
h1{font-size:20px;margin:0}header p{margin:0;color:var(--dim);font-size:13px}
main{padding:18px 22px;max-width:100%;margin:0 auto}
h2{font-size:16px;margin:22px 0 10px;color:var(--dim);font-weight:600}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:12px}
.card{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:14px;display:flex;flex-direction:column;gap:8px}
.card h3{margin:0;font-size:15px}.card p{margin:0;color:var(--dim);font-size:13px;line-height:1.6}
.note{font-size:12px;color:var(--warn)}
code{background:#0b0d11;border:1px solid var(--line);border-radius:6px;padding:1px 6px;font-size:12px;color:#c8d0e0}
button{background:#232936;color:var(--txt);border:1px solid var(--line);border-radius:8px;padding:7px 12px;font-size:13px;cursor:pointer}
button:hover{background:#2c3444}button:disabled{opacity:.5;cursor:default}
.out{font-size:12px;color:var(--dim);background:#0b0d11;border:1px solid var(--line);border-radius:8px;padding:8px;max-height:140px;overflow:auto;white-space:pre-wrap;word-break:break-word;display:none}
.paths{display:flex;gap:6px;flex-wrap:wrap}
footer{padding:16px 22px;color:var(--dim);font-size:12px;border-top:1px solid var(--line);margin-top:26px}
</style></head><body>
<header><h1>كل ميزات البرنامج</h1><p>كل كارت بيخص ميزة موجودة فعلاً في البرنامج. زرار "اختبر" بينادي الـendpoint الحقيقي وبيعرض رده زي ما هو.</p></header>
<main id="root"></main>
<footer>الصفحة دي بتقرأ نفس الكتالوج اللي /api/features بيرجعه، فمفيش قائمة تانية بتتحدث لوحدها.</footer>
<script>
const CATALOG = ` + catalogJSON + `;
const root = document.getElementById("root");
for (const group of CATALOG) {
  const h = document.createElement("h2"); h.textContent = group.name; root.appendChild(h);
  const grid = document.createElement("div"); grid.className = "grid";
  for (const card of group.cards) {
    const el = document.createElement("div"); el.className = "card"; el.dataset.key = card.key;
    const t = document.createElement("h3"); t.textContent = card.title; el.appendChild(t);
    const d = document.createElement("p"); d.textContent = card.desc; el.appendChild(d);
    if (card.note) { const n = document.createElement("div"); n.className = "note"; n.textContent = card.note; el.appendChild(n); }
    const paths = document.createElement("div"); paths.className = "paths";
    for (const p of card.paths) { const c = document.createElement("code"); c.textContent = p; paths.appendChild(c); }
    el.appendChild(paths);
    if (card.probe) {
      const b = document.createElement("button"); b.textContent = "اختبر"; b.dataset.probe = card.probe;
      const out = document.createElement("div"); out.className = "out";
      b.onclick = async () => {
        b.disabled = true; out.style.display = "block"; out.textContent = "بينادي " + card.probe + " ...";
        try {
          const r = await fetch(card.probe, { headers: { "Accept": "application/json" } });
          const txt = await r.text();
          let pretty = txt;
          try { pretty = JSON.stringify(JSON.parse(txt), null, 1); } catch {}
          out.textContent = "HTTP " + r.status + "\n" + pretty.slice(0, 900);
        } catch (e) { out.textContent = "فشل الاتصال: " + e; }
        b.disabled = false;
      };
      el.appendChild(b); el.appendChild(out);
    }
    grid.appendChild(el);
  }
  root.appendChild(grid);
}
</script></body></html>`
}
