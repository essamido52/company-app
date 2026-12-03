package app

// C3: one clear git commit per finished plan milestone, never a push. Without
// git on the machine the answer is a neutral hint, not an error.

import (
	"fmt"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
)

// scGitLookPath is a variable so the test can cover the "git not installed" path.
var scGitLookPath = exec.LookPath

func scGitReady() bool {
	_, err := scGitLookPath("git")
	return err == nil
}

type scMilestoneResult struct {
	OK        bool   `json:"ok"`
	Committed bool   `json:"committed"`
	Hash      string `json:"hash,omitempty"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
}

// scMilestoneMessage is the commit subject: short and readable.
func scMilestoneMessage(milestone, detail string) string {
	m := strings.TrimSpace(milestone)
	if m == "" {
		m = "خطوة من الخطة"
	}
	msg := "نقطة خطة خلصت: " + m
	if d := strings.TrimSpace(detail); d != "" {
		r := []rune(d)
		if len(r) > 100 {
			d = string(r[:100]) + "..."
		}
		d = strings.ReplaceAll(strings.ReplaceAll(d, "\n", " "), "\r", " ")
		msg += " | " + d
	}
	return msg
}

// scMilestoneCommit commits the project folder for one finished milestone.
func scMilestoneCommit(dir, milestone, detail string) scMilestoneResult {
	if !scGitReady() {
		return scMilestoneResult{OK: true, Hint: "git مش متسطب على الجهاز. النقطة اتسجلت في الخطة بس، ولو ركبت git كل نقطة تخلص هتتسجل commit لوحدها. مفيش أي push في الحالتين."}
	}
	if err := GitInit(dir); err != nil {
		return scMilestoneResult{OK: true, Hint: "مقدرتش أجهز git للمشروع (" + redact(err.Error()) + ")، النقطة اتسجلت في الخطة بس."}
	}
	out, err := git(dir, "status", "--porcelain")
	if err != nil {
		return scMilestoneResult{OK: true, Hint: "git مش راضي يقرا المشروع (" + redact(err.Error()) + ")، النقطة اتسجلت في الخطة بس."}
	}
	if strings.TrimSpace(out) == "" {
		return scMilestoneResult{OK: true, Hint: "مفيش تغييرات جديدة في المشروع من آخر commit، فمفيش حاجة تتسجل."}
	}
	msg := scMilestoneMessage(milestone, detail)
	hash, err := GitCommit(dir, msg)
	if err != nil {
		return scMilestoneResult{OK: false, Message: "الـ commit فشل: " + redact(err.Error())}
	}
	if hash == "" {
		return scMilestoneResult{OK: true, Hint: "مفيش تغييرات جديدة في المشروع من آخر commit، فمفيش حاجة تتسجل."}
	}
	return scMilestoneResult{OK: true, Committed: true, Hash: hash, Message: "اتعمل commit للنقطة: " + msg}
}

func (g *Gateway) handleGitMilestone(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"git_installed": scGitReady(), "hint": "الـ commit بيتعمل تلقائي لما نقطة خطة تخلص. مفيش push خالص."})
		return
	}
	var in struct {
		Project   string `json:"project"`
		Milestone string `json:"milestone"`
		Detail    string `json:"detail"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	jsonOut(w, scMilestoneCommit(dir, in.Milestone, in.Detail))
}

func (g *Gateway) handleGitLog(w http.ResponseWriter, r *http.Request) {
	proj := r.URL.Query().Get("project")
	n := 20
	if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v > 0 && v <= 200 {
		n = v
	}
	if proj == "" {
		jsonOut(w, map[string]any{"git_installed": scGitReady(), "commits": []string{}, "hint": "اختار مشروع علشان تشوف الـ commits بتاعته."})
		return
	}
	dir, err := scProjectDir(g, proj)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !scGitReady() {
		jsonOut(w, map[string]any{"git_installed": false, "commits": []string{}, "hint": "git مش متسطب على الجهاز. سجل الخطة شغال عادي، والـ commits هتظهر لما git يتركب."})
		return
	}
	logs, err := GitLog(dir, n)
	if err != nil {
		jsonOut(w, map[string]any{"git_installed": true, "commits": []string{}, "hint": fmt.Sprintf("المشروع %s لسه من غير git history.", proj)})
		return
	}
	jsonOut(w, map[string]any{"git_installed": true, "project": proj, "count": len(logs), "commits": logs})
}
