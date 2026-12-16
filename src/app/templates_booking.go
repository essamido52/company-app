package app

// z259: قالب «حجز مواعيد». خدمة صغيرة بمخزن في الذاكرة و HTTP، من غير قاعدة بيانات
// ولا أي خدمة خارجية، فالمشروع بيتبني وبيعدّي فحوصه على أي جهاز offline.
//
// الملاحظة التقنية: ملفات القالب فيها باكتيك (struct tags و JSON في الاختبارات)،
// والقوالب نفسها مكتوبة كـraw strings، فبنكتب {{BT}} ونستبدلها بباكتيك وقت البناء.

import "strings"

func bookingTemplate() scTemplate {
	bt := func(s string) string { return strings.ReplaceAll(s, "{{BT}}", "`") }
	return scTemplate{
		ID:          "booking",
		Name:        "حجز مواعيد",
		Description: "خدمة حجز مواعيد: تحجز ميعاد، تسرد المواعيد، وترفض الحجز الغلط. بتتبني وبتعدّي فحوصها من غير أي خدمة خارجية.",
		Files: map[string]string{
			"main.go": bt(`package main

// خدمة حجز مواعيد: مخزن في الذاكرة + HTTP. مفيش قاعدة بيانات ولا خدمة خارجية،
// عشان المشروع يتبني ويعدّي اختباراته على أي جهاز من غير مفاتيح.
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

// Booking: ميعاد واحد.
type Booking struct {
	ID     int    {{BT}}json:"id"{{BT}}
	Name   string {{BT}}json:"name"{{BT}}
	Slot   string {{BT}}json:"slot"{{BT}}
	People int    {{BT}}json:"people"{{BT}}
}

// Store: المخزن. القفل لأن السيرفر بيرد على أكتر من طلب في نفس الوقت.
type Store struct {
	mu      sync.Mutex
	next    int
	byID    map[int]Booking
	takenAt map[string]bool
}

func NewStore() *Store {
	return &Store{next: 1, byID: map[int]Booking{}, takenAt: map[string]bool{}}
}

// ValidateSlot: الميعاد لازم يكون بالشكل الصح ومش في الماضي.
func ValidateSlot(slot string, now time.Time) error {
	t, err := time.Parse("2006-01-02 15:04", slot)
	if err != nil {
		return fmt.Errorf("الميعاد لازم يكون بالشكل YYYY-MM-DD HH:MM")
	}
	if t.Before(now) {
		return fmt.Errorf("الميعاد في الماضي")
	}
	return nil
}

// Book: بيحجز لو الميعاد سليم وفاضي.
func (s *Store) Book(b Booking, now time.Time) (Booking, error) {
	if strings.TrimSpace(b.Name) == "" {
		return Booking{}, fmt.Errorf("الاسم مطلوب")
	}
	if b.People < 1 || b.People > 20 {
		return Booking{}, fmt.Errorf("عدد الأشخاص لازم يكون بين ١ و٢٠")
	}
	if err := ValidateSlot(b.Slot, now); err != nil {
		return Booking{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.takenAt[b.Slot] {
		return Booking{}, fmt.Errorf("الميعاد محجوز بالفعل")
	}
	b.ID = s.next
	s.next++
	s.byID[b.ID] = b
	s.takenAt[b.Slot] = true
	return b, nil
}

// List: كل المواعيد مرتّبة بالميعاد.
func (s *Store) List() []Booking {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Booking, 0, len(s.byID))
	for _, b := range s.byID {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slot < out[j].Slot })
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func newMux(store *Store, now func() time.Time) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/bookings", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			writeJSON(w, 200, store.List())
		case "POST":
			var in Booking
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, 400, map[string]string{"error": "الطلب مش JSON صالح"})
				return
			}
			b, err := store.Book(in, now())
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 201, b)
		default:
			writeJSON(w, 405, map[string]string{"error": "الطريقة مش مدعومة"})
		}
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	return mux
}

func main() {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	if _, err := strconv.Atoi(port); err != nil {
		fmt.Println("المنفذ لازم يكون رقم:", port)
		return
	}
	fmt.Println("خدمة الحجز شغالة على http://localhost:" + port + "/bookings")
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

// كل الاختبارات دي محلية: httptest + مخزن في الذاكرة. مفيش شبكة ولا مفاتيح.
func fixedNow() time.Time { return time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC) }

func TestBookAndList(t *testing.T) {
	store := NewStore()
	mux := newMux(store, fixedNow)
	body := {{BT}}{"name":"منى","slot":"2026-01-02 10:30","people":2}{{BT}}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/bookings", strings.NewReader(body)))
	if rec.Code != 201 {
		t.Fatalf("الحجز رجع %d: %s", rec.Code, rec.Body.String())
	}
	var got Booking
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != 1 || got.Name != "منى" {
		t.Fatalf("الحجز رجع غلط: %+v", got)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/bookings", nil))
	var list []Booking
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Slot != "2026-01-02 10:30" {
		t.Fatalf("السرد غلط: %+v", list)
	}
}

func TestBookingRejections(t *testing.T) {
	store := NewStore()
	mux := newMux(store, fixedNow)
	cases := []struct{ name, body string }{
		{"اسم فاضي", {{BT}}{"name":"","slot":"2026-01-02 10:30","people":2}{{BT}}},
		{"عدد غلط", {{BT}}{"name":"أحمد","slot":"2026-01-02 10:30","people":0}{{BT}}},
		{"ميعاد في الماضي", {{BT}}{"name":"أحمد","slot":"2025-12-01 10:30","people":2}{{BT}}},
		{"شكل الميعاد غلط", {{BT}}{"name":"أحمد","slot":"بكرة","people":2}{{BT}}},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/bookings", strings.NewReader(c.body)))
		if rec.Code != 400 {
			t.Fatalf("%s: المفروض 400 وطلع %d", c.name, rec.Code)
		}
	}
	ok := {{BT}}{"name":"سارة","slot":"2026-02-02 12:00","people":3}{{BT}}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/bookings", strings.NewReader(ok)))
	if rec.Code != 201 {
		t.Fatalf("الحجز السليم اترفض: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/bookings", strings.NewReader(ok)))
	if rec.Code != 400 {
		t.Fatalf("نفس الميعاد اتحجز مرتين: %d", rec.Code)
	}
}

func TestHealth(t *testing.T) {
	mux := newMux(NewStore(), fixedNow)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("الصحة غلط: %d %s", rec.Code, rec.Body.String())
	}
}
`),
			"go.mod": "module booking\n\ngo 1.21\n",
			"README.md": `# حجز مواعيد

خدمة صغيرة لحجز المواعيد، مخزن في الذاكرة، مفيش قاعدة بيانات ولا خدمة خارجية.

## التشغيل
go run .
ثم افتح http://localhost:8080/bookings

## الاختبارات
go test ./...
`,
		},
		NextSteps: []string{
			"المشروع جاهز وبيعدّي فحوصه من غير أي خدمة خارجية.",
			"شغّله: go run . ثم افتح http://localhost:8080/bookings",
			"لو عايز منفذ تاني: PORT=9090 go run .",
		},
	}
}
