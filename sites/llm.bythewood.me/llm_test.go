package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llm.bythewood.me/web"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(filepath.Join(t.TempDir(), "llm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestAKeyIsUsableOnceAndNeverRecoverable(t *testing.T) {
	s := testStore(t)
	secret, k, err := s.NewKey("chat")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, keyPrefix) {
		t.Errorf("secret = %q, want the %s prefix", secret, keyPrefix)
	}
	got, ok := s.Authenticate(secret)
	if !ok {
		t.Fatal("a fresh key did not authenticate")
	}
	if got.Name != "chat" || got.ID != k.ID {
		t.Errorf("resolved to %+v", got)
	}
	// The plaintext must not be anywhere the listing can reach.
	keys, err := s.Keys()
	if err != nil {
		t.Fatal(err)
	}
	for _, listed := range keys {
		if strings.Contains(secret, listed.Prefix) && len(listed.Prefix) >= len(secret) {
			t.Error("the whole secret is in the listing")
		}
	}
}

func TestAWrongKeyIsRefused(t *testing.T) {
	s := testStore(t)
	if _, _, err := s.NewKey("chat"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "nonsense", keyPrefix + "wrong", "Bearer something"} {
		if _, ok := s.Authenticate(bad); ok {
			t.Errorf("%q authenticated", bad)
		}
	}
}

