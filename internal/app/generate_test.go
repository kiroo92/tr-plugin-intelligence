package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise the same streaming reader used by the HTTP client.
func parseGeneration(raw []byte, protocol string) (*drawingResult, error) {
	result := &drawingResult{}
	err := result.read(bytes.NewReader(raw), protocol, time.Now())
	return result, err
}

// TestExtractHTML checks that a document is isolated from surrounding prose and
// that an incomplete envelope is rejected.
func TestExtractHTML(t *testing.T) {
	document := "<!doctype html><html><body><p>hi</p></body></html>"
	cases := []struct {
		name string
		text string
		want string
	}{
		{"plain", document, document},
		{"leading prose", "这是结果：\n\n" + document, document},
		{"code fence", "```html\n" + document + "\n```", document},
		{"trailing prose", document + "\n希望有帮助。", document},
		{"missing body", "<!doctype html><html><p>hi</p></html>", ""},
		{"missing close", "<!doctype html><html><body>hi</body>", ""},
		{"no document", "只有一些文字", ""},
		{"empty", "", ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := extractHTML(test.text); got != test.want {
				t.Fatalf("extractHTML = %q, want %q", got, test.want)
			}
		})
	}
}

// TestParseGenerationChatStream checks that a completed chat stream yields the
// document and its reported usage.
func TestParseGenerationChatStream(t *testing.T) {
	raw := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"content":"<!doctype html><html>"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"content":"<body>ok</body></html>"}}]}`,
		`data: {"choices":[{"index":0,"finish_reason":"stop","delta":{}}],"usage":{"prompt_tokens":100,"completion_tokens":50,"completion_tokens_details":{"reasoning_tokens":10}}}`,
		`data: [DONE]`,
		"",
	}, "\n")
	result, err := parseGeneration([]byte(raw), "chat_completions")
	if err != nil {
		t.Fatalf("parseGeneration: %v", err)
	}
	if !strings.Contains(result.HTML, "<body>ok</body>") {
		t.Fatalf("HTML = %q", result.HTML)
	}
	if result.InputTokens == nil || *result.InputTokens != 100 {
		t.Fatal("input tokens were not recorded")
	}
	if result.ReasoningTokens == nil || *result.ReasoningTokens != 10 {
		t.Fatal("reasoning tokens were not recorded")
	}
}

// TestParseGenerationRejectsIncompleteStream checks that a stream without a
// successful terminal event never becomes an artifact.
func TestParseGenerationRejectsIncompleteStream(t *testing.T) {
	raw := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"content":"<!doctype html><html><body>ok</body></html>"}}]}`,
		"",
	}, "\n")
	if _, err := parseGeneration([]byte(raw), "chat_completions"); err == nil {
		t.Fatal("an unterminated stream was accepted")
	}
}

// TestParseGenerationResponsesPrefersCompletedObject checks that the completed
// object replaces accumulated deltas instead of duplicating the document.
func TestParseGenerationResponsesPrefersCompletedObject(t *testing.T) {
	document := "<!doctype html><html><body>once</body></html>"
	raw := strings.Join([]string{
		`data: {"type":"response.output_text.delta","delta":"<!doctype html><html><body>once</body></html>"}`,
		fmt.Sprintf(`data: {"type":"response.completed","response":{"status":"completed","error":null,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":10,"output_tokens":20,"output_tokens_details":{"reasoning_tokens":5}}}}`, document),
		"",
	}, "\n")
	result, err := parseGeneration([]byte(raw), "responses")
	if err != nil {
		t.Fatalf("parseGeneration: %v", err)
	}
	if strings.Count(result.HTML, "<body>") != 1 {
		t.Fatalf("document was duplicated: %q", result.HTML)
	}
	if result.OutputTokens == nil || *result.OutputTokens != 20 {
		t.Fatal("output tokens were not recorded")
	}
}

// TestParseGenerationRejectsFailure checks that a stream error ends the task.
func TestParseGenerationRejectsFailure(t *testing.T) {
	raw := `data: {"type":"error","error":{"code":"invalid_api_key"}}`
	_, err := parseGeneration([]byte(raw), "responses")
	failure, ok := err.(*remoteFailure)
	if !ok || failure.Category != "auth" || failure.Retryable {
		t.Fatalf("stream failure = %v", err)
	}
}

