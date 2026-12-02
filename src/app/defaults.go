package app

// Default provider list. Base URLs come from each provider's own docs; limits are
// NOT hard-coded: the gateway learns them from real responses (429 etc.).
// Everything here is editable in config/providers.json.
func defaultProviders() []Provider {
	return []Provider{
		{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "openrouter_free", CooldownSec: 60,
			Terms: "limited", TermsURL: "https://openrouter.ai/terms", TermsDate: "2025-12",
			Note: "نماذج :free فقط. الحد على الحساب كله.", Signup: "https://openrouter.ai/settings/keys",
			Steps: "سجّل بإيميلك على openrouter.ai، افتح صفحة Keys، اعمل مفتاح جديد، والصقه هنا.", Unlocks: "نسخ :free من موديلات قوية زي DeepSeek وLlama وQwen، وأي موديل مقفول بينزل عليه نسخة مجانية."},
		{ID: "nvidia", Name: "NVIDIA NIM", BaseURL: "https://integrate.api.nvidia.com/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "all", CooldownSec: 60,
			Terms: "limited", TermsURL: "https://www.nvidia.com/en-us/agreements/", TermsDate: "2025-12",
			Note: "للتجربة. تأكد من شروطهم (بيسجلوا الـ prompts).", Signup: "https://build.nvidia.com/",
			Steps: "سجّل على build.nvidia.com بحساب NVIDIA، افتح أي موديل واعمل Get API Key، والصقه هنا.", Unlocks: "مجموعة كبيرة من الموديلات الكبيرة للتجربة، منها Llama وDeepSeek وNemotron."},
		{ID: "google", Name: "Google AI Studio (Gemini)", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Enabled: true, LimitScope: "model", RotateAccounts: true, FreeFilter: "all", CooldownSec: 60,
			Terms: "limited", TermsURL: "https://ai.google.dev/gemini-api/terms", TermsDate: "2025-12",
			Note: "مجاني رسمي من جوجل. الحد لكل نموذج وعلى المشروع.", Signup: "https://aistudio.google.com/apikey",
			Steps: "افتح aistudio.google.com/apikey بحساب جوجل، اعمل Create API key، والصقه هنا.", Unlocks: "Gemini Pro وFlash مجانا رسمي من جوجل، بحدود يومية لكل موديل."},
		{ID: "cloudflare", Name: "Cloudflare Workers AI", BaseURL: "https://api.cloudflare.com/client/v4/accounts/{account_id}/ai/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "all", ExtraFields: []string{"account_id"}, CooldownSec: 300,
			Terms: "allowed", TermsURL: "https://www.cloudflare.com/service-specific-terms-application-services/", TermsDate: "2025-12",
			StaticModels: []string{}, Note: "محتاج account_id. لو قائمة النماذج فاضية ضيفها في static_models.", Signup: "https://dash.cloudflare.com/sign-up",
			Steps: "سجّل على dash.cloudflare.com، هات الـaccount ID واعمل API token بصلاحية Workers AI، والصقهم هنا.", Unlocks: "موديلات مفتوحة زي Llama وQwen بحد يومي مجاني."},
		{ID: "puter", Name: "Puter", BaseURL: "https://api.puter.com/puterai/openai/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "all", CooldownSec: 300,
			Terms: "allowed", TermsURL: "https://developer.puter.com/", TermsDate: "2025-12",
			Note: "المفتاح هو auth token من لوحة Puter. البرنامج بيستخدم المسار المجاني الرسمي تلقائي (جسر توافق مدمج)، مفيش أي إعداد إضافي.", Signup: "https://puter.com/",
			Steps: "سجّل على puter.com، افتح puter.com/dashboard#account واعمل Create token، والصقه كمفتاح هنا.", Unlocks: "وصول لموديلات GPT وClaude عن طريق الرصيد المجاني بتاع Puter."},
		{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", Enabled: true, LimitScope: "account", RotateAccounts: false, FreeFilter: "all", CooldownSec: 60,
			Terms: "limited", TermsURL: "https://groq.com/terms-of-service/", TermsDate: "2025-12",
			Note: "مجاني رسمي. التبديل بين حسابات Groq مقفول افتراضياً (إنت اللي تفعله). شروطهم بتمنع أكتر من حساب.", Signup: "https://console.groq.com/keys",
			Steps: "سجّل على console.groq.com، افتح API Keys، اعمل مفتاح، والصقه هنا.", Unlocks: "Llama وDeepSeek وQwen بسرعة عالية جدا بخطة مجانية."},
		{ID: "cerebras", Name: "Cerebras", BaseURL: "https://api.cerebras.ai/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "all", CooldownSec: 60,
			Terms: "allowed", TermsURL: "https://www.cerebras.ai/terms-of-service", TermsDate: "2025-12",
			Note: "فيه خطة مجانية. هيشتغل بس لو حسابك فيه رصيد أو limit مجاني.", Signup: "https://cloud.cerebras.ai/",
			Steps: "سجّل على cloud.cerebras.ai، اعمل API key، والصقه هنا.", Unlocks: "Llama وQwen الكبيرة بسرعة عالية بخطة مجانية."},
		{ID: "mistral", Name: "Mistral", BaseURL: "https://api.mistral.ai/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "all", CooldownSec: 60,
			Terms: "allowed", TermsURL: "https://mistral.ai/terms/", TermsDate: "2025-12",
			Note: "فيه خطة مجانية (experiment). الحد على المؤسسة.", Signup: "https://console.mistral.ai/",
			Steps: "سجّل على console.mistral.ai، فعّل الخطة المجانية (experiment)، اعمل API key، والصقه هنا.", Unlocks: "Mistral Large وCodestral بخطة تجريبية مجانية."},
		{ID: "huggingface", Name: "Hugging Face Inference Providers", BaseURL: "https://router.huggingface.co/v1", Enabled: true, LimitScope: "account", RotateAccounts: true, FreeFilter: "all", CooldownSec: 300,
			Terms: "allowed", TermsURL: "https://huggingface.co/terms-of-service", TermsDate: "2025-12",
			Note: "فيه رصيد مجاني شهري صغير. هيشتغل بس لو حسابك فيه رصيد.", Signup: "https://huggingface.co/settings/tokens",
			Steps: "سجّل على huggingface.co، افتح Settings ثم Access Tokens، اعمل token بصلاحية Inference، والصقه هنا.", Unlocks: "رصيد مجاني شهري لموديلات كتير منها Llama وQwen."},
		{ID: "github", Name: "GitHub Models", BaseURL: "https://models.github.ai/inference", Enabled: true, LimitScope: "model", RotateAccounts: false, FreeFilter: "all", CooldownSec: 300,
			Terms: "allowed", TermsURL: "https://docs.github.com/en/github-models/github-models-at-scale/prototyping-with-ai-models", TermsDate: "2025-12",
			Note: "مجاني بحساب GitHub (المفتاح = personal access token). حدود يومية لكل موديل.", Signup: "https://github.com/settings/tokens",
			Steps: "بأي حساب GitHub افتح github.com/settings/tokens، اعمل Generate new token (classic) من غير ما تعلم على أي صلاحية، والصقه كمفتاح هنا.", Unlocks: "GPT-4o وo3-mini من OpenAI وموديلات Llama وMistral الكبيرة مجانا بحدود يومية لكل موديل."},
		{ID: "custom", Name: "أي بوابة OpenAI-compatible (مثلا 9Router على جهازك)", BaseURL: "{base_url}", Enabled: true, LimitScope: "model", RotateAccounts: false, FreeFilter: "all", ExtraFields: []string{"base_url"}, CooldownSec: 60,
			Terms: "unknown",
			Note: "حط عنوان البوابة (مثلا http://localhost:20128/v1) والمفتاح. نفس مفاتيح كل المزودين: البرنامج بيعامل الموديلات اللي فيها زي أي مزود."},
		// GitHub Models: GitHub's own docs say it was fully retired on 2026-07-30, so it is NOT shipped.
	}
}

