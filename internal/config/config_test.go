package config

import "testing"

// Each provider keeps its own key; a model of another provider's is not taken.
func TestProviders(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	c := &Config{}
	if c.Provider() != Anthropic || c.Model() != DefaultModel {
		t.Errorf("default: %s %s", c.Provider(), c.Model())
	}
	c.SetKey(Anthropic, "a")
	c.Anthropic.Provider, c.Anthropic.Model = OpenAI, "claude-opus-5-5"
	if c.ApiKey() != "" || c.Model() != "gpt-5-mini" {
		t.Errorf("openai without its key, Claude's model: %q %q", c.ApiKey(), c.Model())
	}
	c.SetKey(OpenAI, "o")
	c.Anthropic.Model = "gpt-4.1-mini"
	if c.ApiKey() != "o" || c.KeyOf(Anthropic) != "a" || c.Model() != "gpt-4.1-mini" {
		t.Errorf("%q %q %q", c.ApiKey(), c.KeyOf(Anthropic), c.Model())
	}
	t.Setenv("HF_TOKEN", "h")
	c.Anthropic.Provider = HuggingFace
	if c.ApiKey() != "h" {
		t.Errorf("from the environment: %q", c.ApiKey())
	}
	c.Anthropic.Provider = "grok"
	if c.Provider() != Anthropic {
		t.Errorf("unknown provider: %s", c.Provider())
	}
	c.SetKey(OpenAI, "")
	if c.Anthropic.Keys != nil {
		t.Errorf("keys left: %v", c.Anthropic.Keys)
	}
}
