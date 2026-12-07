package app

// Social publishing layer: Facebook (Page), YouTube, Instagram and Telegram only.
// Each channel states what it needs to publish, its limits, and has a real publish
// path through the channel's own API. Posts in Arabic are generated from a project's
// name, what it does and its release link, then checked against the channel's limits
// before anything is sent. Nothing here stores a token: credentials come with the
// publish request and are used for that one call. Publishing needs "confirm": true.
// Limits and endpoints are from the platforms' public docs and can change; they are
// kept in one table (mcSpecs) so a change is a one-line edit.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type mcSpec struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Needs    []string `json:"needs"`    // credential fields the publish call needs
	Media    string   `json:"media"`    // الوسائط المطلوبة
	MaxText  int      `json:"max_text"` // main text limit (see Unit)
	Unit     string   `json:"unit"`     // chars | bytes
	MaxTitle int      `json:"max_title,omitempty"`
	MaxTags  int      `json:"max_hashtags,omitempty"`
	// OwnGuard marks a limit we set ourselves, not one the platform publishes.
	OwnGuard bool     `json:"own_guard,omitempty"`
	Notes    []string `json:"notes"`
}

var mcSpecs = []mcSpec{
	{ID: "facebook", Name: "فيسبوك (صفحة)", Needs: []string{"page_id", "access_token"}, Media: "اختياري (بوست نص مع رابط)",
		// Meta does not publish a character limit for a Page feed post (checked on
		// developers.facebook.com/docs/pages-api/posts and the Page Feed reference).
		// 63206 is our own guard so a paste of a whole document is refused early,
		// not a platform limit, and the message says so.
		MaxText: 63206, Unit: "chars", OwnGuard: true,
		Notes: []string{"التوكن لازم يكون Page access token بصلاحية pages_manage_posts", "النشر على صفحة مش على حساب شخصي", "مفيش حد حروف رسمي منشور لبوست الصفحة؛ الرقم ده حد أمان عندنا مش حد من فيسبوك"}},
	{ID: "youtube", Name: "يوتيوب", Needs: []string{"access_token"}, Media: "ملف فيديو إجباري (video_path)",
		MaxText: 5000, Unit: "bytes", MaxTitle: 100,
		Notes: []string{"التوكن OAuth بصلاحية youtube.upload", "مفيش بوست نصي على يوتيوب: النشر رفع فيديو", "العنوان لا يحتوي < أو >", "بنرفع الفيديو Private كافتراضي عندنا عشان تراجعه قبل النشر، ومش قيد من يوتيوب: المستند الرسمي بيقول الافتراضي public لو ما حددتش، وإن مشاريع API غير الموثقة مش محصورة على private", "الرفع بياكل جزء كبير من الحصة اليومية لـ API"}},
	{ID: "instagram", Name: "إنستجرام", Needs: []string{"ig_user_id", "access_token"}, Media: "صورة إجباري (image_url رابط https عام)",
		MaxText: 2200, Unit: "chars", MaxTags: 30,
		Notes: []string{"حساب Business أو Creator مربوط بصفحة فيسبوك", "صلاحية instagram_content_publish", "مفيش بوست نصي بدون صورة أو فيديو", "الروابط في الكابشن مش بتتفتح: الرابط يتحط في البايو"}},
	{ID: "telegram", Name: "تيليجرام", Needs: []string{"bot_token", "chat_id"}, Media: "اختياري",
		MaxText: 4096, Unit: "chars",
		Notes: []string{"البوت لازم يكون أدمن في القناة", "chat_id بيبقى @اسم_القناة أو رقم"}},
}

func mcSpecFor(id string) (mcSpec, bool) {
	for _, s := range mcSpecs {
		if s.ID == id {
			return s, true
		}
	}
	return mcSpec{}, false
}

// mcPost is one channel's post.
type mcPost struct {
	Title    string   `json:"title,omitempty"`
	Text     string   `json:"text"`
	Hashtags []string `json:"hashtags,omitempty"`
}

