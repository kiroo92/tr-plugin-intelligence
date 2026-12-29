package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// generate.go requests one drawing document from the configured gateway and
// extracts a complete HTML envelope. Gateway credentials stay on this request;
// the classifier never receives them.
//
// Both supported protocols may answer with buffered JSON or server-sent events.
// A stream must reach a successful terminal state before its text counts as an
// artifact, so a disconnected or truncated response never becomes a document.

var (
	// htmlStartPattern finds the beginning of a document inside model prose.
	htmlStartPattern = regexp.MustCompile(`(?i)<!doctype\s+html\b|<html(?:\s|>)`)
	// htmlEndPattern finds the end of that document.
	htmlEndPattern = regexp.MustCompile(`(?i)</html\s*>`)
	// bodyStartPattern requires a body element in the extracted document.
	bodyStartPattern = regexp.MustCompile(`(?i)<body(?:\s|>)`)
	// bodyEndPattern requires the matching closing body element.
	bodyEndPattern = regexp.MustCompile(`(?i)</body\s*>`)
)

// defaultPrompt supplies a self-contained animation task when the
// administrator leaves the drawing instruction empty.
const defaultPrompt = "请生成可直接运行的单文件HTML，使用内联SVG绘制鹈鹕骑自行车的二维循环动画。" +
	"画面以鹈鹕和自行车为主体，展示清晰的身体结构、踩踏动作和车轮转动，配合协调的背景、配色与层次。" +
	"动画应流畅自然、衔接连续，并适配不同屏幕尺寸。禁止依赖外部资源，只输出完整HTML，不要代码围栏或解释文字。"

// drawingClient issues gateway generation requests.
type drawingClient struct {
	http *http.Client
}