// Revoking has to take effect on the next request, which is why the key is
// checked every time instead of cached.
func TestRevokingStopsAKeyImmediately(t *testing.T) {
	s := testStore(t)
	secret, k, _ := s.NewKey("search")
	if _, ok := s.Authenticate(secret); !ok {
		t.Fatal("not usable before revoking")
	}
	if err := s.Revoke(k.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(secret); ok {
		t.Error("a revoked key still authenticates")
	}
}

func TestAKeyFromAnotherStoreCanBeAddedBack(t *testing.T) {
	secret, _, _ := testStore(t).NewKey("dash")
	s := testStore(t)
	if _, ok := s.Authenticate(secret); ok {
		t.Fatal("a fresh store knew the key already")
	}
	added, err := s.AddKey("dash", secret+"\n")
	if err != nil || !added {
		t.Fatalf("added = %v, err = %v", added, err)
	}
	if k, ok := s.Authenticate(secret); !ok || k.Name != "dash" {
		t.Fatalf("resolved to %+v, %v", k, ok)
	}
	if added, err := s.AddKey("dash", secret); err != nil || added {
		t.Errorf("adding it twice: added = %v, err = %v", added, err)
	}
}

func TestAddingARevokedKeyLeavesItRevoked(t *testing.T) {
	s := testStore(t)
	secret, k, _ := s.NewKey("pond")
	if err := s.Revoke(k.ID); err != nil {
		t.Fatal(err)
	}
	if added, err := s.AddKey("pond", secret); err != nil || added {
		t.Fatalf("added = %v, err = %v", added, err)
	}
	if _, ok := s.Authenticate(secret); ok {
		t.Error("adding a revoked key brought it back")
	}
}

func TestOnlyKeysThisServiceIssuesCanBeAdded(t *testing.T) {
	s := testStore(t)
	for _, bad := range []string{"", "sk-ant-abc", "orch-short", "orch-" + strings.Repeat("A", 44)} {
		if _, err := s.AddKey("chat", bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, err := s.AddKey(" ", "orch-"+strings.Repeat("A", 43)); err == nil {
		t.Error("a key with no name was accepted")
	}
}

func TestAKeyNeedsAName(t *testing.T) {
	s := testStore(t)
	if _, _, err := s.NewKey("   "); err == nil {
		t.Error("an unnamed key was accepted")
	}
}

func TestCallsAreLoggedAndRolledUp(t *testing.T) {
	s := testStore(t)
	_, k, _ := s.NewKey("chat")
	s.LogCall(Call{KeyID: k.ID, Caller: "chat", Model: "local",
		Messages: `[{"role":"user","content":"hello"}]`, Completion: "hi",
		PromptTok: 10, OutputTok: 4, DecodeTPS: 60, Status: 200})
	s.LogCall(Call{KeyID: k.ID, Caller: "chat", Status: 500, Err: "upstream refused"})

	calls, err := s.Calls("chat", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("got %d calls", len(calls))
	}
	// The prompt and the completion are the point of the log, so assert they
	// survived and not only that a row exists.
	if !strings.Contains(calls[1].Messages, "hello") || calls[1].Completion != "hi" {
		t.Errorf("the text was not kept: %+v", calls[1])
	}

	usage, err := s.Usage(time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) != 1 {
		t.Fatalf("got %d callers", len(usage))
	}
	u := usage[0]
	if u.Calls != 2 || u.PromptTok != 10 || u.OutputTok != 4 || u.Errors != 1 {
		t.Errorf("usage = %+v", u)
	}
}

func TestPruneDropsOldCallsOnly(t *testing.T) {
	s := testStore(t)
	s.LogCall(Call{Caller: "chat", Completion: "recent"})
	if _, err := s.db.Exec(`INSERT INTO calls(caller, completion, at) VALUES(?,?,?)`,
		"chat", "ancient", time.Now().Add(-200*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	n, err := s.Prune(90 * 24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("pruned %d rows, want 1", n)
	}
	calls, _ := s.Calls("", 10)
	if len(calls) != 1 || calls[0].Completion != "recent" {
		t.Errorf("wrong row survived: %+v", calls)
	}
}

// The gateway is the security boundary, so an unkeyed request must never reach
// upstream at all, not even to be refused after.
func TestAnUnkeyedRequestNeverReachesUpstream(t *testing.T) {
	reached := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
	}))
	defer up.Close()

	s := &site{store: testStore(t), upstream: up.URL, client: up.Client()}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"local"}`))
	s.requireKey(s.completions)(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if reached {
		t.Error("an unkeyed request was forwarded upstream")
	}
}

func TestAKeyedCallIsForwardedAndWrittenDown(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"the answer"}}],
			"usage":{"prompt_tokens":31,"completion_tokens":7},
			"timings":{"predicted_per_second":58.5}}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"local","messages":[{"role":"user","content":"ask"}]}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.completions)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "the answer") {
		t.Errorf("the caller did not get the upstream body: %s", rec.Body.String())
	}

	calls, _ := store.Calls("chat", 5)
	if len(calls) != 1 {
		t.Fatalf("logged %d calls", len(calls))
	}
	c := calls[0]
	if c.Completion != "the answer" {
		t.Errorf("completion = %q", c.Completion)
	}
	if c.PromptTok != 31 || c.OutputTok != 7 {
		t.Errorf("tokens = %d/%d, want 31/7", c.PromptTok, c.OutputTok)
	}
	if !strings.Contains(c.Messages, "ask") {
		t.Errorf("the prompt was not kept: %q", c.Messages)
	}
	if c.Status != 200 {
		t.Errorf("status = %d", c.Status)
	}
}

// Incognito is the one case where a call runs and leaves nothing behind, so the
// test is that the answer still arrives and the log is still empty.
func TestAnIncognitoCallIsForwardedAndNotWrittenDown(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"the answer"}}]}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"local","messages":[{"role":"user","content":"a secret"}]}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set(incognitoHeader, "1")
	s.requireKey(s.completions)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "the answer") {
		t.Errorf("the caller did not get the upstream body: %s", rec.Body.String())
	}
	calls, _ := store.Calls("", 5)
	if len(calls) != 0 {
		t.Fatalf("an incognito call was logged: %+v", calls)
	}
}

// A streamed answer is the one worth recording and the one easiest to lose,
// since the text only exists as deltas passing through.
func TestAStreamedCallIsReassembledForTheLog(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"choices":[{"delta":{"content":"one "}}]}`,
			`{"choices":[{"delta":{"content":"two"}}]}`,
			`{"choices":[],"usage":{"prompt_tokens":9,"completion_tokens":2},"timings":{"predicted_per_second":61.0}}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("search")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"local","stream":true,"messages":[{"role":"user","content":"go"}]}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.completions)(rec, req)

	// The caller gets the events unchanged.
	if !strings.Contains(rec.Body.String(), "data: [DONE]") {
		t.Errorf("the stream did not pass through:\n%s", rec.Body.String())
	}
	calls, _ := store.Calls("search", 5)
	if len(calls) != 1 {
		t.Fatalf("logged %d calls", len(calls))
	}
	if calls[0].Completion != "one two" {
		t.Errorf("completion = %q, want %q", calls[0].Completion, "one two")
	}
	if calls[0].OutputTok != 2 || calls[0].DecodeTPS != 61.0 {
		t.Errorf("stats lost: %d tokens, %.1f tok/s", calls[0].OutputTok, calls[0].DecodeTPS)
	}
}

// A turn that only calls tools has no content, and the log has to show the call
// instead of an empty row.
func TestAStreamedToolCallIsReassembledForTheLog(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"read","arguments":""}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"a.go\"}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"c2","type":"function","function":{"name":"bash","arguments":"{}"}}]}}]}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("aiagent")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"local","stream":true,"messages":[{"role":"user","content":"go"}]}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.completions)(rec, req)

	calls, _ := store.Calls("aiagent", 5)
	if len(calls) != 1 {
		t.Fatalf("logged %d calls", len(calls))
	}
	want := `[tool calls: [{"id":"c1","type":"function","function":{"name":"read","arguments":"{\"path\":\"a.go\"}"}},{"id":"c2","type":"function","function":{"name":"bash","arguments":"{}"}}]]`
	if calls[0].Completion != want {
		t.Errorf("completion = %s\nwant %s", calls[0].Completion, want)
	}
}

// A caller whose key is refused upstream still gets a row, since a log missing
// the failures can't explain an outage.
func TestAnUpstreamFailureIsStillLogged(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no model loaded", http.StatusServiceUnavailable)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"local"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.completions)(rec, req)

	calls, _ := store.Calls("chat", 5)
	if len(calls) != 1 {
		t.Fatalf("logged %d calls", len(calls))
	}
	if calls[0].Status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", calls[0].Status)
	}
}

func TestTheApiKeyHeaderIsAcceptedToo(t *testing.T) {
	store := testStore(t)
	secret, _, _ := store.NewKey("aiagent")
	s := &site{store: store}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.Header.Set("X-Api-Key", secret)
	if _, ok := s.authenticate(r); !ok {
		t.Error("a key sent as X-Api-Key was refused")
	}
}

func TestShortRendersMessagesReadably(t *testing.T) {
	msgs, _ := json.Marshal([]map[string]string{
		{"role": "system", "content": "be brief"},
		{"role": "user", "content": "what is the time"},
	})
	got := short(string(msgs), 200)
	if got != "what is the time" {
		t.Errorf("got %q", got)
	}
	if len(short(string(msgs), 10)) > 13 {
		t.Errorf("not truncated: %q", short(string(msgs), 10))
	}
}

func TestRunningReducesTheUpstreamRowAndHidesThePath(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/running" {
			t.Errorf("asked upstream for %q", r.URL.Path)
		}
		fmt.Fprint(w, `{"running":[{"model":"local","state":"ready","name":"Ornith 1.5 9B",
			"cmd":"llama-server -m /models/ornith/Ornith-1.5-9B-Q4_K_M.gguf",
			"proxy":"http://localhost:10001"}]}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v1/running", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.running)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"loaded":true`) {
		t.Errorf("a ready model did not read as loaded: %s", body)
	}
	// The command line names a path on the machine and the proxy names a
	// loopback port, and both are answered to a browser on the far side.
	if strings.Contains(body, "/models/") || strings.Contains(body, "10001") {
		t.Errorf("the upstream command line leaked: %s", body)
	}
}

