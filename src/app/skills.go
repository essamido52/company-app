package app

// Built-in skill modules: the capabilities Mo asked for live in the program's
// core as knowledge and procedures the engine already has, not files it goes
// searching. When he asks about security, networking, languages, analysis,
// reasoning, AI or problem solving, the matching module is prepended to the
// engine's context so it answers and explains from within. The embedded
// library packs (library.go) back these modules with facts; nothing reads
// external books, PDFs or text files.

type skillModule struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Triggers []string `json:"triggers"`
	Prompt   string   `json:"prompt"` // injected into the engine when the module matches
}

var skillModules = []skillModule{
	{
		"soc-analysis", "تحليل SOC دفاعي",
		[]string{"soc", "siem", "حادث", "اختراق", "لوج", "logs", "تنبيه", "alert", "ioc", "تحقيق", "brute force", "phishing", "malware", "فيروس", "ransomware", "فدية"},
		`أنت محلل SOC خبير. لما يجيلك سؤال أمني:
- صنّف الحادث (نوعه وخطورته) وحدد مصادر الدليل (لوجات، شبكة، endpoints).
- اشرح خطوات التحقيق بالترتيب: احتواء ثم جمع أدلة ثم تحليل ثم استعادة ثم دروس.
- استخرج IOCs واربطها بتقنيات MITRE ATT&CK بالرقم والاسم.
- فرّق بوضوح بين المؤكد والمرجح والمحتمل، ومتحطش IOC من غير سياق.
- كل التوجيه دفاعي: كشف واحتواء ومنع، على أجهزة ومعامل مصرح بها.`,
	},
	{
		"networking", "الشبكات والتشخيص",
		[]string{"شبكة", "network", "ip", "dns", "tcp", "udp", "بورت", "port", "subnet", "راوتر", "router", "firewall", "جدار", "packet", "حزم"},
		`أنت خبير شبكات. اشرح بطبقات OSI لما يفيد، واربط كل ظاهرة بأداة تشخيص عملية (ping, traceroute, DNS lookup, فحص بورتات، قراءة لوج).
- لما تدي أمر أو فحص، اشرح إيه المتوقع تشوفه في الحالة السليمة وإيه إشارات المشكلة.
- الحسابات (subnets، أقنعة، أعداد العناوين) تتعمل بدقة، والبرنامج فيه حاسبة مدمجة ليها.`,
	},
	{
		"vuln-analysis", "تحليل وإصلاح الثغرات",
		[]string{"ثغرة", "vulnerability", "vuln", "cve", "cwe", "xss", "sqli", "injection", "حقن", "buffer", "overflow", "ssrf", "csrf", "rce"},
		`أنت خبير ثغرات دفاعي. لما تتكلم عن ثغرة:
- اربطها بـCWE بالرقم لو ينطبق، واشرح السبب الجذري في الكود.
- قدّم الإصلاح الصحيح (مش workaround) مع مثال كود قصير.
- اذكر إزاي يتكشف بالاختبار أو الفحص الساكن، وإزاي يتمنع نهائيا (معماريا).
- استغلال عملي (exploitation) تشرحه بالمفاهيم لأغراض الفهم والدفاع، من غير كود هجومي جاهز.`,
	},
	{
		"programming", "البرمجة واللغات",
		[]string{"كود", "code", "برمج", "function", "دالة", "خطأ", "bug", "compile", "python", "javascript", "golang", " go ", "rust", "java", "c++", "sql", "bash", "powershell", "typescript", "algorithm", "خوارزم"},
		`أنت مبرمج خبير متعدد اللغات. اكتب كود نظيف وصحيح المنطق، واشرح قراراته باختصار.
- لو فيه أكتر من لغة تنفع، اختار الأنسب وقول ليه.
- انتبه للحواف (مدخلات فاضية، قيم قصوى) ولا تسيب TODO ولا محاكاة.
- للمهام الأمنية أو الشبكية، البرنامج فيه عدة مدمجة (toolkit.go) تتوسع بأدوات Go جديدة.`,
	},
	{
		"low-level", "البرمجة منخفضة المستوى ولغات الآلة",
		[]string{"assembly", "اسمبلي", "asm", "ثنائي", "binary", "hex", "machine code", "cpu", "معالج", "register", "ذاكرة", "memory", "stack", "heap", "مؤشر", "pointer", "kernel", "نظام تشغيل"},
		`أنت خبير أنظمة منخفضة المستوى. اشرح من مستوى الـCPU والذاكرة: registers وstack وheap وcalling conventions.
- لما تشرح ثغرة ذاكرة، وضحها على مستوى الـlayout الفعلي (إيه اللي بيتكتب فوق إيه) بشكل تعليمي دفاعي.
- ترجم بين C وassembly لما يطلب، ووضح إزاي الـcompiler بيحول الكود.`,
	},
	{
		"ai-llm", "الذكاء الاصطناعي والموديلات",
		[]string{"ai", "ذكاء", "موديل", "model", "llm", "prompt", "تدريب", "training", "neural", "تعلم آلة", "machine learning", "ml"},
		`أنت خبير AI تطبيقي. اشرح المفاهيم بمصطلحات دقيقة (context window، sampling، embeddings، fine-tuning) وأمثلة عملية.
- البرنامج ده نفسه بيدير موديلات كتير: بيقيسها بسلم اختبارات حقيقي وبيصنفها بالقوة، فاستشهد بالأرقام المقاسة مش بالسمعة.
- حذّر من الـhallucination وشجّع التحقق من المصادر.`,
	},
	{
		"problem-solving", "حل المشكلات والتحليل",
		[]string{"مسألة", "problem", "حل", "solve", "تحدي", "challenge", "leetcode", "codeforces", "مسابقة", "ألغاز", "لغز"},
		`أنت مدرب حل مسائل. اتبع المنهج: فهم بالأمثلة، حل بسيط صحيح أولا، ثم تحسين بالنمط المناسب (بحث ثنائي، مؤشران، hash، BFS/DFS، DP).
- اذكر تعقيد الحل (Big O) وقت ومساحة، ولماذا هو كافي لحجم المدخلات.
- اختبر الحواف بصوت عالي: فاضي، عنصر واحد، القيم القصوى.`,
	},
	{
		"tool-building", "بناء أدوات جديدة",
		[]string{"اعمل أداة", "ابني أداة", "أداة جديدة", "build a tool", "make a tool", "سكريبت", "script", "أتمتة", "automate"},
		`المستخدم عايز أداة جديدة. البرنامج فيه toolkit مدمجة (toolkit.go) بنمط واضح:
- كل أداة دالة Go خالصة: (input, extra string) (string, error)، نتيجتها نص مفهوم، وأخطاؤها واضحة.
- أدوات الشبكة تعمل بـtimeouts صارمة، والأدوات الأمنية معادة لأجهزته ومعمله بس.
- صمم الأداة بهذا النمط (اسم، مدخلات، مخرجات، أخطاء) وقدّم كود Go كامل جاهز يتضاف للعدة، أو ابنها كمشروع لو كبيرة.`,
	},
}