// full is the text as the channel will receive it (text plus hashtags).
func (p mcPost) full() string {
	t := p.Text
	if len(p.Hashtags) > 0 {
		t += "\n\n" + strings.Join(p.Hashtags, " ")
	}
	return t
}

func mcTag(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r == ' ' || r == '-' || r == '_' {
			continue
		}
		if r == '#' || r == '@' || strings.ContainsRune(".,;:!?()[]{}<>\"'/\\|", r) {
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return ""
	}
	return "#" + b.String()
}

func mcTrimRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// mcGenerate builds an Arabic post for every channel from the project facts.
func mcGenerate(name, what, link string) (map[string]mcPost, error) {
	name, what, link = strings.TrimSpace(name), strings.TrimSpace(what), strings.TrimSpace(link)
	if name == "" || what == "" {
		return nil, fmt.Errorf("اسم المشروع ووصف بسيط له مطلوبين")
	}
	if link != "" && !mcValidLink(link) {
		return nil, fmt.Errorf("رابط الإصدار لازم يبدأ بـ https://")
	}
	tags := []string{}
	if t := mcTag(name); t != "" {
		tags = append(tags, t)
	}
	tags = append(tags, "#برمجة", "#تطبيقات")
	out := map[string]mcPost{}
	body := fmt.Sprintf("طلّع «%s» نسخة جديدة.\n%s", name, what)
	withLink := body
	if link != "" {
		withLink += "\n\nحمّله من هنا: " + link
	}
	out["telegram"] = mcPost{Text: withLink}
	out["facebook"] = mcPost{Text: withLink, Hashtags: tags}
	igText := body
	if link != "" {
		igText += "\n\nرابط التحميل في البايو."
	}
	out["instagram"] = mcPost{Text: igText, Hashtags: tags}
	ytDesc := body
	if link != "" {
		ytDesc += "\n\nرابط التحميل: " + link
	}
	out["youtube"] = mcPost{Title: mcTrimRunes(name+": "+what, 100), Text: ytDesc, Hashtags: tags}
	for id, p := range out {
		p.Title = strings.NewReplacer("<", "", ">", "").Replace(p.Title)
		out[id] = p
	}
	return out, nil
}

