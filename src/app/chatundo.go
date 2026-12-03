package app

// D9: undo/redo for a chat session: edit a user message, drop the replies after
// it, and get the text back to resend. Snapshots live in data/chat-undo/.

import (
	"errors"
	"net/http"
	"path/filepath"
	"time"
)

type sdUndoStore struct {
	Undo [][]chat2Msg `json:"undo"`
	Redo [][]chat2Msg `json:"redo"`
}

const sdUndoMax = 20

func (g *Gateway) sdUndoPath(id string) string {
	return filepath.Join(g.P.Data(), "chat-undo", filepath.Base(id)+".json")
}

func (g *Gateway) sdUndoLoad(id string) sdUndoStore {
	var s sdUndoStore
	readJSON(g.sdUndoPath(id), &s)
	return s
}

func sdCopyMsgs(m []chat2Msg) []chat2Msg { return append([]chat2Msg(nil), m...) }

func sdPush(st [][]chat2Msg, m []chat2Msg) [][]chat2Msg {
	st = append(st, sdCopyMsgs(m))
	if len(st) > sdUndoMax {
		st = st[len(st)-sdUndoMax:]
	}
	return st
}

// sdEditMsg replaces user message idx with text and cuts everything after it.
func sdEditMsg(s *chat2Session, st *sdUndoStore, idx int, text string) error {
	if idx < 0 || idx >= len(s.Msgs) {
		return errors.New("رقم الرسالة مش موجود")
	}
	if s.Msgs[idx].Who != "user" {
		return errors.New("تقدر تعدل رسائلك إنت بس")
	}
	if text == "" {
		return errors.New("النص الجديد فاضي")
	}
	st.Undo = sdPush(st.Undo, s.Msgs)
	st.Redo = nil
	s.Msgs = sdCopyMsgs(s.Msgs[:idx+1])
	s.Msgs[idx].Text = text
	s.Msgs[idx].Ts = time.Now().Format(time.RFC3339)
	return nil
}

func sdUndo(s *chat2Session, st *sdUndoStore) error {
	if len(st.Undo) == 0 {
		return errors.New("مفيش حاجة تتراجع عنها")
	}
	st.Redo = sdPush(st.Redo, s.Msgs)
	s.Msgs = st.Undo[len(st.Undo)-1]
	st.Undo = st.Undo[:len(st.Undo)-1]
	return nil
}

func sdRedo(s *chat2Session, st *sdUndoStore) error {
	if len(st.Redo) == 0 {
		return errors.New("مفيش حاجة تتعاد")
	}
	st.Undo = sdPush(st.Undo, s.Msgs)
	s.Msgs = st.Redo[len(st.Redo)-1]
	st.Redo = st.Redo[:len(st.Redo)-1]
	return nil
}

func (g *Gateway) registerChatUndo(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/chat/undo-state", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			sdHint(w, "اختار محادثة (id=)", nil)
			return
		}
		st := g.sdUndoLoad(id)
		jsonOut(w, map[string]any{"ok": true, "can_undo": len(st.Undo) > 0, "can_redo": len(st.Redo) > 0})
	})
	g.regAPI(mux, "/api/d/chat/edit", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			ID    string
			Index int
			Text  string
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		s, err := g.chat2Load(in.ID)
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		st := g.sdUndoLoad(in.ID)
		if err := sdEditMsg(s, &st, in.Index, in.Text); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		g.sdUndoSave(w, s, st, map[string]any{"resend": in.Text})
	})
	for _, op := range []string{"undo", "redo"} {
		op := op
		g.regAPI(mux, "/api/d/chat/"+op, func(w http.ResponseWriter, r *http.Request) {
			if !sdPost(w, r) {
				return
			}
			var in struct{ ID string }
			if sdDecode(r, &in) != nil {
				writeErr(w, 400, "الطلب مش JSON سليم")
				return
			}
			s, err := g.chat2Load(in.ID)
			if err != nil {
				writeErr(w, 404, err.Error())
				return
			}
			st := g.sdUndoLoad(in.ID)
			f := sdUndo
			if op == "redo" {
				f = sdRedo
			}
			if err := f(s, &st); err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			g.sdUndoSave(w, s, st, nil)
		})
	}
}

func (g *Gateway) sdUndoSave(w http.ResponseWriter, s *chat2Session, st sdUndoStore, extra map[string]any) {
	if err := g.chat2Save(s); err != nil {
		writeErr(w, 500, "مقدرتش أحفظ المحادثة")
		return
	}
	if writeJSON(g.sdUndoPath(s.ID), st) != nil {
		writeErr(w, 500, "مقدرتش أحفظ حالة التراجع")
		return
	}
	out := map[string]any{"ok": true, "messages": len(s.Msgs), "can_undo": len(st.Undo) > 0, "can_redo": len(st.Redo) > 0}
	for k, v := range extra {
		out[k] = v
	}
	jsonOut(w, out)
}
