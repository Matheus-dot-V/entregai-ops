package llm

import (
	"context"
	"testing"
)

type switchTestProvider struct {
	name  string
	model string
}

func (p switchTestProvider) Name() string  { return p.name }
func (p switchTestProvider) Model() string { return p.model }
func (p switchTestProvider) Chat(context.Context, Request) (Response, error) {
	return Response{Content: p.name + ":" + p.model}, nil
}

func TestSwitchReplacesActiveProvider(t *testing.T) {
	switcher, err := NewSwitch(switchTestProvider{name: "first", model: "model-a"})
	if err != nil {
		t.Fatal(err)
	}
	if switcher.Name() != "first" || switcher.Model() != "model-a" {
		t.Fatal("switch não expôs o provedor inicial")
	}
	if err := switcher.Replace(switchTestProvider{name: "second", model: "model-b"}); err != nil {
		t.Fatal(err)
	}
	response, err := switcher.Chat(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if switcher.Name() != "second" || switcher.Model() != "model-b" || response.Content != "second:model-b" {
		t.Fatalf("provedor após troca: %q, %q, %q", switcher.Name(), switcher.Model(), response.Content)
	}
}