// Initial ranking guess by model-name pattern. First match wins. Phase 3 replaces this
// with real benchmark results. Unranked models (tier 0) are never used for code.
func defaultTiers() TierFile {
	return TierFile{
		Version: 3,
		Comment: "تقدير مبدئي من الأسماء بس. المرحلة ٣ هتستبدله بنتايج اختبارات فعلية. عدّل أي سطر لو شفت موديل في مكان غلط. 1 = الأقوى، 9 = ضعيف (مهام خفيفة فقط). أي موديل مش متصنف مش بيدخل الكود.",
		Rules: []TierRule{
			{Match: `(?i)(embed|rerank|whisper|tts|guard|moderation|image|vision-only|ocr|transcri|clip|asr|parakeet|riva|sora|veo|runway|dall[-_]?e|diffusion|flux|imagen|music|speech|video)`, Tier: -1},
			{Match: `(?i)(([-_/:\s]|^)(0\.5|1|2|3|4|7|8|9)b([-_:.\s]|$))|nano|-mini([-_:.\s]|$)|-lite|tiny|-small`, Tier: 9},
			{Match: `(?i)(claude[-_.\w]*(opus|sonnet)|opus|gpt-?5|gpt-?4\.1|([-_/:\s]|^)o[34](-pro)?([-_:.\s]|$)|grok-?[34]|gemini-?[23](\.\d)?-pro)`, Tier: 1},
			{Match: `(?i)(claude[-_.\w]*haiku|gemini-?[4-9][-_.\w]*(hydrogen|argon)|gpt-?4o|gemini[-_.\w]*flash|grok|glm-?[\d.]+-flash|minimax-?m[2-9]|nemotron.*(550|ultra))`, Tier: 2},
			{Match: `(?i)(kimi-?k[3-9]|deepseek-v[4-9][\d.]*-pro|glm-?([5-9]|4\.[5-9])[\d.]*([-_:]|$))`, Tier: 1},
			{Match: `(?i)(kimi-k2|deepseek-(v3|r1)|qwen3?-?(coder|max|235b|480b)|glm-?4\.?[5-9]|gpt-oss-120b|gemini-?[23](\.\d)?-pro)`, Tier: 1},
			{Match: `(?i)(llama-?3\.?[13]-?(70|405)b|qwen.*(72b|32b|30b)|gpt-oss-20b|gemini-?[23](\.\d)?-flash|mistral-(large|medium)|deepseek|devstral|codestral|nemotron.*(70|49|253)b)`, Tier: 2},
			{Match: `(?i)(llama|qwen|mistral|gemma|glm|phi|nemotron-?3\.5|laguna)`, Tier: 3},
		},
	}
}
