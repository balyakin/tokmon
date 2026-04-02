package proxy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/parser"
	"github.com/evgenybalyakin/tokmon/internal/pricing"
	"github.com/evgenybalyakin/tokmon/internal/store"
	"github.com/oklog/ulid/v2"
)

func (s *Server) handleAnthropic(w http.ResponseWriter, r *http.Request) {
	s.handleProvider(w, r, "anthropic", "https://api.anthropic.com")
}

func (s *Server) handleOpenAI(w http.ResponseWriter, r *http.Request) {
	s.handleProvider(w, r, "openai", "https://api.openai.com")
}

func (s *Server) handleProvider(w http.ResponseWriter, r *http.Request, provider, upstreamBase string) {
	start := time.Now().UTC()
	if err := s.waitIfPaused(r.Context()); err != nil {
		http.Error(w, "proxy is paused", http.StatusServiceUnavailable)
		return
	}

	captured, err := captureRequestBody(r, inspectRequestLimit(provider))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadGateway)
		s.logTransportFailure(start, provider, "", proxiedEndpoint(provider, r.URL.Path), false, "", r, fmt.Errorf("read request body: %w", err))
		return
	}

	if provider == "openai" && captured.truncated {
		fullBody, readErr := io.ReadAll(captured.forwardBody)
		if readErr != nil {
			http.Error(w, "failed to read request body", http.StatusBadGateway)
			s.logTransportFailure(start, provider, "", proxiedEndpoint(provider, r.URL.Path), false, "", r, fmt.Errorf("read full openai body: %w", readErr))
			return
		}
		_ = captured.forwardBody.Close()
		captured.fullBody = fullBody
		captured.preview = fullBody
		captured.forwardBody = io.NopCloser(bytes.NewReader(fullBody))
		captured.contentLength = int64(len(fullBody))
		captured.truncated = false
	}

	bodyForMetadata := captured.preview
	if len(captured.fullBody) > 0 {
		bodyForMetadata = captured.fullBody
	}

	model, isStreaming := extractRequestMetadata(bodyForMetadata)
	fingerprint := requestFingerprint(s.cfg.SessionID, r.Method, r.URL.Path, bodyForMetadata, captured.truncated)
	endpoint := proxiedEndpoint(provider, r.URL.Path)

	forwardBody := captured.forwardBody
	contentLength := captured.contentLength
	if provider == "openai" && len(captured.fullBody) > 0 {
		patched, changed := ensureOpenAIStreamUsage(captured.fullBody, isStreaming)
		if changed {
			_ = forwardBody.Close()
			forwardBody = io.NopCloser(bytes.NewReader(patched))
			contentLength = int64(len(patched))
		}
	}
	defer forwardBody.Close()

	upstreamURL, err := url.Parse(upstreamBase + endpoint)
	if err != nil {
		http.Error(w, "bad upstream url", http.StatusBadGateway)
		s.logTransportFailure(start, provider, model, endpoint, isStreaming, fingerprint, r, fmt.Errorf("parse upstream url: %w", err))
		return
	}
	upstreamURL.RawQuery = r.URL.RawQuery

	proxyReq, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL.String(), forwardBody)
	if err != nil {
		http.Error(w, "failed to create upstream request", http.StatusBadGateway)
		s.logTransportFailure(start, provider, model, endpoint, isStreaming, fingerprint, r, fmt.Errorf("create upstream request: %w", err))
		return
	}
	copyHeaders(proxyReq.Header, r.Header)
	if contentLength >= 0 {
		proxyReq.ContentLength = contentLength
		proxyReq.Header.Set("Content-Length", strconv.FormatInt(contentLength, 10))
	} else {
		proxyReq.ContentLength = -1
		proxyReq.Header.Del("Content-Length")
	}

	resp, err := s.cfg.Client.Do(proxyReq)
	if err != nil {
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		s.logTransportFailure(start, provider, model, endpoint, isStreaming, fingerprint, r, err)
		return
	}
	defer resp.Body.Close()

	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)

	streamingResp := isStreaming || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
	var respBody []byte
	if streamingResp {
		respBody, err = streamAndCapture(w, resp.Body)
	} else {
		respBody, err = io.ReadAll(resp.Body)
		if len(respBody) > 0 {
			_, _ = w.Write(respBody)
		}
	}

	if err != nil {
		fmt.Fprintf(s.cfg.Stderr, "tokmon warning: proxy stream error: %v\n", err)
	}

	usage, parseErr := parseUsage(provider, streamingResp, respBody)
	if usage.Model != "" {
		model = usage.Model
	}

	estimatedCost, ok := pricing.EstimateCost(pricing.Usage{
		Provider:                 provider,
		Model:                    model,
		InputTokens:              usage.InputTokens,
		OutputTokens:             usage.OutputTokens,
		CacheCreationInputTokens: usage.CacheCreationInputTokens,
		CacheReadInputTokens:     usage.CacheReadInputTokens,
	})
	if !ok {
		estimatedCost = -1
		if model != "" {
			fmt.Fprintf(s.cfg.Stderr, "tokmon warning: unknown pricing for %s model %q\n", provider, model)
		}
	}

	errMsg := ""
	if resp.StatusCode >= 400 {
		errMsg = statusError(resp.StatusCode)
	}
	if parseErr != nil && resp.StatusCode < 400 {
		fmt.Fprintf(s.cfg.Stderr, "tokmon warning: usage parse failed (%s): %v\n", provider, parseErr)
	}

	logRow := store.RequestLog{
		ID:                       ulid.Make().String(),
		Timestamp:                start,
		Provider:                 provider,
		Model:                    model,
		Endpoint:                 endpoint,
		InputTokens:              usage.InputTokens,
		OutputTokens:             usage.OutputTokens,
		CacheCreationInputTokens: usage.CacheCreationInputTokens,
		CacheReadInputTokens:     usage.CacheReadInputTokens,
		RequestDurationMS:        time.Since(start).Milliseconds(),
		StatusCode:               resp.StatusCode,
		IsStreaming:              streamingResp,
		SessionID:                s.cfg.SessionID,
		UserAgent:                r.UserAgent(),
		XRequestID:               r.Header.Get("x-request-id"),
		RequestFingerprint:       fingerprint,
		EstimatedCostUSD:         estimatedCost,
		Error:                    errMsg,
	}
	s.cfg.Logger.Enqueue(logRow)
	s.onRequestLogged(logRow)
}

