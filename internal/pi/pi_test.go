package pi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const callLine = `{"type":"message","id":"a1","parentId":"p","timestamp":"t","message":{"role":"assistant","content":[{"type":"text","text":"opening"},{"type":"thinking","thinking":"hm"},{"type":"toolCall","id":"call_1","name":"bash","arguments":{"command":"git push && gh pr create --fill"}}],"stopReason":"toolUse"}}`
const resultLine = `{"type":"message","id":"a2","parentId":"a1","timestamp":"t","message":{"role":"toolResult","toolCallId":"call_1","toolName":"bash","content":[{"type":"text","text":"Creating pull request\nhttps://github.com/o/r/pull/12\n"}],"isError":false}}`

func TestParseEntry(t *testing.T) {
	e, ok := ParseEntry([]byte(`{"type":"session","version":3,"id":"x","cwd":"/"}`))
	if !ok || e.Kind != "session" || e.Role != "" {
		t.Fatalf("session: %+v %v", e, ok)
	}
	if _, ok := ParseEntry([]byte(`not json`)); ok {
		t.Fatal("garbage parsed")
	}
	e, ok = ParseEntry([]byte(callLine))
	if !ok || e.Role != "assistant" || len(e.ToolCalls) != 1 || e.Text != "opening\n" {
		t.Fatalf("call: %+v", e)
	}
	tc := e.ToolCalls[0]
	if tc.ID != "call_1" || tc.Name != "bash" || !strings.Contains(tc.Command, "gh pr create") {
		t.Fatalf("toolcall = %+v", tc)
	}
	e, ok = ParseEntry([]byte(resultLine))
	if !ok || e.Role != "toolResult" || e.Result == nil || e.Result.ToolCallID != "call_1" {
		t.Fatalf("result: %+v", e)
	}
}

const userLine = `{"type":"message","id":"u1","parentId":null,"timestamp":"t","message":{"role":"user","content":[{"type":"text","text":"see https://linear.app/t/issue/X-1"},{"type":"image","data":"…","mimeType":"image/png"},{"type":"text","text":"and (https://example.com/doc)."}],"timestamp":1}}`

func TestParseUserEntry(t *testing.T) {
	e, ok := ParseEntry([]byte(userLine))
	if !ok || e.Role != "user" || e.ToolCalls != nil || e.Result != nil {
		t.Fatalf("user: %+v %v", e, ok)
	}
	if e.Text != "see https://linear.app/t/issue/X-1\nand (https://example.com/doc).\n" {
		t.Fatalf("text = %q", e.Text)
	}
	// a bare-string content, as older pi versions wrote it
	e, _ = ParseEntry([]byte(`{"type":"message","message":{"role":"user","content":"plain https://a.b/c"}}`))
	if e.Text != "plain https://a.b/c\n" {
		t.Fatalf("string content: %q", e.Text)
	}
}

func TestParseModelList(t *testing.T) {
	out := "provider                              model                 context  max-out  thinking  images\nanthropic                             claude-fable-5-1      1M       128K     yes       yes   \n\nopenai   gpt-5   400K  128K  yes  yes\n"
	ms := ParseModelList(out)
	if len(ms) != 2 || ms[0].Provider != "anthropic" || ms[0].ID != "claude-fable-5-1" || ms[1].ID != "gpt-5" {
		t.Fatalf("models = %+v", ms)
	}
}

func TestReadStatus(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "status.json")
	if _, found, err := ReadStatus(p); found || err != nil {
		t.Fatal("missing must be not-found")
	}
	os.WriteFile(p, []byte(`{"state":"working","tool":"bash","pid":12,"session":"s","ts":1761580000123}`), 0o644)
	st, found, err := ReadStatus(p)
	if err != nil || !found || st.State != "working" || st.Tool != "bash" || st.TS != 1761580000 {
		t.Fatalf("status = %+v %v %v", st, found, err)
	}
	os.WriteFile(p, []byte(`{"state":"idle","ts":1761580000}`), 0o644)
	st, _, _ = ReadStatus(p)
	if st.TS != 1761580000 || st.State != "idle" {
		t.Fatalf("seconds ts: %+v", st)
	}
	os.WriteFile(p, []byte(`{"state":`), 0o644)
	if _, _, err := ReadStatus(p); err == nil {
		t.Fatal("malformed must error")
	}
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".pi", "agent"), 0o755)
	os.WriteFile(filepath.Join(home, ".pi", "agent", "settings.json"), []byte(`{"defaultModel":"m1"}`), 0o644)
	if DefaultModel(home) != "m1" || DefaultModel(t.TempDir()) != "" {
		t.Fatal("DefaultModel")
	}
}
