package lichess

import "testing"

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