func (s *Server) logTransportFailure(start time.Time, provider, model, endpoint string, isStreaming bool, fingerprint string, req *http.Request, err error) {
	logRow := store.RequestLog{
		ID:                 ulid.Make().String(),
		Timestamp:          start,
		Provider:           provider,
		Model:              model,
		Endpoint:           endpoint,
		RequestDurationMS:  time.Since(start).Milliseconds(),
		StatusCode:         http.StatusBadGateway,
		IsStreaming:        isStreaming,
		SessionID:          s.cfg.SessionID,
		UserAgent:          req.UserAgent(),
		XRequestID:         req.Header.Get("x-request-id"),
		RequestFingerprint: fingerprint,
		EstimatedCostUSD:   -1,
		Error:              err.Error(),
	}
	fmt.Fprintf(s.cfg.Stderr, "tokmon warning: proxy request failed: %v\n", err)
	s.cfg.Logger.Enqueue(logRow)
	s.onRequestLogged(logRow)
}

func parseUsage(provider string, isStreaming bool, body []byte) (parser.Usage, error) {
	if len(body) == 0 {
		return parser.Usage{}, nil
	}
	switch provider {
	case "anthropic":
		if isStreaming {
			return parser.ParseAnthropicSSE(body)
		}
		return parser.ParseAnthropicJSON(body)
	case "openai":
		if isStreaming {
			return parser.ParseOpenAISSE(body)
		}
		return parser.ParseOpenAIJSON(body)
	default:
		return parser.Usage{}, nil
	}
}

func proxiedEndpoint(provider, requestPath string) string {
	prefix := "/" + provider
	if strings.HasPrefix(requestPath, prefix) {
		p := strings.TrimPrefix(requestPath, prefix)
		if p == "" {
			return "/"
		}
		if !strings.HasPrefix(p, "/") {
			return "/" + p
		}
		return p
	}
	if requestPath == "" {
		return "/"
	}
	return requestPath
}