// TestGenerateRequestsBothProtocols checks the request shape for each protocol
// against a local gateway fixture.
func TestGenerateRequestsBothProtocols(t *testing.T) {
	cases := []struct {
		protocol string
		path     string
	}{
		{"responses", "/responses"},
		{"chat_completions", "/chat/completions"},
	}
	for _, test := range cases {
		t.Run(test.protocol, func(t *testing.T) {
			var receivedPath, authorization string
			var body map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				receivedPath = request.URL.Path
				authorization = request.Header.Get("Authorization")
				decodeJSON(t, request.Body, &body)
				writer.Header().Set("Content-Type", "text/event-stream")
				if test.protocol == "chat_completions" {
					_, _ = writer.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"<!doctype html><html><body>ok</body></html>\"}}]}\n" +
						"data: {\"choices\":[{\"index\":0,\"finish_reason\":\"stop\"}]}\n"))
					return
				}
				_, _ = writer.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"<!doctype html><html><body>ok</body></html>\"}\n" +
					"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n"))
			}))
			defer server.Close()
			client := newDrawingClient()
			result, err := client.generate(context.Background(), &Config{
				Model:    "gpt-6-astra",
				BaseURL:  server.URL,
				Protocol: test.protocol,
			}, "sk-test-key", "画一只猫")
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			if result.HTML == "" {
				t.Fatal("no document was extracted")
			}
			if receivedPath != test.path {
				t.Fatalf("path = %q, want %q", receivedPath, test.path)
			}
			if authorization != "Bearer sk-test-key" {
				t.Fatalf("authorization = %q", authorization)
			}
			for _, name := range []string{"max_output_tokens", "max_completion_tokens", "max_tokens"} {
				if _, ok := body[name]; ok {
					t.Fatalf("unexpected output limit %s", name)
				}
			}
			if body["stream"] != true {
				t.Fatal("payload did not request streaming")
			}
		})
	}
}

func TestGenerationDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, protocol, raw, code string }{
		{"responses JSON", "responses", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"output_tokens":8192}}`, "output_truncated"},
		{"explicit limit error", "responses", `data: {"type":"response.failed","response":{"error":{"code":"max_output_tokens_exceeded","message":"sensitive-value"}}}`, "output_truncated"},
		{"nested incomplete", "responses", `data: {"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"}}}`, "output_truncated"},
		{"named SSE", "responses", "event: response.incomplete\n" + `data: {"incomplete_details":{"reason":"max_tokens"}}`, "output_truncated"},
		{"incomplete final object", "responses", `data: {"type":"response.completed","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`, "output_truncated"},
		{"chat JSON", "chat_completions", `{"choices":[{"finish_reason":"length","message":{"content":"<html><body>cut</body></html>"}}]}`, "output_truncated"},
		{"chat SSE", "chat_completions", `data: {"choices":[{"index":1,"finish_reason":"stop"},{"index":0,"finish_reason":"length"}]}`, "output_truncated"},
		{"unknown reason", "responses", `data: {"type":"response.incomplete","response":{"incomplete_details":{"reason":"sensitive-value"}}}`, "output_incomplete"},
		{"missing terminal", "responses", `data: {"type":"response.output_text.delta","delta":"<html><body>ok</body></html>"}`, "output_incomplete"},
		{"missing HTML", "chat_completions", `{"choices":[{"finish_reason":"stop","message":{"content":"<html><body>cut"}}]}`, "html_incomplete"},
		{"filtered", "responses", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"}}`, "output_filtered"},
		{"no guess at 8192", "responses", `{"status":"incomplete","usage":{"output_tokens":8192}}`, "output_incomplete"},
		{"invalid SSE", "responses", `data: {"type":"response.compl`, "output_incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := parseGeneration([]byte(tc.raw), tc.protocol)
			code, message := failureFields(err)
			if code != tc.code || isRetryable(err) || result.HTML != "" || strings.Contains(message, "sensitive-value") {
				t.Fatalf("unexpected generation result: code=%q, error=%v", code, err)
			}
		})
	}
}

func TestBufferedGenerationBeyondOldLimit(t *testing.T) {
	const document = "<html><body>ok</body></html>"
	for protocol, raw := range map[string]string{
		"responses": `{
			"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"<html><body>ok</body></html>"}]}],
			"usage":{"output_tokens":33000}
		}`,
		"chat_completions": `{"choices":[{"index":0,"finish_reason":"stop","message":{"content":"<html><body>ok</body></html>"}}],"usage":{"completion_tokens":33000}}`,
	} {
		result, err := parseGeneration([]byte(raw), protocol)
		if err != nil || result.HTML != document || result.OutputTokens == nil || *result.OutputTokens != 33000 {
			t.Fatalf("%s: complete response lost document or usage: %v", protocol, err)
		}
	}
}