func mcValidLink(l string) bool {
	u, err := url.Parse(l)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// mcCheck validates a post against the channel's limits. Empty slice = ok.
func mcCheck(channel string, p mcPost) []string {
	s, ok := mcSpecFor(channel)
	if !ok {
		return []string{"قناة غير مدعومة: " + channel + " (المدعوم: فيسبوك، يوتيوب، إنستجرام، تيليجرام)"}
	}
	var errs []string
	full := p.full()
	if strings.TrimSpace(p.Text) == "" {
		errs = append(errs, "نص البوست فاضي")
	}
	n := utf8.RuneCountInString(full)
	if s.Unit == "bytes" {
		n = len(full)
	}
	if n > s.MaxText {
		u := "حرف"
		if s.Unit == "bytes" {
			u = "بايت"
		}
		if s.OwnGuard {
			errs = append(errs, fmt.Sprintf("النص %d %s، وأكتر من %d %s مش بنبعته: ده حد أمان عندنا مش حد من %s", n, u, s.MaxText, u, s.Name))
		} else {
			errs = append(errs, fmt.Sprintf("النص %d %s وحد %s هو %d", n, u, s.Name, s.MaxText))
		}
	}
	if s.MaxTitle > 0 {
		t := strings.TrimSpace(p.Title)
		if t == "" {
			errs = append(errs, "العنوان مطلوب")
		}
		if utf8.RuneCountInString(t) > s.MaxTitle {
			errs = append(errs, fmt.Sprintf("العنوان %d حرف والحد %d", utf8.RuneCountInString(t), s.MaxTitle))
		}
		if strings.ContainsAny(t, "<>") || strings.ContainsAny(p.Text, "<>") {
			errs = append(errs, "يوتيوب مابيقبلش < أو > في العنوان أو الوصف")
		}
	}
	if s.MaxTags > 0 && len(p.Hashtags) > s.MaxTags {
		errs = append(errs, fmt.Sprintf("الهاشتاجات %d والحد %d", len(p.Hashtags), s.MaxTags)+" (إنستجرام بيرفض البوست)")
	}
	if channel == "youtube" {
		for _, h := range p.Hashtags {
			if strings.ContainsAny(h, " \t\n") {
				errs = append(errs, "هاشتاج فيه مسافة: "+h)
			}
		}
	}
	return errs
}

// mcGraphVersion is the Graph API version to call. Meta's changelog page states
// v25.0 as the latest (a November 2026 Meta post announces v27.0), so the default
// is v25.0 and an owner can override it without a rebuild.
func mcGraphVersion() string {
	if v := strings.TrimSpace(os.Getenv("COMPANYAPP_GRAPH_VERSION")); v != "" {
		return v
	}
	return "v25.0"
}

// mcEndpoints are the API base URLs; tests point them at httptest servers.
var mcEndpoints = struct{ Graph, Telegram, YouTubeUpload string }{
	Graph:         "https://graph.facebook.com/" + mcGraphVersion(),
	Telegram:      "https://api.telegram.org",
	YouTubeUpload: "https://www.googleapis.com/upload/youtube/v3/videos",
}

var mcHTTP = &http.Client{Timeout: 5 * time.Minute}

const mcMaxVideoBytes = 512 << 20

// mcCreds is what a publish call receives. It is never stored or echoed back.
type mcCreds struct {
	AccessToken string `json:"access_token"`
	PageID      string `json:"page_id"`
	IGUserID    string `json:"ig_user_id"`
	BotToken    string `json:"bot_token"`
	ChatID      string `json:"chat_id"`
}

type mcPublishReq struct {
	Channel   string  `json:"channel"`
	Post      mcPost  `json:"post"`
	Link      string  `json:"link"`
	ImageURL  string  `json:"image_url"`
	VideoPath string  `json:"video_path"`
	Creds     mcCreds `json:"credentials"`
	Confirm   bool    `json:"confirm"`
}

type mcResult struct {
	OK      bool     `json:"ok"`
	Channel string   `json:"channel"`
	ID      string   `json:"id,omitempty"`
	URL     string   `json:"url,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

func mcMissing(c mcCreds, ch string) []string {
	var m []string
	need := func(v, n string) {
		if strings.TrimSpace(v) == "" {
			m = append(m, "ناقص: "+n)
		}
	}
	switch ch {
	case "facebook":
		need(c.PageID, "page_id")
		need(c.AccessToken, "access_token")
	case "youtube":
		need(c.AccessToken, "access_token")
	case "instagram":
		need(c.IGUserID, "ig_user_id")
		need(c.AccessToken, "access_token")
	case "telegram":
		need(c.BotToken, "bot_token")
		need(c.ChatID, "chat_id")
	}
	return m
}

// mcScrub removes secrets from an error string before it leaves this file.
func mcScrub(s string, c mcCreds) string {
	for _, sec := range []string{c.AccessToken, c.BotToken} {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "***")
		}
	}
	return s
}

func mcDo(req *http.Request) (int, []byte, error) {
	resp, err := mcHTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, b, nil
}

func mcFormPost(u string, form url.Values, bearer string) (int, map[string]any, error) {
	req, err := http.NewRequest("POST", u, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	code, b, err := mcDo(req)
	if err != nil {
		return 0, nil, err
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	return code, m, nil
}

func mcAPIError(code int, m map[string]any) string {
	if e, ok := m["error"].(map[string]any); ok {
		if msg, _ := e["message"].(string); msg != "" {
			return fmt.Sprintf("المنصة رفضت (%d): %s", code, msg)
		}
	}
	if d, _ := m["description"].(string); d != "" {
		return fmt.Sprintf("المنصة رفضت (%d): %s", code, d)
	}
	return fmt.Sprintf("المنصة رفضت الطلب (%d)", code)
}

// mcPublish validates, then publishes through the channel's real API.
func mcPublish(rq mcPublishReq) mcResult {
	res := mcResult{Channel: rq.Channel}
	if errs := mcCheck(rq.Channel, rq.Post); len(errs) > 0 {
		res.Errors = errs
		return res
	}
	if miss := mcMissing(rq.Creds, rq.Channel); len(miss) > 0 {
		res.Errors = miss
		return res
	}
	c := rq.Creds
	fail := func(msg string) mcResult {
		res.Errors = []string{mcScrub(msg, c)}
		return res
	}
	text := rq.Post.full()
	switch rq.Channel {
	case "telegram":
		code, m, err := mcFormPost(mcEndpoints.Telegram+"/bot"+c.BotToken+"/sendMessage",
			url.Values{"chat_id": {c.ChatID}, "text": {text}}, "")
		if err != nil {
			return fail("تعذر الاتصال بتيليجرام: " + err.Error())
		}
		if okv, _ := m["ok"].(bool); !okv {
			return fail(mcAPIError(code, m))
		}
		if r, ok := m["result"].(map[string]any); ok {
			if id, ok := r["message_id"].(float64); ok {
				res.ID = fmt.Sprintf("%d", int64(id))
			}
		}
	case "facebook":
		f := url.Values{"message": {text}}
		if rq.Link != "" {
			if !mcValidLink(rq.Link) {
				return fail("الرابط لازم يبدأ بـ https://")
			}
			f.Set("link", rq.Link)
		}
		code, m, err := mcFormPost(mcEndpoints.Graph+"/"+url.PathEscape(c.PageID)+"/feed", f, c.AccessToken)
		if err != nil {
			return fail("تعذر الاتصال بفيسبوك: " + err.Error())
		}
		id, _ := m["id"].(string)
		if code/100 != 2 || id == "" {
			return fail(mcAPIError(code, m))
		}
		res.ID = id
		res.URL = "https://www.facebook.com/" + id
	case "instagram":
		if !mcValidLink(rq.ImageURL) {
			return fail("إنستجرام محتاج image_url برابط https عام للصورة")
		}
		code, m, err := mcFormPost(mcEndpoints.Graph+"/"+url.PathEscape(c.IGUserID)+"/media",
			url.Values{"image_url": {rq.ImageURL}, "caption": {text}}, c.AccessToken)
		if err != nil {
			return fail("تعذر الاتصال بإنستجرام: " + err.Error())
		}
		cid, _ := m["id"].(string)
		if code/100 != 2 || cid == "" {
			return fail(mcAPIError(code, m))
		}
		code, m, err = mcFormPost(mcEndpoints.Graph+"/"+url.PathEscape(c.IGUserID)+"/media_publish",
			url.Values{"creation_id": {cid}}, c.AccessToken)
		if err != nil {
			return fail("اتعمل الكونتينر بس النشر فشل: " + err.Error())
		}
		id, _ := m["id"].(string)
		if code/100 != 2 || id == "" {
			return fail(mcAPIError(code, m))
		}
		res.ID = id
	case "youtube":
		id, msg := mcYouTubeUpload(rq, text)
		if msg != "" {
			return fail(msg)
		}
		res.ID = id
		res.URL = "https://www.youtube.com/watch?v=" + id
	}
	res.OK = true
	return res
}

var mcVideoExt = map[string]bool{".mp4": true, ".mov": true, ".webm": true, ".mkv": true, ".avi": true}

// mcYouTubeUpload does the resumable upload: metadata first, then the file bytes.
func mcYouTubeUpload(rq mcPublishReq, desc string) (string, string) {
	p := rq.VideoPath
	if p == "" || !mcVideoExt[strings.ToLower(filepath.Ext(p))] {
		return "", "يوتيوب محتاج video_path لملف فيديو (mp4/mov/webm/mkv/avi)"
	}
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return "", "ملف الفيديو مش موجود"
	}
	if st.Size() == 0 || st.Size() > mcMaxVideoBytes {
		return "", "حجم الفيديو لازم يكون أكبر من صفر وأقل من 512 ميجا"
	}
	meta, _ := json.Marshal(map[string]any{
		"snippet": map[string]any{"title": strings.TrimSpace(rq.Post.Title), "description": desc, "categoryId": "28"},
		"status":  map[string]any{"privacyStatus": "private", "selfDeclaredMadeForKids": false},
	})
	req, err := http.NewRequest("POST", mcEndpoints.YouTubeUpload+"?uploadType=resumable&part=snippet,status", bytes.NewReader(meta))
	if err != nil {
		return "", err.Error()
	}
	req.Header.Set("Authorization", "Bearer "+rq.Creds.AccessToken)
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Upload-Content-Length", fmt.Sprintf("%d", st.Size()))
	req.Header.Set("X-Upload-Content-Type", "video/*")
	resp, err := mcHTTP.Do(req)
	if err != nil {
		return "", "تعذر الاتصال بيوتيوب: " + err.Error()
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode/100 != 2 || loc == "" {
		var m map[string]any
		json.Unmarshal(b, &m)
		return "", mcAPIError(resp.StatusCode, m)
	}
	f, err := os.Open(p)
	if err != nil {
		return "", "ملف الفيديو مش مقروء"
	}
	defer f.Close()
	up, err := http.NewRequest("PUT", loc, f)
	if err != nil {
		return "", err.Error()
	}
	up.ContentLength = st.Size()
	up.Header.Set("Authorization", "Bearer "+rq.Creds.AccessToken)
	up.Header.Set("Content-Type", "video/*")
	code, b, err := mcDo(up)
	if err != nil {
		return "", "رفع الفيديو فشل: " + err.Error()
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	id, _ := m["id"].(string)
	if code/100 != 2 || id == "" {
		return "", mcAPIError(code, m)
	}
	return id, ""
}

// mcTest checks a channel's credentials against the provider without posting
// anything: Telegram getMe, Facebook Page read. The secret is never echoed back.
func mcTest(channel string, c mcCreds) (bool, string) {
	if miss := mcMissing(c, channel); len(miss) > 0 {
		return false, strings.Join(miss, " — ")
	}
	switch channel {
	case "telegram":
		req, err := http.NewRequest("GET", mcEndpoints.Telegram+"/bot"+c.BotToken+"/getMe", nil)
		if err != nil {
			return false, "تعذر تجهيز الطلب"
		}
		code, body, err := mcDo(req)
		if err != nil {
			return false, "تعذر الاتصال بتيليجرام: " + mcScrub(err.Error(), c)
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		if code != 200 || m["ok"] != true {
			return false, "تيليجرام رفض التوكن: " + mcScrub(mcAPIError(code, m), c)
		}
		name := ""
		if res, ok := m["result"].(map[string]any); ok {
			if u, ok := res["username"].(string); ok && u != "" {
				name = " — @" + u
			}
		}
		return true, "الاتصال ناجح" + name
	case "facebook":
		u := mcEndpoints.Graph + "/" + url.PathEscape(c.PageID) + "?fields=name&access_token=" + url.QueryEscape(c.AccessToken)
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			return false, "تعذر تجهيز الطلب"
		}
		code, body, err := mcDo(req)
		if err != nil {
			return false, "تعذر الاتصال بفيسبوك: " + mcScrub(err.Error(), c)
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		if code != 200 {
			return false, "فيسبوك رفض التوكن: " + mcScrub(mcAPIError(code, m), c)
		}
		name := ""
		if n, ok := m["name"].(string); ok && n != "" {
			name = " — «" + n + "»"
		}
		return true, "الاتصال ناجح" + name
	}
	return false, "القناة دي مش مدعومة في الفحص"
}

func mcJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func mcRead(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Method != http.MethodPost {
		mcJSON(w, 405, map[string]string{"error": "POST بس"})
		return false
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		mcJSON(w, 400, map[string]string{"error": "الطلب مش JSON سليم"})
		return false
	}
	return true
}

// registerMktChannels adds the endpoints. Line to add in main.go's Handler():
//
//	g.registerMktChannels(mux)
func (g *Gateway) registerMktChannels(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/mktchannels", func(w http.ResponseWriter, r *http.Request) {
		mcJSON(w, 200, map[string]any{"channels": mcSpecs})
	})
	g.regAPI(mux, "/api/d/mktchannels/test", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Channel string  `json:"channel"`
			Creds   mcCreds `json:"credentials"`
		}
		if !mcRead(w, r, &in) {
			return
		}
		// لو الخانات فاضية بنستخدم المحفوظ المشفّر، من غير ما نرجّعه للواجهة
		if strings.TrimSpace(in.Creds.BotToken) == "" && strings.TrimSpace(in.Creds.AccessToken) == "" {
			in.Creds = mcStoredCreds(in.Channel)
		}
		ok, msg := mcTest(in.Channel, in.Creds)
		mcJSON(w, 200, map[string]any{"ok": ok, "message": msg})
	})
	g.regAPI(mux, "/api/d/mktchannels/state", func(w http.ResponseWriter, r *http.Request) {
		st, err := mcLoadStored()
		if err != nil {
			mcJSON(w, 200, map[string]any{"saved": map[string]bool{}, "error": err.Error()})
			return
		}
		saved := map[string]bool{}
		for _, sp := range mcSpecs {
			m := st[sp.ID]
			okAll := len(m) > 0
			for _, need := range sp.Needs {
				if strings.TrimSpace(m[need]) == "" {
					okAll = false
				}
			}
			saved[sp.ID] = okAll
		}
		mcJSON(w, 200, map[string]any{"saved": saved})
	})
	g.regAPI(mux, "/api/d/mktchannels/save", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Channel string            `json:"channel"`
			Creds   map[string]string `json:"credentials"`
		}
		if !mcRead(w, r, &in) {
			return
		}
		sp, ok := mcSpecFor(in.Channel)
		if !ok {
			mcJSON(w, 400, map[string]string{"error": "قناة غير معروفة: " + in.Channel})
			return
		}
		missing := []string{}
		for _, need := range sp.Needs {
			if strings.TrimSpace(in.Creds[need]) == "" {
				missing = append(missing, "ناقص: "+need)
			}
		}
		if len(missing) > 0 {
			mcJSON(w, 400, map[string]string{"error": strings.Join(missing, " — ")})
			return
		}
		st, err := mcLoadStored()
		if err != nil {
			st = mcStored{}
		}
		cur := st[in.Channel]
		if cur == nil {
			cur = map[string]string{}
		}
		for k, v := range in.Creds {
			cur[k] = strings.TrimSpace(v)
		}
		st[in.Channel] = cur
		if err := mcSaveStored(st); err != nil {
			mcJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		mcJSON(w, 200, map[string]any{"ok": true, "saved": true})
	})
	g.regAPI(mux, "/api/d/mktchannels/generate", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name, What, Link string }
		if !mcRead(w, r, &in) {
			return
		}
		posts, err := mcGenerate(in.Name, in.What, in.Link)
		if err != nil {
			mcJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		checks := map[string][]string{}
		for id, p := range posts {
			checks[id] = mcCheck(id, p)
		}
		mcJSON(w, 200, map[string]any{"posts": posts, "problems": checks})
	})
	g.regAPI(mux, "/api/d/mktchannels/check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Channel string `json:"channel"`
			Post    mcPost `json:"post"`
		}
		if !mcRead(w, r, &in) {
			return
		}
		errs := mcCheck(in.Channel, in.Post)
		mcJSON(w, 200, map[string]any{"ok": len(errs) == 0, "problems": errs})
	})
	g.regAPI(mux, "/api/d/mktchannels/publish", func(w http.ResponseWriter, r *http.Request) {
		var in mcPublishReq
		if !mcRead(w, r, &in) {
			return
		}
		if !in.Confirm {
			mcJSON(w, 400, map[string]string{"error": "النشر محتاج تأكيد صريح منك (confirm: true)"})
			return
		}
		// لو الواجهة مبعتتش مفاتيح، بنستخدم المحفوظ المشفّر على الجهاز
		if strings.TrimSpace(in.Creds.BotToken) == "" && strings.TrimSpace(in.Creds.AccessToken) == "" {
			in.Creds = mcStoredCreds(in.Channel)
		}
		res := mcPublish(in)
		code := 200
		if !res.OK {
			code = 422
		}
		mcJSON(w, code, res)
	})
}
