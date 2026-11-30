package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := OpenStore(filepath.Join(t.TempDir(), "messages.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

var base = time.Date(2026, 11, 28, 10, 0, 0, 0, time.Local) // a Saturday

func seed(t *testing.T, st *Store) {
	t.Helper()
	msgs := []Msg{
		{ID: "1", Time: base, SenderName: "Asha", Kind: "text", Text: "Shall we order pizza on Saturday?"},
		{ID: "2", Time: base.Add(1 * time.Minute), SenderName: "Ravi", Kind: "text", Text: "Yes pizza from Dominos", ReplyTo: "1"},
		{ID: "3", Time: base.Add(2 * time.Minute), SenderName: "Meera", Kind: "photo", Text: "menu"},
		{ID: "4", Time: base.Add(24 * time.Hour), SenderName: "Asha", Kind: "text", Text: "Trip budget is 5000 per person"},
		{ID: "5", Time: base.Add(25 * time.Hour), SenderName: "Ravi", Kind: "text", Text: "100% agreed_ok"},
	}
	for _, m := range msgs {
		if isNew, err := st.Save(m); err != nil || !isNew {
			t.Fatalf("save %s: new=%v err=%v", m.ID, isNew, err)
		}
	}
}

func TestStoreSaveEditDelete(t *testing.T) {
	st := testStore(t)
	seed(t, st)

	if isNew, err := st.Save(Msg{ID: "1", Time: base, Text: "duplicate"}); err != nil || isNew {
		t.Fatalf("duplicate save should be ignored: new=%v err=%v", isNew, err)
	}
	if err := st.Edit("4", "Trip budget is 6000 per person"); err != nil {
		t.Fatal(err)
	}
	if err := st.Delete("3"); err != nil {
		t.Fatal(err)
	}
	ms, total, err := st.Find(Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || len(ms) != 4 {
		t.Fatalf("want 4 messages after delete, got total=%d len=%d", total, len(ms))
	}
	for i := 1; i < len(ms); i++ {
		if ms[i].Time.Before(ms[i-1].Time) {
			t.Fatal("results are not in time order")
		}
	}
	for _, m := range ms {
		if m.ID == "1" && m.Text != "Shall we order pizza on Saturday?" {
			t.Fatalf("duplicate save overwrote text: %q", m.Text)
		}
		if m.ID == "4" && (!m.Edited || !strings.Contains(m.Text, "6000")) {
			t.Fatalf("edit not applied: %+v", m)
		}
		if m.ID == "2" && (m.ReplyName != "Asha" || !strings.Contains(m.ReplyText, "pizza")) {
			t.Fatalf("reply not joined: %+v", m)
		}
	}
	stats, err := st.Stats()
	if err != nil || stats.Count != 4 {
		t.Fatalf("stats: %+v %v", stats, err)
	}
}

func TestStoreFind(t *testing.T) {
	st := testStore(t)
	seed(t, st)

	// any-word match, best match first, then limited
	ms, total, err := st.Find(Query{Words: []string{"pizza", "saturday"}, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(ms) != 1 || ms[0].ID != "1" {
		t.Fatalf("ranking: total=%d ms=%+v", total, ms)
	}
	// case-insensitive
	if _, total, _ := st.Find(Query{Words: []string{"PIZZA"}, Limit: 10}); total != 2 {
		t.Fatalf("case-insensitive search found %d", total)
	}
	// sender filter
	if _, total, _ := st.Find(Query{Sender: "rav", Limit: 10}); total != 2 {
		t.Fatalf("sender filter found %d", total)
	}
	// date range: only the first day
	ms, total, _ = st.Find(Query{Since: base.Add(-time.Hour), Until: base.Add(time.Hour), Limit: 10})
	if total != 3 {
		t.Fatalf("date range found %d", total)
	}
	// LIKE wildcards in user input are literal
	if _, total, _ := st.Find(Query{Words: []string{"100%"}, Limit: 10}); total != 1 {
		t.Fatalf("literal %% search found %d", total)
	}
	if _, total, _ := st.Find(Query{Words: []string{"d_ok"}, Limit: 10}); total != 1 {
		t.Fatalf("literal _ search found %d", total)
	}
	if _, total, _ := st.Find(Query{Words: []string{"zzz"}, Limit: 10}); total != 0 {
		t.Fatalf("no-match search found %d", total)
	}
	// without words: newest are kept when limited
	ms, total, _ = st.Find(Query{Limit: 2})
	if total != 5 || len(ms) != 2 || ms[0].ID != "4" || ms[1].ID != "5" {
		t.Fatalf("newest-first limit: total=%d ms=%+v", total, ms)
	}
}

func TestDescribe(t *testing.T) {
	cases := []struct {
		msg        *waE2E.Message
		kind, text string
	}{
		{&waE2E.Message{Conversation: proto.String("hi")}, "text", "hi"},
		{&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("link https://x")}}, "text", "link https://x"},
		{&waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("look")}}, "photo", "look"},
		{&waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true)}}, "voice note", ""},
		{&waE2E.Message{PollCreationMessageV3: &waE2E.PollCreationMessage{Name: proto.String("Where?"),
			Options: []*waE2E.PollCreationMessage_Option{{OptionName: proto.String("Goa")}, {OptionName: proto.String("Ooty")}}}},
			"poll", "Where? — options: Goa / Ooty"},
		{&waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("👍")}}, "", ""},
		{nil, "", ""},
	}
	for i, c := range cases {
		kind, text := describe(c.msg)
		if kind != c.kind || text != c.text {
			t.Errorf("case %d: got (%q, %q), want (%q, %q)", i, kind, text, c.kind, c.text)
		}
	}
	reply := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("yes"),
		ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("ABC")}}}
	if got := replyTo(reply); got != "ABC" {
		t.Errorf("replyTo = %q", got)
	}
	if got := replyTo(&waE2E.Message{Conversation: proto.String("x")}); got != "" {
		t.Errorf("replyTo on plain text = %q", got)
	}
}

