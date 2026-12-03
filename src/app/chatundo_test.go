package app

import "testing"

func TestStreamD_ChatUndo(t *testing.T) {
	s := &chat2Session{ID: "c1", Msgs: []chat2Msg{{Who: "user", Text: "q1"}, {Who: "assistant", Text: "a1"}, {Who: "user", Text: "q2"}, {Who: "assistant", Text: "a2"}}}
	st := &sdUndoStore{}
	if err := sdEditMsg(s, st, 1, "x"); err == nil {
		t.Fatal("assistant message cannot be edited")
	}
	if err := sdEditMsg(s, st, 9, "x"); err == nil {
		t.Fatal("range")
	}
	if err := sdEditMsg(s, st, 2, "q2 edited"); err != nil {
		t.Fatal(err)
	}
	if len(s.Msgs) != 3 || s.Msgs[2].Text != "q2 edited" {
		t.Fatalf("%+v", s.Msgs)
	}
	if err := sdUndo(s, st); err != nil || len(s.Msgs) != 4 || s.Msgs[2].Text != "q2" {
		t.Fatalf("undo: %v %+v", err, s.Msgs)
	}
	if err := sdUndo(s, st); err == nil {
		t.Fatal("nothing more to undo")
	}
	if err := sdRedo(s, st); err != nil || len(s.Msgs) != 3 || s.Msgs[2].Text != "q2 edited" {
		t.Fatalf("redo: %v", err)
	}
	if err := sdRedo(s, st); err == nil {
		t.Fatal("nothing to redo")
	}
	sdUndo(s, st)
	sdEditMsg(s, st, 0, "q1b")
	if len(st.Redo) != 0 {
		t.Fatal("a new edit clears redo")
	}
}

func TestStreamD_ChatUndoHTTP(t *testing.T) {
	g := sdTestGW(t)
	g.chat2Save(&chat2Session{ID: "abc", Msgs: []chat2Msg{{Who: "user", Text: "hi"}, {Who: "assistant", Text: "yo"}}})
	m := sdMux(g)
	c, o := sdDo(t, m, "POST", "/api/d/chat/edit", map[string]any{"id": "abc", "index": 0, "text": "hello"})
	if c != 200 || o["resend"] != "hello" || o["can_undo"] != true {
		t.Fatalf("%d %v", c, o)
	}
	s, _ := g.chat2Load("abc")
	if len(s.Msgs) != 1 || s.Msgs[0].Text != "hello" {
		t.Fatal("persisted")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/chat/undo", map[string]any{"id": "abc"}); c != 200 {
		t.Fatal("undo")
	}
	s, _ = g.chat2Load("abc")
	if len(s.Msgs) != 2 || s.Msgs[0].Text != "hi" {
		t.Fatal("undone on disk")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/chat/undo", map[string]any{"id": "zzz"}); c != 404 {
		t.Fatal("missing chat")
	}
}
