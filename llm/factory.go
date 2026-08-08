package llm

import "time"

func NewGroq() Provider {
	return newOpenAICompatProvider(
		"groq",
		"https://api.groq.com/openai/v1/chat/completions",
		"GROQ_API_KEY",
		"llama-3.3-70b-versatile",
		NewTokenBucket(28, time.Minute),
		true,
	)
}

func NewCerebras() Provider {
	return newOpenAICompatProvider(
		"cerebras",
		"https://api.cerebras.ai/v1/chat/completions",
		"CEREBRAS_API_KEY",
		"gpt-oss-120b",
		NewTokenBucket(28, time.Minute),
		true,
	)
}

func NewMistral() Provider {
	return newOpenAICompatProvider(
		"mistral",
		"https://api.mistral.ai/v1/chat/completions",
		"MISTRAL_API_KEY",
		"mistral-small-latest",
		NewTokenBucket(2, time.Minute),
		true,
	)
}