func TestLongGenerationDiscardsSSEOverhead(t *testing.T) {
	var raw strings.Builder
	raw.WriteString(`data: {"type":"response.output_text.delta","delta":"<html><body>"}` + "\n")
	line := `data: {"type":"response.output_text.delta","delta":"abc","metadata":"` + strings.Repeat("x", 300) + `"}` + "\n\n"
	raw.WriteString(strings.Repeat(line, 13000))
	raw.WriteString(`data: {"type":"response.output_text.delta","delta":"</body></html>"}` + "\n")
	raw.WriteString(`data: {"type":"response.completed","response":{"status":"completed","usage":{"output_tokens":13000}}}`)
	var result drawingResult
	err := result.read(strings.NewReader(raw.String()), "responses", time.Now())
	if raw.Len() <= maxResponseBytes || err != nil || result.OutputTokens == nil || *result.OutputTokens != 13000 ||
		result.FirstTokenMS == nil || result.HTML != "<html><body>"+strings.Repeat("abc", 13000)+"</body></html>" {
		t.Fatalf("long stream lost its document or usage: %v", err)
	}
}

func TestGenerationSizeGuards(t *testing.T) {
	for _, tc := range []struct{ raw, code string }{
		{"data: " + strings.Repeat("x", maxResponseBytes), "generation_too_large"},
		{strings.Repeat(`data: {"type":"response.output_text.delta","delta":"`+strings.Repeat("x", 1<<20)+`"}`+"\n", 5), "generation_too_large"},
		{`{"choices":[{"finish_reason":"stop","message":{"content":"<html><body>` + strings.Repeat("x", maxHTMLBytes) + `</body></html>"}}]}`, "html_too_large"},
	} {
		protocol := "responses"
		if strings.HasPrefix(tc.raw, "{") {
			protocol = "chat_completions"
		}
		result, err := parseGeneration([]byte(tc.raw), protocol)
		if code, _ := failureFields(err); code != tc.code || result.HTML != "" || isRetryable(err) {
			t.Fatalf("want %s, got %v", tc.code, err)
		}
	}
}

// A paid, HTTP 200 truncation must remain a single diagnostic, even if the
// gateway supplies usage after the finish reason or partial HTML looks valid.
func TestTruncationStopsBeforeAssessment(t *testing.T) {
	for _, protocol := range []string{"responses", "chat_completions"} {
		t.Run(protocol, func(t *testing.T) {
			fixture := newFixture(t, strings.Repeat("k", masterKeyMinLength))
			p := fixture.plugin
			p.cancel()
			p.workers.Wait()
			var requests, scores atomic.Int32
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if protocol == "responses" {
					fmt.Fprintln(w, `data: {"type":"response.output_text.delta","delta":"<html><body>partial"}`)
					fmt.Fprintln(w, `data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"output_tokens":8192}}}`)
				} else {
					fmt.Fprintln(w, `data: {"choices":[{"index":0,"delta":{"content":"<html><body>partial</body></html>"},"finish_reason":"length"}]}`)
					fmt.Fprintln(w, `data: {"choices":[],"usage":{"completion_tokens":8192}}`)
					fmt.Fprintln(w, "data: [DONE]")
				}
			}))
			defer gateway.Close()
			scorer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				scores.Add(1)
				w.WriteHeader(http.StatusBadRequest)
			}))
			defer scorer.Close()
			p.remote.Store(newRemoteClient(scorer.URL))
			ctx := context.Background()
			config := &Config{ID: 1, GroupID: 12, Model: "gpt-6.3-astra", Protocol: protocol, Benchmark: BenchmarkDrawing, BaseURL: gateway.URL}
			run, err := p.enqueueRun(ctx, config)
			if err != nil {
				t.Fatal(err)
			}
			p.runDrawing(ctx, run, config, "test-key")
			stored, err := p.getRun(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Status != StatusFailed || stored.Verdict != VerdictError || stored.ErrorCode != "output_truncated" || !strings.Contains(stored.ErrorMessage, "截断") ||
				stored.HasHTML || stored.OutputTokens == nil || *stored.OutputTokens != 8192 || stored.DurationMS == nil || stored.GenerationTries != 1 || stored.AssessmentTries != 0 || requests.Load() != 1 || scores.Load() != 0 {
				t.Fatalf("wrong diagnostic: %s/%s, requests=%d assessments=%d", stored.Verdict, stored.ErrorCode, requests.Load(), scores.Load())
			}
			view, err := p.buildConfigView(ctx, config)
			if err != nil || len(view.History) != 0 || view.PassRate != nil || view.LatestJudged != nil || view.Latest.ErrorCode != "output_truncated" {
				t.Fatalf("bad result projection: %v", err)
			}
		})
	}
}

// TestGenerateRejectsRedirect checks that the stored Key cannot be forwarded.
func TestGenerateRejectsRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, "https://elsewhere.example", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := newDrawingClient()
	_, err := client.generate(context.Background(), &Config{
		Model: "m", BaseURL: server.URL, Protocol: "responses",
	}, "sk-test-key", "prompt")
	if err == nil {
		t.Fatal("a redirect was followed")
	}
}

// decodeJSON reads a bounded JSON request body into the target.
func decodeJSON(t *testing.T, reader io.Reader, target any) {
	t.Helper()
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decode body: %v", err)
	}
}
