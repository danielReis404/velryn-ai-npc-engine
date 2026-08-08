package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"ai-agent-engine/models"
)

type Provider interface {
	Name() string

	Decide(ctx context.Context, prompt string) (models.AgentAction, error)

	DecideBatch(ctx context.Context, prompt string) (map[string]models.AgentAction, error)
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model          string        `json:"model"`
	Messages       []chatMessage `json:"messages"`
	ResponseFormat *responseFmt  `json:"response_format,omitempty"`
}

type responseFmt struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

type openAICompatProvider struct {
	name             string
	endpoint         string
	apiKeyEnv        string
	model            string
	limiter          *TokenBucket
	supportsJSONMode bool
	client           *http.Client

	breakerMu      sync.Mutex
	cooldownUntil  time.Time
	cooldownReason string
}

const providerCooldown = 10 * time.Minute

var retryAfterRe = regexp.MustCompile(`try again in (?:(\d+)m)?([\d.]+)s`)

func parseRetryAfter(body string) (time.Duration, bool) {
	m := retryAfterRe.FindStringSubmatch(body)
	if m == nil {
		return 0, false
	}
	var minutes float64
	if m[1] != "" {
		minutes, _ = strconv.ParseFloat(m[1], 64)
	}
	seconds, _ := strconv.ParseFloat(m[2], 64)
	return time.Duration((minutes*60+seconds)*float64(time.Second)), true
}

func newOpenAICompatProvider(name, endpoint, apiKeyEnv, model string, limiter *TokenBucket, jsonMode bool) *openAICompatProvider {
	return &openAICompatProvider{
		name:             name,
		endpoint:         endpoint,
		apiKeyEnv:        apiKeyEnv,
		model:            model,
		limiter:          limiter,
		supportsJSONMode: jsonMode,
		client:           &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *openAICompatProvider) Name() string { return p.name }

func (p *openAICompatProvider) tripBreaker(reason string, cooldown time.Duration) {
	p.breakerMu.Lock()
	defer p.breakerMu.Unlock()
	already := time.Now().Before(p.cooldownUntil)
	p.cooldownUntil = time.Now().Add(cooldown)
	p.cooldownReason = reason
	if !already {
		log.Printf("⛔ %s: %s — disabling this provider for %s instead of retrying it every tick", p.name, reason, cooldown.Round(time.Second))
	}
}

func (p *openAICompatProvider) checkBreaker() error {
	p.breakerMu.Lock()
	defer p.breakerMu.Unlock()
	if time.Now().Before(p.cooldownUntil) {
		return fmt.Errorf("%s: on cooldown until %s (%s) — skipping", p.name, p.cooldownUntil.Format("15:04:05"), p.cooldownReason)
	}
	return nil
}

func (p *openAICompatProvider) chat(ctx context.Context, prompt string) (string, error) {
	if err := p.checkBreaker(); err != nil {
		return "", err
	}

	apiKey := os.Getenv(p.apiKeyEnv)
	if apiKey == "" {
		return "", fmt.Errorf("%s: %s is not set", p.name, p.apiKeyEnv)
	}

	if !p.limiter.Allow() {
		return "", fmt.Errorf("%s: local rate limit reached, skipping call", p.name)
	}

	reqData := chatRequest{
		Model: p.model,
		Messages: []chatMessage{
			{Role: "system", Content: "You are directing one or more NPCs in a grid-based game world. Always respond with ONLY valid JSON matching the requested schema. No prose, no markdown fences."},
			{Role: "user", Content: prompt},
		},
	}
	if p.supportsJSONMode {
		reqData.ResponseFormat = &responseFmt{Type: "json_object"}
	}

	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(reqData); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: request failed: %w", p.name, err)
	}
	defer resp.Body.Close()

	rawBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return "", fmt.Errorf("%s: could not read response body: %w", p.name, readErr)
	}

	if resp.StatusCode != http.StatusOK {
		var errBody map[string]interface{}
		json.Unmarshal(rawBody, &errBody)
		hint := ""
		switch resp.StatusCode {
		case http.StatusTooManyRequests:

			wait, ok := parseRetryAfter(string(rawBody))
			switch {
			case !ok:
				wait = 20 * time.Second
			case wait < 5*time.Second:
				wait = 5 * time.Second
			case wait > 30*time.Minute:
				wait = 30 * time.Minute
			}
			hint = fmt.Sprintf(" — backing off for %s", wait.Round(time.Second))
			p.tripBreaker(fmt.Sprintf("rate_limited (429), retry in %s", wait.Round(time.Second)), wait)
		case http.StatusPaymentRequired:
			hint = " — billing/credits exhausted on this provider's account; check its dashboard, it'll keep failing until then"
			p.tripBreaker("payment_required (402)", providerCooldown)
		case http.StatusUnauthorized:
			hint = " — API key looks invalid/revoked"
			p.tripBreaker("unauthorized (401)", providerCooldown)
		case http.StatusForbidden:
			hint = " — account forbidden from this model/endpoint"
			p.tripBreaker("forbidden (403)", providerCooldown)
		}
		return "", fmt.Errorf("%s: API error (status %d)%s: %v", p.name, resp.StatusCode, hint, errBody)
	}

	var parsed chatResponse
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", fmt.Errorf("%s: could not decode response: %w", p.name, err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("%s: empty choices in response", p.name)
	}
	return parsed.Choices[0].Message.Content, nil
}

func (p *openAICompatProvider) Decide(ctx context.Context, prompt string) (models.AgentAction, error) {
	raw, err := p.chat(ctx, prompt)
	if err != nil {
		return models.AgentAction{}, err
	}
	var action models.AgentAction
	if err := json.Unmarshal([]byte(raw), &action); err != nil {
		return models.AgentAction{}, fmt.Errorf("%s: model did not return valid JSON: %w", p.name, err)
	}
	return action, nil
}

func (p *openAICompatProvider) DecideBatch(ctx context.Context, prompt string) (map[string]models.AgentAction, error) {
	raw, err := p.chat(ctx, prompt)
	if err != nil {
		return nil, err
	}
	var actions map[string]models.AgentAction
	if err := json.Unmarshal([]byte(raw), &actions); err != nil {
		return nil, fmt.Errorf("%s: model did not return a valid JSON object of actions: %w", p.name, err)
	}
	return actions, nil
}
