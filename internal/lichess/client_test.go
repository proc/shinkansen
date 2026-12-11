package lichess

import (
	"encoding/json"
	"testing"
)

func TestPlayerNames(t *testing.T) {
	bot := Player{Name: "Apx_Engine", Title: "BOT"}
	if got := bot.PlainName(); got != "Apx_Engine" {
		t.Errorf("PlainName = %q, want the name without the title", got)
	}
	if got := bot.DisplayName(); got != "BOT Apx_Engine" {
		t.Errorf("DisplayName = %q", got)
	}
	ai := Player{AILevel: 5}
	if ai.PlainName() != "AI level 5" || ai.DisplayName() != "AI level 5" {
		t.Errorf("AI names: %q %q", ai.PlainName(), ai.DisplayName())
	}
}

func TestVariantAcceptsKeyOrObject(t *testing.T) {
	var a, b Variant
	if err := json.Unmarshal([]byte(`"atomic"`), &a); err != nil || a.Key != "atomic" {
		t.Fatalf("string form: %+v %v", a, err)
	}
	if err := json.Unmarshal([]byte(`{"key":"standard","name":"Standard"}`), &b); err != nil || b.Key != "standard" || b.Name != "Standard" {
		t.Fatalf("object form: %+v %v", b, err)
	}
}