// newDrawingClient builds a client that refuses redirects so the stored Key
// cannot be forwarded to another origin.
func newDrawingClient() *drawingClient {
	return &drawingClient{http: &http.Client{
		Timeout: observationWindow,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// drawingResult retains measurements for incomplete generations too. Only
// successfully terminated documents have HTML.
type drawingResult struct {
	HTML            string
	InputTokens     *int64
	OutputTokens    *int64
	ReasoningTokens *int64
	DurationMS      int64
	FirstTokenMS    *int64
}

// generate requests one document. The prompt is required; an empty prompt is
// replaced by the caller with the default instruction.
func (client *drawingClient) generate(ctx context.Context, config *Config, key, prompt string) (*drawingResult, error) {
	// Let the gateway and model decide the output budget for both protocols.
	path := "/responses"
	payload := map[string]any{"model": config.Model, "stream": true}
	if config.Protocol == "chat_completions" {
		path = "/chat/completions"
		payload["messages"] = []map[string]string{{"role": "user", "content": prompt}}
		payload["stream_options"] = map[string]bool{"include_usage": true}
		if config.ReasoningEffort != "" {
			payload["reasoning_effort"] = config.ReasoningEffort
		}
	} else {
		payload["store"] = false
		payload["input"] = prompt
		if config.ReasoningEffort != "" {
			payload["reasoning"] = map[string]string{"effort": config.ReasoningEffort}
		}
	}
	if config.ServiceTier != "" {
		payload["service_tier"] = config.ServiceTier
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, &remoteFailure{Category: "invalid_request"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(config.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, &remoteFailure{Category: "invalid_request"}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream, application/json")
	request.Header.Set("Authorization", "Bearer "+key)
	// A transport replay could spend the same Key's quota again.
	request.GetBody = nil
	started := time.Now()
	response, err := client.http.Do(request)
	if err != nil {
		return nil, classifyTransport(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, classifyHTTP(response)
	}
	result := &drawingResult{}
	err = result.read(response.Body, config.Protocol, started)
	result.DurationMS = time.Since(started).Milliseconds()
	return result, err
}

// read bounds one JSON document or SSE line and the accumulated output text.
// A long stream can have many MiB of repeated event metadata. Discard each
// event after processing it instead of keeping a copy of the entire stream.
func (result *drawingResult) read(source io.Reader, protocol string, started time.Time) error {
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 4096), maxResponseBytes+2)
	var text strings.Builder
	var buffered bytes.Buffer
	var eventType, finish string
	var usage map[string]any
	chat := protocol == "chat_completions"
	defer func() { result.recordUsage(usage, chat) }()

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) > maxResponseBytes {
			return &remoteFailure{Category: "generation_too_large"}
		}
		if buffered.Len() > 0 || bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) {
			if buffered.Len()+len(line) > maxResponseBytes {
				return &remoteFailure{Category: "generation_too_large"}
			}
			buffered.Write(line)
			buffered.WriteByte('\n')
			continue
		}
		if len(line) == 0 {
			eventType = ""
			continue
		}
		if bytes.HasPrefix(line, []byte("event:")) {
			eventType = strings.TrimSpace(string(line[6:]))
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimSpace(line[5:])
		if bytes.Equal(data, []byte("[DONE]")) {
			break
		}
		if len(data) == 0 {
			continue
		}
		var event map[string]any
		if json.Unmarshal(data, &event) != nil {
			return &remoteFailure{Category: "output_incomplete"}
		}
		if failure := event["error"]; failure != nil {
			usage, _ = event["usage"].(map[string]any)
			return failureToRemote(failure)
		}
		if result.FirstTokenMS == nil && contentDelta(event) {
			elapsed := time.Since(started).Milliseconds()
			result.FirstTokenMS = &elapsed
		}
		if chat {
			// A final usage-only chunk often follows finish_reason=length.
			if reported, ok := event["usage"].(map[string]any); ok {
				usage = reported
			}
			if finish == "" {
				choice := firstChatChoice(event)
				delta, _ := choice["delta"].(map[string]any)
				content, _ := delta["content"].(string)
				text.WriteString(content)
				finish, _ = choice["finish_reason"].(string)
			}
		} else {
			kind, _ := event["type"].(string)
			if kind == "" {
				kind = eventType
			}
			switch kind {
			case "response.output_text.delta":
				delta, _ := event["delta"].(string)
				text.WriteString(delta)
			case "response.completed", "response.incomplete", "response.failed":
				response, _ := event["response"].(map[string]any)
				if response == nil {
					response = event
				}
				usage, _ = response["usage"].(map[string]any)
				if err := checkResponse(response, kind); err != nil {
					return err
				}
				// The completed object can repeat text already streamed as deltas.
				if output := responsesOutput(response); output != "" {
					return result.setHTML(output)
				}
				return result.setHTML(text.String())
			case "error":
				return failureToRemote(event)
			}
		}
		if text.Len() > maxResponseBytes {
			return &remoteFailure{Category: "generation_too_large"}
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return &remoteFailure{Category: "generation_too_large"}
		}
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		if finish != "" && finish != "stop" {
			return incompleteGeneration(finish)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return &remoteFailure{Category: "timeout"}
		}
		if finish == "" && text.Len() == 0 && result.FirstTokenMS == nil && buffered.Len() == 0 {
			return classifyTransport(err)
		}
		return &remoteFailure{Category: "output_incomplete"}
	}
	if buffered.Len() > 0 {
		var data map[string]any
		if json.Unmarshal(buffered.Bytes(), &data) != nil {
			return &remoteFailure{Category: "output_incomplete"}
		}
		usage, _ = data["usage"].(map[string]any)
		if failure := data["error"]; failure != nil {
			return failureToRemote(failure)
		}
		if !chat {
			if err := checkResponse(data, ""); err != nil {
				return err
			}
			return result.setHTML(responsesOutput(data))
		}
		choice := firstChatChoice(data)
		message, _ := choice["message"].(map[string]any)
		content, _ := message["content"].(string)
		text.WriteString(content)
		finish, _ = choice["finish_reason"].(string)
	}
	if !chat || finish != "stop" {
		return incompleteGeneration(finish)
	}
	return result.setHTML(text.String())
}

// A complete-looking document cannot override an explicit truncation signal.
func checkResponse(response map[string]any, kind string) error {
	details, _ := response["incomplete_details"].(map[string]any)
	if reason, _ := details["reason"].(string); reason != "" {
		return incompleteGeneration(reason)
	}
	if response["error"] != nil || kind == "response.failed" || response["status"] == "failed" {
		return failureToRemote(response["error"])
	}
	if kind == "response.incomplete" || response["status"] != "completed" {
		return &remoteFailure{Category: "output_incomplete"}
	}
	return nil
}

// Unknown interruptions do not prove a token limit. Never echo upstream text.
func incompleteGeneration(reason string) error {
	switch reason {
	case "length", "max_output_tokens", "max_tokens", "max_completion_tokens", "max_output_tokens_exceeded":
		return &remoteFailure{Category: "output_truncated"}
	case "content_filter":
		return &remoteFailure{Category: "output_filtered"}
	default:
		return &remoteFailure{Category: "output_incomplete"}
	}
}

func (result *drawingResult) setHTML(text string) error {
	html := extractHTML(text)
	if html == "" {
		return &remoteFailure{Category: "html_incomplete"}
	}
	if len(html) > maxHTMLBytes {
		return &remoteFailure{Category: "html_too_large"}
	}
	result.HTML = html
	return nil
}

// The same choice must supply the document and its finish reason.
func firstChatChoice(data map[string]any) map[string]any {
	choices, _ := data["choices"].([]any)
	for _, item := range choices {
		choice, _ := item.(map[string]any)
		if index, ok := choice["index"].(float64); !ok || index == 0 {
			return choice
		}
	}
	return nil
}

// Track the first text or reasoning delta, excluding heartbeat events.
func contentDelta(event map[string]any) bool {
	if choice := firstChatChoice(event); choice != nil {
		delta, _ := choice["delta"].(map[string]any)
		for _, field := range []string{"content", "reasoning_content", "reasoning"} {
			if text, ok := delta[field].(string); ok && text != "" {
				return true
			}
		}
	}
	switch event["type"] {
	case "response.output_text.delta", "response.reasoning_text.delta",
		"response.reasoning_summary_text.delta", "response.refusal.delta":
		text, _ := event["delta"].(string)
		return text != ""
	}
	return false
}

// Preserve reported usage even when the gateway stopped before completing HTML.
func (result *drawingResult) recordUsage(usage map[string]any, chat bool) {
	if chat {
		result.InputTokens = numericToken(usage["prompt_tokens"])
		result.OutputTokens = numericToken(usage["completion_tokens"])
		if details, ok := usage["completion_tokens_details"].(map[string]any); ok {
			result.ReasoningTokens = numericToken(details["reasoning_tokens"])
		}
	} else {
		result.InputTokens = numericToken(usage["input_tokens"])
		result.OutputTokens = numericToken(usage["output_tokens"])
		if details, ok := usage["output_tokens_details"].(map[string]any); ok {
			result.ReasoningTokens = numericToken(details["reasoning_tokens"])
		}
	}
}

// responsesOutput joins assistant output text from a Responses object.
func responsesOutput(data map[string]any) string {
	var text strings.Builder
	output, _ := data["output"].([]any)
	for _, item := range output {
		entry, ok := item.(map[string]any)
		if !ok || entry["type"] != "message" || entry["role"] != "assistant" {
			continue
		}
		content, _ := entry["content"].([]any)
		for _, part := range content {
			piece, ok := part.(map[string]any)
			if !ok || piece["type"] != "output_text" {
				continue
			}
			if value, ok := piece["text"].(string); ok {
				text.WriteString(value)
			}
		}
	}
	return text.String()
}

// failureToRemote classifies a reported failure without keeping its text.
func failureToRemote(value any) error {
	category := "remote_error"
	switch typed := value.(type) {
	case string:
		if detected := categoryFromMessage(typed); detected != "" {
			category = detected
		}
	case map[string]any:
		if code, _ := typed["code"].(string); code == "max_output_tokens_exceeded" || code == "max_output_tokens" || code == "length" {
			return incompleteGeneration(code)
		}
		for _, field := range []string{"code", "type"} {
			if text, ok := typed[field].(string); ok {
				if detected := categoryFromMessage(text); detected != "" {
					category = detected
					break
				}
			}
		}
		if category == "remote_error" {
			if text, ok := typed["message"].(string); ok {
				if detected := categoryFromMessage(text); detected != "" {
					category = detected
				}
			}
		}
	}
	return &remoteFailure{Category: category, Retryable: retryableCategory(category)}
}

// numericToken keeps nonnegative integer measurements and ignores the rest so
// an absent value stays distinguishable from a reported zero.
func numericToken(value any) *int64 {
	number, ok := value.(float64)
	if !ok || number < 0 || number != float64(int64(number)) {
		return nil
	}
	result := int64(number)
	return &result
}

// extractHTML isolates a complete document including its body element. Leading
// prose and code fences are removed, and an incomplete envelope returns empty.
func extractHTML(text string) string {
	start := htmlStartPattern.FindStringIndex(text)
	if start == nil {
		return ""
	}
	text = text[start[0]:]
	end := htmlEndPattern.FindStringIndex(text)
	if end == nil {
		return ""
	}
	document := strings.TrimSpace(text[:end[1]])
	if !bodyStartPattern.MatchString(document) || !bodyEndPattern.MatchString(document) {
		return ""
	}
	return document
}

// isRetryable reports whether a generation failure may succeed on a new
// attempt. Authentication, permission, quota, model, and parameter errors are
// permanent for this configuration.
func isRetryable(err error) bool {
	var failure *remoteFailure
	if errors.As(err, &failure) {
		return failure.Retryable
	}
	return false
}
