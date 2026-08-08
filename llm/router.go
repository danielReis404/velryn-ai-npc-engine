package llm

import (
	"context"
	"fmt"
	"log"
	"time"

	"ai-agent-engine/models"
)

type FallbackChain struct {
	providers []Provider
	timeout   time.Duration
}

func NewFallbackChain(perProviderTimeout time.Duration, providers ...Provider) *FallbackChain {
	return &FallbackChain{providers: providers, timeout: perProviderTimeout}
}

func (f *FallbackChain) Decide(ctx context.Context, prompt string) (models.AgentAction, string, error) {
	for _, p := range f.providers {
		cctx, cancel := context.WithTimeout(ctx, f.timeout)
		action, err := p.Decide(cctx, prompt)
		cancel()

		if err == nil {
			return action, p.Name(), nil
		}
		log.Printf("⚠️  %v — trying next provider", err)
	}
	return models.AgentAction{}, "", fmt.Errorf("all AI providers failed or are rate-limited")
}

func (f *FallbackChain) DecideBatch(ctx context.Context, prompt string) (map[string]models.AgentAction, string, error) {
	for _, p := range f.providers {
		cctx, cancel := context.WithTimeout(ctx, f.timeout)
		actions, err := p.DecideBatch(cctx, prompt)
		cancel()

		if err == nil {
			return actions, p.Name(), nil
		}
		log.Printf("⚠️  %v — trying next provider (batch)", err)
	}
	return nil, "", fmt.Errorf("all AI providers failed or are rate-limited (batch)")
}