func copyHeaders(dst, src http.Header) {
	for k, vals := range src {
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func extractRequestMetadata(body []byte) (model string, stream bool) {
	if len(body) == 0 {
		return "", false
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err == nil {
		if raw, ok := payload["model"]; ok {
			_ = json.Unmarshal(raw, &model)
		}
		if raw, ok := payload["stream"]; ok {
			_ = json.Unmarshal(raw, &stream)
		}
		return model, stream
	}

	scan := body
	if len(scan) > metadataScanBytes {
		scan = scan[:metadataScanBytes]
	}
	model = scanJSONStringField(scan, modelKeyPattern)
	stream, _ = scanJSONBoolField(scan, streamKeyPattern)
	return model, stream
}

func ensureOpenAIStreamUsage(body []byte, isStreaming bool) ([]byte, bool) {
	if !isStreaming || len(body) == 0 {
		return body, false
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return body, false
	}
	streamVal, ok := payload["stream"].(bool)
	if !ok || !streamVal {
		return body, false
	}
	streamOptions, ok := payload["stream_options"].(map[string]any)
	if !ok {
		payload["stream_options"] = map[string]any{"include_usage": true}
		patched, err := json.Marshal(payload)
		if err != nil {
			return body, false
		}
		return patched, true
	}
	if _, exists := streamOptions["include_usage"]; !exists {
		streamOptions["include_usage"] = true
		patched, err := json.Marshal(payload)
		if err != nil {
			return body, false
		}
		return patched, true
	}
	return body, false
}

func statusError(code int) string {
	text := http.StatusText(code)
	if text == "" {
		return fmt.Sprintf("upstream status %d", code)
	}
	return fmt.Sprintf("upstream status %d %s", code, text)
}

func requestFingerprint(sessionID, method, path string, body []byte, truncated bool) string {
	shape := requestShape(method, path, body, truncated)
	h := sha256.Sum256([]byte(sessionID + "|" + shape))
	return hex.EncodeToString(h[:])
}

func requestShape(method, path string, body []byte, truncated bool) string {
	if len(body) == 0 {
		if truncated {
			return method + "|" + path + "|empty|truncated"
		}
		return method + "|" + path + "|empty"
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		if truncated {
			return method + "|" + path + "|raw|truncated"
		}
		return method + "|" + path + "|raw"
	}
	var sb strings.Builder
	sb.WriteString(method)
	sb.WriteString("|")
	sb.WriteString(path)
	sb.WriteString("|")
	writeCanonical(&sb, payload, "")
	if truncated {
		sb.WriteString("|truncated")
	}
	return sb.String()
}

func writeCanonical(sb *strings.Builder, v any, parentKey string) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		sb.WriteString("{")
		for i, k := range keys {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(k)
			sb.WriteString(":")
			writeCanonical(sb, t[k], k)
		}
		sb.WriteString("}")
	case []any:
		sb.WriteString("[")
		for i, item := range t {
			if i > 0 {
				sb.WriteString(",")
			}
			writeCanonical(sb, item, parentKey)
		}
		sb.WriteString("]")
	case string:
		if shouldRedactText(parentKey) {
			sb.WriteString("<text>")
			return
		}
		if shouldPreserveLiteral(parentKey) {
			sb.WriteString(strconv.Quote(t))
			return
		}
		sb.WriteString("<str>")
	case bool:
		if t {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case float64, int, int64, json.Number:
		sb.WriteString("<num>")
	case nil:
		sb.WriteString("null")
	default:
		sb.WriteString("<other>")
	}
}

func shouldRedactText(key string) bool {
	k := strings.ToLower(key)
	if k == "content" || k == "text" || k == "prompt" || k == "input" {
		return true
	}
	sensitiveSubstrings := []string{
		"message", "argument", "instruction", "query", "secret", "token", "password",
		"authorization", "api_key", "apikey", "image", "audio", "binary", "base64",
		"file", "path", "url", "uri", "data",
	}
	for _, part := range sensitiveSubstrings {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}

func shouldPreserveLiteral(key string) bool {
	k := strings.ToLower(key)
	switch k {
	case "model", "role", "type", "stop_reason", "stop_sequence":
		return true
	default:
		return false
	}
}

const maxInspectableRequestBytes = 2 << 20
const maxInspectableOpenAIRequestBytes = 8 << 20
const metadataScanBytes = 256 << 10

var (
	modelKeyPattern  = regexp.MustCompile(`"model"\s*:\s*"([^"]+)"`)
	streamKeyPattern = regexp.MustCompile(`"stream"\s*:\s*(true|false)`)
)

type bodyCapture struct {
	fullBody      []byte
	preview       []byte
	forwardBody   io.ReadCloser
	contentLength int64
	truncated     bool
}

type compositeReadCloser struct {
	reader io.Reader
	closer io.Closer
}

func (c *compositeReadCloser) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func (c *compositeReadCloser) Close() error {
	if c.closer == nil {
		return nil
	}
	return c.closer.Close()
}

func captureRequestBody(r *http.Request, inspectLimit int64) (bodyCapture, error) {
	peek, err := io.ReadAll(io.LimitReader(r.Body, inspectLimit+1))
	if err != nil {
		_ = r.Body.Close()
		return bodyCapture{}, err
	}

	if int64(len(peek)) > inspectLimit {
		preview := append([]byte(nil), peek[:inspectLimit]...)
		reader := io.MultiReader(bytes.NewReader(peek), r.Body)
		return bodyCapture{
			preview:       preview,
			forwardBody:   &compositeReadCloser{reader: reader, closer: r.Body},
			contentLength: r.ContentLength,
			truncated:     true,
		}, nil
	}

	_ = r.Body.Close()
	body := append([]byte(nil), peek...)
	return bodyCapture{
		fullBody:      body,
		preview:       body,
		forwardBody:   io.NopCloser(bytes.NewReader(body)),
		contentLength: int64(len(body)),
		truncated:     false,
	}, nil
}

func inspectRequestLimit(provider string) int64 {
	if provider == "openai" {
		return maxInspectableOpenAIRequestBytes
	}
	return maxInspectableRequestBytes
}

func scanJSONStringField(body []byte, re *regexp.Regexp) string {
	matches := re.FindSubmatch(body)
	if len(matches) < 2 {
		return ""
	}
	return string(matches[1])
}

func scanJSONBoolField(body []byte, re *regexp.Regexp) (bool, bool) {
	matches := re.FindSubmatch(body)
	if len(matches) < 2 {
		return false, false
	}
	if string(matches[1]) == "true" {
		return true, true
	}
	if string(matches[1]) == "false" {
		return false, true
	}
	return false, false
}