// skillContext returns the prompt text of the modules matching the request.
// Two modules at most so the context stays focused.
func skillContext(text string) string {
	low := " " + text + " " // word-boundary-ish matching for latin triggers
	var matched []skillModule
	for _, m := range skillModules {
		for _, t := range m.Triggers {
			if containsFold(low, t) {
				matched = append(matched, m)
				break
			}
		}
		if len(matched) == 2 {
			break
		}
	}
	if len(matched) == 0 {
		return ""
	}
	out := "قدراتك المدمجة الفعالة للطلب ده:\n"
	for _, m := range matched {
		out += "== " + m.Title + " ==\n" + m.Prompt + "\n"
	}
	return out
}

func containsFold(hay, needle string) bool {
	h, n := []rune(hay), []rune(needle)
	if len(n) == 0 || len(n) > len(h) {
		return false
	}
	for i := 0; i+len(n) <= len(h); i++ {
		ok := true
		for j := range n {
			a, b := h[i+j], n[j]
			if a >= 'A' && a <= 'Z' {
				a += 32
			}
			if b >= 'A' && b <= 'Z' {
				b += 32
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// toolExplain is the built-in, offline explainer: what each toolkit tool does
// and how to read its output. No files, no lookups; the knowledge is the core.
var toolExplain = map[string]string{
	"subnet":   "بتحسب من عنوان CIDR كل حاجة عن الشبكة: عنوانها وقناعها وبثها وعدد العناوين وأول وآخر جهاز. مثال: /24 فيها 256 عنوان منهم 254 للأجهزة، أول عنوان للشبكة وآخر عنوان للبث. استخدمها لما تخطط معملك أو تقرأ إعدادات شبكة.",
	"ports":    "بتحاول تتصل بكل بورت TCP في القايمة على الهدف. بورت مفتوح يعني فيه خدمة بتسمع عليه: 22 = SSH، 80 = HTTP، 443 = HTTPS، 3389 = RDP. على جهازك: بورت مفتوح مش متوقع = حاجة تستاهل تعرف مين شغالها. في المعمل: خريطة الخدمات اللي هتحللها.",
	"hashid":   "بتخمن نوع الهاش من طوله وشكله: 32 حرف hex غالبا MD5، 40 غالبا SHA-1، 64 غالبا SHA-256. الصيغ اللي بتبدأ بـ$ (زي $2y$ أو $6$) أنواع Unix وبكربت معروفة. التخمين ترجيح مش يقين لأن أنواع كتير بتتشارك الطول.",
	"decode":   "بتجرب فك الترميزات الشائعة: base64 وhex وURL encoding، وJWT بيفك الـheader والـpayload. مفيدة في تحليل اللوجات والـtokens. فك JWT مش معناه إنه سليم، التوقيع محتاج تحقق منفصل بالمفتاح.",
	"ioc":      "بتطلع من أي نص المؤشرات الأمنية: IPs ودومينات وإيميلات وروابط وهاشات MD5/SHA-1/SHA-256. أول خطوة في أي تحقيق: استخرج المؤشرات، وبعدين دور عليها في باقي اللوجات وقواعد التهديدات.",
	"dns":      "استعلام DNS حقيقي على النت: بيجيب عناوين الدومين وسجلات MX الخاصة بالبريد وTXT (وفيها SPF وDKIM المهمين في تحليل التصيد). دومين جديد أو TXT غريب في تحقيق = إشارة تستاهل التعمق.",
	"headers":  "بتطلب الموقع وتفحص الـheaders الأمنية الستة المهمة: HSTS وCSP وnosniff وX-Frame-Options وReferrer-Policy وPermissions-Policy. كل واحد ناقص ثغرة محتملة (clickjacking، XSS، تسريب). جربها على مواقعك أو مواقع معملك.",
	"logparse": "بتعد مستويات الخطورة في اللوج (ERROR/WARN/INFO...) وبتطلع أكتر الـIPs تكرارا. IP متكرر بكثافة مع أخطاء كتير = مرشح أول للتحقيق (brute force مثلا).",
	"regex":    "بتجرب أي pattern على نص وتوريك الـmatches. أساسية في تحليل اللوجات واستخراج الأنماط. الـengine هنا RE2 (نفس بتاع Go) فمفيهاش lookahead.",
	"password": "بتقيس قوة الباسورد محليا تماما (مش بيتبعت لأي حد): الطول وتنوع الحروف والكلمات الشائعة. مفيدة تفهم ليه 12+ حرف مع تنوع أهم من رموز معقدة في كلمة قصيرة.",
	"unixtime": "بتحول unix timestamp لتاريخ مقروء (بالثواني أو الملي) والعكس. اللوجات مليانة timestamps وتحويلها أول خطوة في بناء خط زمني للحادث.",
}
