package domain

// Keybinds maps logical action names to a physical key, persisted in
// prefs.json ("keybinds"). Only the global chrome keys are user-remappable:
// their meaning is unambiguous everywhere outside text-capture prompts.
// Per-section action keys stay fixed so a rebound key can never silently
// change what a section action does.
type Keybinds map[string]string

// DefaultKeybinds returns the built-in binding per logical action name. The
// built-in keys keep working even when a custom binding is set.
var DefaultKeybinds = map[string]string{
	"quit":      "q",
	"help":      "?",
	"palette":   "ctrl+k",
	"refresh":   "ctrl+r",
	"split":     "z",
	"sort":      "S",
	"sortdir":   "r",
	"filter":    "/",
	"actionbar": ".",
}