func TestParseLocalTime(t *testing.T) {
	d, err := parseLocalTime("2026-11-28", false)
	if err != nil || !d.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, time.Local)) {
		t.Fatalf("start of day: %v %v", d, err)
	}
	d, err = parseLocalTime("2026-11-28", true)
	if err != nil || !d.Equal(time.Date(2026, 11, 28, 23, 59, 59, 0, time.Local)) {
		t.Fatalf("end of day: %v %v", d, err)
	}
	if d, err = parseLocalTime("2026-11-28 14:30", true); err != nil || d.Hour() != 14 || d.Minute() != 30 {
		t.Fatalf("with time: %v %v", d, err)
	}
	if _, err = parseLocalTime("last tuesday", false); err == nil {
		t.Fatal("expected an error for an unreadable date")
	}
}

// TestChatGPTConnection runs the real HTTP handler and talks to it with an MCP client,
// the same way ChatGPT does through the Tailscale link.
func TestChatGPTConnection(t *testing.T) {
	st := testStore(t)
	seed(t, st)
	a := &App{cfg: &Config{GroupName: "Weekend Plans", Secret: "s3cret"}, store: st, publicHost: "my-pc.tail1234.ts.net"}
	a.status.Set(true, false)
	srv := httptest.NewServer(a.httpHandler())
	defer srv.Close()

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/s3cret/mcp"}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not marked read-only", tool.Name)
		}
	}
	for _, n := range []string{"get_status", "search_messages", "get_messages"} {
		if !names[n] {
			t.Errorf("missing tool %s (have %v)", n, names)
		}
	}

	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String(), res.IsError
	}

	out, isErr := call("search_messages", map[string]any{"query": "pizza"})
	if isErr || !strings.Contains(out, "Showing 2 of 2") || !strings.Contains(out, "Ravi: Yes pizza from Dominos") ||
		!strings.Contains(out, `replying to Asha: "Shall we order pizza`) || !strings.Contains(out, "Sat 2026-11-28 10:00") {
		t.Errorf("search output:\n%s", out)
	}
	out, isErr = call("get_messages", map[string]any{"since": "2026-11-28", "until": "2026-11-28"})
	if isErr || !strings.Contains(out, "Showing 3 of 3") || !strings.Contains(out, "Meera: [photo] menu") {
		t.Errorf("get_messages output:\n%s", out)
	}
	out, isErr = call("get_messages", map[string]any{"since": "2026-11-28", "limit": 1})
	if isErr || !strings.Contains(out, "Showing 1 of 5") || !strings.Contains(out, "100% agreed_ok") || !strings.Contains(out, "Older messages") {
		t.Errorf("paged get_messages output:\n%s", out)
	}
	out, isErr = call("get_status", map[string]any{})
	if isErr || !strings.Contains(out, "Group: Weekend Plans") || !strings.Contains(out, "Stored messages: 5") || !strings.Contains(out, "connected") {
		t.Errorf("status output:\n%s", out)
	}
	if out, isErr = call("search_messages", map[string]any{"query": "  "}); !isErr {
		t.Errorf("empty query should be an error, got:\n%s", out)
	}
	if out, isErr = call("get_messages", map[string]any{"since": "yesterday-ish"}); !isErr {
		t.Errorf("bad date should be an error, got:\n%s", out)
	}

	// Locks on the door.
	get := func(path, host string) int {
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(`{}`))
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := get("/wrong/mcp", "my-pc.tail1234.ts.net"); code != http.StatusNotFound {
		t.Errorf("wrong secret: status %d, want 404", code)
	}
	if code := get("/s3cret/mcp", "evil.example.com"); code != http.StatusForbidden {
		t.Errorf("unknown host: status %d, want 403", code)
	}
	if code := get("/s3cret/mcp", "my-pc.tail1234.ts.net"); code == http.StatusForbidden || code == http.StatusNotFound {
		t.Errorf("Tailscale host was rejected: status %d", code)
	}
}
