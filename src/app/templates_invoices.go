package app

// z260: قالب «فواتير». خدمة فواتير صغيرة: بنود، إجمالي، ضريبة، وتحديد مدفوع.
// كل الحساب محلي ومخزن في الذاكرة، فالمشروع بيتبني وبيعدّي فحوصه offline.

import "strings"

func invoicesTemplate() scTemplate {
	bt := func(s string) string { return strings.ReplaceAll(s, "{{BT}}", "`") }
	return scTemplate{
		ID:          "invoices",
		Name:        "فواتير",
		Description: "خدمة فواتير: بنود وكميات وأسعار، إجمالي وضريبة، وتحديد الفاتورة مدفوعة. من غير قاعدة بيانات ولا خدمة خارجية.",
		Files: map[string]string{
			"main.go": bt(`package main

// خدمة فواتير: مخزن في الذاكرة + HTTP. الحساب كله محلي.
import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Item: بند في الفاتورة.
type Item struct {
	Title string  {{BT}}json:"title"{{BT}}
	Qty   int     {{BT}}json:"qty"{{BT}}
	Price float64 {{BT}}json:"price"{{BT}}
}

// Invoice: فاتورة كاملة.
type Invoice struct {
	ID      int     {{BT}}json:"id"{{BT}}
	Client  string  {{BT}}json:"client"{{BT}}
	Items   []Item  {{BT}}json:"items"{{BT}}
	TaxRate float64 {{BT}}json:"tax_rate"{{BT}}
	Total   float64 {{BT}}json:"total"{{BT}}
	Tax     float64 {{BT}}json:"tax"{{BT}}
	Grand   float64 {{BT}}json:"grand"{{BT}}
	Paid    bool    {{BT}}json:"paid"{{BT}}
	Created string  {{BT}}json:"created"{{BT}}
}

// Round2: بنقرّب للقرشين، عشان الفلوس ماتطلعش 1.9999999.
func Round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// Compute: إجمالي البنود + الضريبة + الإجمالي النهائي. بيرجّع خطأ لو فيه بند غلط.
func Compute(items []Item, taxRate float64) (total, tax, grand float64, err error) {
	if len(items) == 0 {
		return 0, 0, 0, fmt.Errorf("الفاتورة لازم يكون فيها بند واحد على الأقل")
	}
	if taxRate < 0 || taxRate > 100 {
		return 0, 0, 0, fmt.Errorf("نسبة الضريبة لازم تكون بين ٠ و١٠٠")
	}
	for _, it := range items {
		if strings.TrimSpace(it.Title) == "" {
			return 0, 0, 0, fmt.Errorf("كل بند لازم يكون ليه اسم")
		}
		if it.Qty < 1 {
			return 0, 0, 0, fmt.Errorf("الكمية لازم تكون ١ على الأقل")
		}
		if it.Price < 0 {
			return 0, 0, 0, fmt.Errorf("السعر مابيكونش سالب")
		}
		total += float64(it.Qty) * it.Price
	}
	total = Round2(total)
	tax = Round2(total * taxRate / 100)
	grand = Round2(total + tax)
	return total, tax, grand, nil
}

// Store: المخزن.
type Store struct {
	mu   sync.Mutex
	next int
	byID map[int]Invoice
}

func NewStore() *Store { return &Store{next: 1, byID: map[int]Invoice{}} }

// Create: بيحسب وبيخزّن.
func (s *Store) Create(in Invoice, now time.Time) (Invoice, error) {
	if strings.TrimSpace(in.Client) == "" {
		return Invoice{}, fmt.Errorf("اسم العميل مطلوب")
	}
	total, tax, grand, err := Compute(in.Items, in.TaxRate)
	if err != nil {
		return Invoice{}, err
	}
	in.Total, in.Tax, in.Grand = total, tax, grand
	in.Created = now.Format("2006-01-02")
	s.mu.Lock()
	defer s.mu.Unlock()
	in.ID = s.next
	s.next++
	s.byID[in.ID] = in
	return in, nil
}

// MarkPaid: بيعلم الفاتورة مدفوعة.
func (s *Store) MarkPaid(id int) (Invoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, ok := s.byID[id]
	if !ok {
		return Invoice{}, fmt.Errorf("مفيش فاتورة بالرقم ده")
	}
	in.Paid = true
	s.byID[id] = in
	return in, nil
}

// List: كل الفواتير بالرقم.
func (s *Store) List() []Invoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Invoice, 0, len(s.byID))
	for _, in := range s.byID {
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func newMux(store *Store, now func() time.Time) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/invoices", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			writeJSON(w, 200, store.List())
		case "POST":
			var in Invoice
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, 400, map[string]string{"error": "الطلب مش JSON صالح"})
				return
			}
			saved, err := store.Create(in, now())
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 201, saved)
		default:
			writeJSON(w, 405, map[string]string{"error": "الطريقة مش مدعومة"})
		}
	})
	mux.HandleFunc("/invoices/paid", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeJSON(w, 405, map[string]string{"error": "POST only"})
			return
		}
		id, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("id")))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": "رقم الفاتورة مطلوب"})
			return
		}
		in, err := store.MarkPaid(id)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, in)
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	return mux
}

func main() {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8081"
	}
	if _, err := strconv.Atoi(port); err != nil {
		fmt.Println("المنفذ لازم يكون رقم:", port)
		return
	}
	fmt.Println("خدمة الفواتير شغالة على http://localhost:" + port + "/invoices")
	if err := http.ListenAndServe(":"+port, newMux(NewStore(), time.Now)); err != nil {
		fmt.Println("السيرفر وقف:", err)
	}
}
`),
			"main_test.go": bt(`package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fixedNow() time.Time { return time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC) }

func TestComputeTotalAndTax(t *testing.T) {
	items := []Item{{Title: "تصميم", Qty: 2, Price: 100}, {Title: "طباعة", Qty: 1, Price: 50.5}}
	total, tax, grand, err := Compute(items, 14)
	if err != nil {
		t.Fatal(err)
	}
	if total != 250.5 {
		t.Fatalf("الإجمالي = %v، المتوقع 250.5", total)
	}
	if tax != 35.07 {
		t.Fatalf("الضريبة = %v، المتوقع 35.07", tax)
	}
	if grand != 285.57 {
		t.Fatalf("الإجمالي النهائي = %v، المتوقع 285.57", grand)
	}
}

func TestComputeRejectsBadInput(t *testing.T) {
	cases := []struct {
		name  string
		items []Item
		tax   float64
	}{
		{"من غير بنود", nil, 14},
		{"ضريبة غلط", []Item{{Title: "x", Qty: 1, Price: 1}}, 140},
		{"بند من غير اسم", []Item{{Title: " ", Qty: 1, Price: 1}}, 14},
		{"كمية صفر", []Item{{Title: "x", Qty: 0, Price: 1}}, 14},
		{"سعر سالب", []Item{{Title: "x", Qty: 1, Price: -1}}, 14},
	}
	for _, c := range cases {
		if _, _, _, err := Compute(c.items, c.tax); err == nil {
			t.Fatalf("%s: المفروض يترفض", c.name)
		}
	}
}

func TestCreateAndMarkPaid(t *testing.T) {
	store := NewStore()
	mux := newMux(store, fixedNow)
	body := {{BT}}{"client":"شركة النور","tax_rate":14,"items":[{"title":"تصميم","qty":2,"price":100}]}{{BT}}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/invoices", strings.NewReader(body)))
	if rec.Code != 201 {
		t.Fatalf("الإنشاء رجع %d: %s", rec.Code, rec.Body.String())
	}
	var inv Invoice
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatal(err)
	}
	if inv.ID != 1 || inv.Grand != 228 {
		t.Fatalf("الفاتورة غلط: %+v", inv)
	}
	if inv.Paid {
		t.Fatal("فاتورة جديدة مش مدفوعة")
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/invoices/paid?id=1", nil))
	if rec.Code != 200 {
		t.Fatalf("تحديد مدفوعة رجع %d: %s", rec.Code, rec.Body.String())
	}
	var paid Invoice
	if err := json.Unmarshal(rec.Body.Bytes(), &paid); err != nil {
		t.Fatal(err)
	}
	if !paid.Paid {
		t.Fatalf("الفاتورة ماتعلمتش مدفوعة: %+v", paid)
	}
	// رقم مش موجود
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/invoices/paid?id=99", nil))
	if rec.Code != 404 {
		t.Fatalf("رقم مش موجود المفروض 404 وطلع %d", rec.Code)
	}
}

func TestListAndHealth(t *testing.T) {
	store := NewStore()
	mux := newMux(store, fixedNow)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/invoices", nil))
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("السرد الفاضي المفروض [] وطلع %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("الصحة غلط: %d %s", rec.Code, rec.Body.String())
	}
}
`),
			"go.mod": "module invoices\n\ngo 1.21\n",
			"README.md": `# فواتير

خدمة فواتير صغيرة: بنود وكميات وأسعار، إجمالي وضريبة، وتحديد مدفوعة.
مخزن في الذاكرة، مفيش قاعدة بيانات ولا خدمة خارجية.

## التشغيل
go run .
ثم افتح http://localhost:8081/invoices

## الاختبارات
go test ./...
`,
		},
		NextSteps: []string{
			"المشروع جاهز وبيعدّي فحوصه من غير أي خدمة خارجية.",
			"شغّله: go run . ثم افتح http://localhost:8081/invoices",
			"عايز ترشّح الفواتير لبرنامج محاسبة؟ الخطوة دي بعد ما تجرّب الخدمة، ومش شرط لتشغيلها.",
		},
	}
}
