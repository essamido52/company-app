package app

import (
	"os"
	"path/filepath"
	"strings"
)

const defaultCoreRules = `# القواعد الأساسية (بتتحقن في كل موديل وكل خطوة)
1. اكتب كود حقيقي شغال. ممنوع TODO أو دالة فاضية أو كود مقصوص.
2. ممنوع القيم الافتراضية الوهمية والبيانات المزيفة والـ placeholders في الكود الفعلي.
3. ممنوع المحاكاة (simulation) بدل التنفيذ الحقيقي.
4. ممنوع تجاهل الأخطاء أو إخفاؤها (except فاضي، catch فاضي، تجاهل err).
5. ممنوع كتابة مفاتيح أو كلمات سر في الكود.
6. نفّذ التعليمات بالحرف. لو مش فاهم نقطة، اسأل بدل ما تخمن.
7. ماتلخصش ملف ولا تتخطى نقطة. اشتغل على النص الكامل اللي اتدّاك.
8. ماتألفش معلومة. أي معلومة خارجية لازم تكون من مصدر موثوق ومذكور.
9. اتبع خطة المشروع ورقم النقطة. ماتعملش حاجة برا النقطة الحالية.
10. اعمل اختبار حقيقي لكل ميزة من معيار القبول في الخطة.
`

// LoadRules returns core rules (created on first run) followed by the project's own rules.
func LoadRules(root, projectDir string) (string, error) {
	corePath := filepath.Join(root, "config", "rules", "core-rules.md")
	if _, err := os.Stat(corePath); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(corePath), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(corePath, []byte(defaultCoreRules), 0o644); err != nil {
			return "", err
		}
	}
	core, err := os.ReadFile(corePath)
	if err != nil {
		return "", err
	}
	var proj []byte
	if projectDir != "" {
		proj, _ = os.ReadFile(filepath.Join(projectDir, "rules.md"))
	}
	s := "=== القواعد الأساسية (إلزامية) ===\n" + strings.TrimSpace(string(core))
	if len(strings.TrimSpace(string(proj))) > 0 {
		s += "\n\n=== قواعد المشروع (إلزامية) ===\n" + strings.TrimSpace(string(proj))
	}
	return s, nil
}

// BuildSystemPrompt injects both rule sets and only the lessons relevant to the task.
func BuildSystemPrompt(rules string, lessons []Lesson) string {
	s := rules
	if len(lessons) > 0 {
		s += "\n\n=== دروس من أخطاء سابقة (متكررش الأخطاء دي) ===\n"
		for _, l := range lessons {
			s += "- " + l.Cause
			if l.Rule != "" {
				s += " | القاعدة: " + l.Rule
			}
			if l.Fix != "" {
				s += " | الحل: " + l.Fix
			}
			s += "\n"
		}
	}
	return s
}

// ApplyRulesToRequest puts the rules in front of every chat request the gateway forwards
// when the client asks for it (header X-Inject-Rules: <project>), so every model gets them.
func injectSystem(req map[string]any, system string) {
	msgs, _ := req["messages"].([]any)
	sys := map[string]any{"role": "system", "content": system}
	req["messages"] = append([]any{sys}, msgs...)
}
