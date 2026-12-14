package app

// z252: حارس المتغيّرات العامة.
//
// الفئة اللي ضربتنا مرتين: متغيّر عام بيتكتب وقت التشغيل وبيتقرأ من goroutine تانية.
// الحارس ده بيمشي على السورس (مش التستات) ويلاقي أي إسناد لمتغيّر عام بره لحظة
// التهيئة، ويفشل إلا لو المتغيّر في القايمة المسموحة تحت ومسجّل السبب.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// globalWritesAllowed: كل متغيّر عام مسموح يتكتب بعد التهيئة، وليه.
// أي اسم جديد هنا لازم يبقى atomic أو محمي بقفل أو بيتكتب مرة واحدة قبل أي goroutine.
var globalWritesAllowed = map[string]string{
	"toolsRoot":            "atomic.Value — بيتقرا ويكتب بأمان، وبيندا مرة واحدة من main",
	"goProgressEvery":      "atomic.Int64 — إعداد بيتغيّر في التستات",
	"goStallAfter":         "atomic.Int64 — إعداد بيتغيّر في التستات",
	"chatHintsFn":          "محمي بـchatHintsMu (setChatHints/currentChatHints)",
	"MasterKeyResetReason": "نص تشخيص بيتكتب عند فشل فك المفتاح وبيتقرا في نفس الطلب",
	"Flavor":               "ثابت وقت البناء (-ldflags)، مابيتغيّرش وقت التشغيل",
	"toolchainBase":        "عنوان تنزيل Go، بيتغيّر في التستات بس",
	"updateSrcOverride":    "بيتحدد في newGateway قبل أي goroutine، وبيتقرا بس",
	"nodeToolPath":         "نقطة حقن للتستات، مابيتغيّرش في الشغل الحقيقي",
	"restartLogDir":        "مجلد اللوج، بيتحدد مرة واحدة عند الإقلاع",
	"launchLogDir":         "مجلد اللوج، بيتحدد مرة واحدة عند الإقلاع",
	"updateSrcPinned":      "ثابت وقت البناء",
	"qualityKey":           "محمي بـqualityMu",
	"qualityAt":            "محمي بـqualityMu",
	"qualityRate":          "محمي بـqualityMu",
	"speechCache":          "محمي بـspeechMu",
}

func TestZ252NoRuntimeWritesToPackageGlobals(t *testing.T) {
	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	var offenders []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "z252_globals_guard_test.go" {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		// أسماء المتغيّرات العامة في الملف
		globals := map[string]bool{}
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, n := range vs.Names {
					if n.Name != "_" {
						globals[n.Name] = true
					}
				}
			}
		}
		// أي إسناد لمتغيّر عام جوه دالة (مش في init)
		ast.Inspect(af, func(n ast.Node) bool {
			fd, ok := n.(*ast.FuncDecl)
			if !ok || fd.Name == nil || fd.Name.Name == "init" || fd.Body == nil {
				return true
			}
			ast.Inspect(fd.Body, func(m ast.Node) bool {
				as, ok := m.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for _, lhs := range as.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok || id.Name == "_" || !globals[id.Name] {
						continue
					}
					if _, allowed := globalWritesAllowed[id.Name]; allowed {
						continue
					}
					pos := fset.Position(id.Pos())
					offenders = append(offenders, f+":"+itoa(pos.Line)+" — "+id.Name+" بيتكتب في "+fd.Name.Name)
				}
				return true
			})
			return true
		})
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("متغيّرات عامة بتتكتب وقت التشغيل (الفئة دي بتعمل race عند المستخدم):\n%s",
			strings.Join(offenders, "\n"))
	}
}

// z252: مجلد الأدوات بقى حالة على الجيت واي + إعداد واحد آمن، مش متغيّر عام بيتكتب
// مع كل جيت واي جديد.
func TestZ252ToolsDirIsPerGatewayAndSetOnce(t *testing.T) {
	g := testGW(t)
	if g.toolDir == "" {
		t.Fatal("مجلد أدوات الجيت واي مش متحدد")
	}
	if !strings.HasSuffix(filepath.ToSlash(g.toolDir), "/tools") {
		t.Fatalf("مجلد الأدوات مش جوه مجلد البيانات: %q", g.toolDir)
	}
	// قراءة متكررة من goroutines كتير: مفيش كتابة، فلازم تفضل ثابتة
	first := ToolsRootNow()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if ToolsRootNow() != first {
					t.Error("مجموع الأدوات اتغيّر في نص القراءة")
					return
				}
			}
		}()
	}
	wg.Wait()
}