func TestAModelOnItsWayOffTheCardIsNotLoaded(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"running":[{"model":"local","state":"stopping"}]}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v1/running", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.running)(rec, req)

	if !strings.Contains(rec.Body.String(), `"loaded":false`) {
		t.Errorf("a stopping model read as loaded: %s", rec.Body.String())
	}
}

// llama-swap spells unload as a GET, so a caller posts here and the upstream is
// asked the way it expects.
func TestUnloadIsPostedHereAndGotUpstream(t *testing.T) {
	var method, path string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		fmt.Fprint(w, "OK")
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/unload", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.unload)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if method != "GET" || path != "/unload" {
		t.Errorf("upstream got %s %s, want GET /unload", method, path)
	}
}

func TestUnloadNeedsAKey(t *testing.T) {
	reached := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
	}))
	defer up.Close()

	s := &site{store: testStore(t), upstream: up.URL, client: up.Client()}
	rec := httptest.NewRecorder()
	s.requireKey(s.unload)(rec, httptest.NewRequest("POST", "/v1/unload", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if reached {
		t.Error("an unkeyed unload reached the model server")
	}
}

func TestAnImageIsForwardedAndOnlyItsPromptIsKept(t *testing.T) {
	var got imageReq
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"created":1,"data":[{"b64_json":"`+strings.Repeat("A", 4096)+`"}]}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/images/generations",
		strings.NewReader(`{"model":"image","prompt":"a red barn in fog","size":"1024x1024"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.images)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if got.Prompt != "a red barn in fog" || got.Model != "image" {
		t.Errorf("upstream got %+v", got)
	}
	if !strings.Contains(rec.Body.String(), "b64_json") {
		t.Errorf("the caller did not get the picture: %.80s", rec.Body.String())
	}
	calls, _ := store.Calls("chat", 5)
	if len(calls) != 1 {
		t.Fatalf("logged %d calls", len(calls))
	}
	c := calls[0]
	if !strings.Contains(c.Messages, "a red barn in fog") {
		t.Errorf("the prompt was not kept: %q", c.Messages)
	}
	if strings.Contains(c.Completion, "AAAA") {
		t.Errorf("the picture itself was logged: %.80s", c.Completion)
	}
	if c.Completion != "[an image, 1024x1024, 3 KB]" {
		t.Errorf("completion = %q", c.Completion)
	}
}

func TestAnIncognitoImageIsNotWrittenDown(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"b64_json":"AAAA"}]}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/images/generations",
		strings.NewReader(`{"model":"image","prompt":"a secret"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set(incognitoHeader, "1")
	s.requireKey(s.images)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if calls, _ := store.Calls("", 5); len(calls) != 0 {
		t.Fatalf("an incognito image was logged: %+v", calls)
	}
}

func TestAFailedImageKeepsTheReason(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, `{"error":{"message":"out of memory","type":"server_error"}}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"image","prompt":"x"}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.images)(rec, req)

	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "out of memory") {
		t.Errorf("caller got %d %s", rec.Code, rec.Body.String())
	}
	calls, _ := store.Calls("chat", 5)
	if len(calls) != 1 || calls[0].Err != "server_error: out of memory" {
		t.Errorf("logged %+v", calls)
	}
}

func TestAnEditIsForwardedAsAFormAndItsPicturesAreNotKept(t *testing.T) {
	var gotPrompt, gotModel string
	var gotFiles int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/edits" {
			t.Errorf("forwarded to %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("upstream could not read the form: %v", err)
			return
		}
		gotPrompt, gotModel = r.FormValue("prompt"), r.FormValue("model")
		gotFiles = len(r.MultipartForm.File["image[]"])
		fmt.Fprint(w, `{"data":[{"b64_json":"AAAA"}]}`)
	}))
	defer up.Close()

	store := testStore(t)
	secret, _, _ := store.NewKey("chat")
	s := &site{store: store, upstream: up.URL, client: up.Client()}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("model", "image")
	_ = mw.WriteField("prompt", "the same sofa in a living room")
	_ = mw.WriteField("size", "1216x832")
	fw, _ := mw.CreateFormFile("image[]", "sofa.png")
	_, _ = fw.Write([]byte("\x89PNG\r\n\x1a\nPICTUREBYTES"))
	_ = mw.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/images/edits", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+secret)
	s.requireKey(s.images)(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	if gotPrompt != "the same sofa in a living room" || gotModel != "image" || gotFiles != 1 {
		t.Errorf("upstream got prompt %q model %q and %d files", gotPrompt, gotModel, gotFiles)
	}
	calls, _ := store.Calls("chat", 5)
	if len(calls) != 1 {
		t.Fatalf("logged %d calls", len(calls))
	}
	c := calls[0]
	if c.Model != "image" || !strings.Contains(c.Messages, "the same sofa") {
		t.Errorf("logged %+v", c)
	}
	if strings.Contains(c.Messages+c.Completion, "PICTUREBYTES") {
		t.Error("the picture sent in was logged")
	}
	if !strings.HasSuffix(c.Completion, "1216x832, 0 KB], from 1 picture") {
		t.Errorf("completion = %q", c.Completion)
	}
}

func TestANewKeyNeverLandsInAURL(t *testing.T) {
	s := &site{store: testStore(t)}
	req := httptest.NewRequest("POST", "/keys", strings.NewReader("name=test"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.keyCreate(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/keys" {
		t.Fatalf("got %d to %q, want 303 to /keys", rec.Code, rec.Header().Get("Location"))
	}
	var secret string
	for _, c := range rec.Result().Cookies() {
		if c.Name == newKeyCookie {
			secret = c.Value
		}
	}
	if !strings.HasPrefix(secret, "orch-") {
		t.Fatalf("the key should ride a one-shot cookie, got %q", secret)
	}
}

func TestPagesRender(t *testing.T) {
	s := &site{store: testStore(t), auth: web.NewAuthenticatorAt("http://127.0.0.1:1/verify"),
		retain: 90 * 24 * time.Hour, model: "local", budget: 100}
	if err := s.loadTemplates(); err != nil {
		t.Fatal(err)
	}
	_, k, _ := s.store.NewKey("cron")
	s.store.LogCall(Call{KeyID: k.ID, Caller: "cron", Messages: `[{"role":"user","content":"hi"}]`, Completion: "hello", MS: 1200})
	s.store.LogCall(Call{KeyID: k.ID, Caller: "cron", Messages: `[]`, Status: 502, Err: "upstream timeout", MS: 30000})
	s.store.logSpend(spendRow{KeyID: k.ID, Micros: 41000})
	for _, c := range []struct {
		name string
		h    http.HandlerFunc
		path string
		want string
	}{
		{"overview", s.overview, "/", "1 failed"},
		{"calls", s.callsPage, "/calls?failed=1", "upstream timeout"},
		{"keys", s.keysPage, "/keys", "1 live key"},
		{"landing", s.root, "/", "written down"},
		{"404", s.notFound, "/nope", "No such page"},
	} {
		rec := httptest.NewRecorder()
		c.h(rec, httptest.NewRequest("GET", c.path, nil))
		if body := rec.Body.String(); !strings.Contains(body, "</html>") || !strings.Contains(body, c.want) {
			t.Errorf("%s didn't render, or is missing %q", c.name, c.want)
		}
	}
}

func TestNotFound(t *testing.T) {
	s := &site{store: testStore(t), auth: web.NewAuthenticatorAt("http://127.0.0.1:1/verify")}
	if err := s.loadTemplates(); err != nil {
		t.Fatal(err)
	}
	for path, html := range map[string]bool{"/nope": true, "/v1/nope": false} {
		rec := httptest.NewRecorder()
		s.notFound(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s answered %d with %q", path, rec.Code, rec.Header().Get("Cache-Control"))
		}
		if got := strings.Contains(rec.Body.String(), "</html>"); got != html {
			t.Errorf("%s rendered a page: %v", path, got)
		}
	}
}
