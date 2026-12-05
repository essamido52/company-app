package app

// 54, 55, 63, 64: the look is not a matter of taste in a test, but the parts that can be
// measured are measured: the colours have to be readable (contrast worked out from the hex
// values the page really has), the motion has to exist and has to stop when the system asks
// for less of it, and the logo has to be a mark with the English name larger than the Arabic
// one instead of a square with a letter in it.

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func hexLum(t *testing.T, hex string) float64 {
	t.Helper()
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		t.Fatalf("لون مش ست خانات: %q", hex)
	}
	ch := make([]float64, 3)
	for i := 0; i < 3; i++ {
		v, err := strconv.ParseInt(h[i*2:i*2+2], 16, 32)
		if err != nil {
			t.Fatalf("لون مش ست عشري: %q", hex)
		}
		c := float64(v) / 255
		if c <= 0.03928 {
			ch[i] = c / 12.92
		} else {
			ch[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*ch[0] + 0.7152*ch[1] + 0.0722*ch[2]
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := hexLum(t, a), hexLum(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func themeBlock(t *testing.T, page, name string) map[string]string {
	t.Helper()
	marker := ":root{"
	if name != "dark" {
		marker = `html[data-theme="` + name + `"]{`
	}
	i := strings.Index(page, marker)
	if i < 0 {
		t.Fatalf("مفيش ثيم %s في الصفحة", name)
	}
	rest := page[i+len(marker):]
	j := strings.Index(rest, "}")
	if j < 0 {
		t.Fatalf("ثيم %s مفتوح ومش مقفول", name)
	}
	out := map[string]string{}
	for _, part := range strings.Split(rest[:j], ";") {
		kv := strings.SplitN(strings.TrimSpace(part), ":", 2)
		if len(kv) == 2 {
			out[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	return out
}

func TestEveryThemeIsReadableNotJustPretty(t *testing.T) {
	page := uiIndex(t)
	for _, name := range []string{"dark", "light", "hc", "calm"} {
		tok := themeBlock(t, page, name)
		for _, key := range []string{"--bg", "--t", "--g", "--bl", "--card", "--b"} {
			if tok[key] == "" {
				t.Fatalf("ثيم %s ناقص %s", name, key)
			}
		}
		if c := contrast(t, tok["--t"], tok["--bg"]); c < 4.5 {
			t.Errorf("ثيم %s: تباين النص %.1f:1 وأقل من 4.5:1", name, c)
		}
		if c := contrast(t, tok["--g"], tok["--bg"]); c < 3 {
			t.Errorf("ثيم %s: الأخضر %.1f:1 وأقل من 3:1", name, c)
		}
		if c := contrast(t, tok["--bl"], tok["--bg"]); c < 3 {
			t.Errorf("ثيم %s: الأزرق %.1f:1 وأقل من 3:1", name, c)
		}
		if tok["--bg"] == tok["--g"] || tok["--g"] == tok["--bl"] {
			t.Errorf("ثيم %s: الألوان مش مميزة عن بعض", name)
		}
	}
}

func TestTheCalmThemeIsTheSecondDesignWithGreenAndBlueOnBlack(t *testing.T) {
	page := uiIndex(t)
	tok := themeBlock(t, page, "calm")
	if contrast(t, tok["--bg"], "#000000") > 1.6 {
		t.Errorf("خلفية الثيم المريح لازم تكون قريبة من السود: %s", tok["--bg"])
	}
	if !strings.Contains(page, `<option value="calm">`) {
		t.Errorf("الثيم المريح مش في اختيار الشكل")
	}
	if strings.EqualFold(tok["--t"], "#ffffff") {
		t.Errorf("نص أبيض بالكامل على أسود بيبهت العين")
	}
}

func TestTheMotionExistsAndStopsWhenTheSystemAsksForLess(t *testing.T) {
	page := uiIndex(t)
	if !strings.Contains(page, "@media (prefers-reduced-motion: reduce)") {
		t.Fatalf("مفيش احترام لطلب النظام بتقليل الحركة")
	}
	for _, want := range []string{"@keyframes pulse", "@keyframes in", ".card{transition:transform"} {
		if !strings.Contains(page, want) {
			t.Errorf("الحركة ناقصة: %s", want)
		}
	}
	block := page[strings.Index(page, "@media (prefers-reduced-motion: reduce)"):]
	if !strings.Contains(block[:120], "animation:none!important") {
		t.Errorf("البلوك لازم يقفل الأنيميشن نفسه")
	}
}

func TestTheLogoIsAMarkWithTheEnglishNameLargerThanTheArabicOne(t *testing.T) {
	page := uiIndex(t)
	i := strings.Index(page, `id="brandlogo"`)
	if i < 0 {
		t.Fatalf("مفيش لوجو في الواجهة")
	}
	end := strings.Index(page[i:], "</svg>")
	if end < 0 {
		t.Fatalf("اللوجو مش SVG مقفول")
	}
	svg := page[i : i+end]
	if !strings.Contains(svg, "<path") {
		t.Errorf("اللوجو لازم يكون شكل مرسوم مش حرف في مربع")
	}
	en := regexp.MustCompile(`font-size="(\d+)"[^>]*>Zaynox<`).FindStringSubmatch(svg)
	ar := regexp.MustCompile(`font-size="(\d+)"[^>]*>زاينوكس<`).FindStringSubmatch(svg)
	if len(en) != 2 || len(ar) != 2 {
		t.Fatalf("اللوجو لازم فيه الاسم الإنجليزي والعربي: %v %v", en, ar)
	}
	enSize, _ := strconv.Atoi(en[1])
	arSize, _ := strconv.Atoi(ar[1])
	if enSize <= arSize {
		t.Errorf("الإنجليزي (%d) لازم يكون أكبر من العربي (%d)", enSize, arSize)
	}
	if strings.Contains(page, `<div class="logo">الشركة البرمجية</div>`) {
		t.Errorf("النص القديم لسه مكان اللوجو")
	}
}
