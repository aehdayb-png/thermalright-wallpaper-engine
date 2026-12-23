package config

import "testing"

func TestMergeRestoresWidgetsOnlyWhenFieldIsMissing(t *testing.T) {
	defaults := Default()
	missing := merge(defaults, Config{Token: "existing-token"})
	if len(missing.Widgets) != len(defaults.Widgets) {
		t.Fatalf("missing widgets should receive defaults: got %d, want %d", len(missing.Widgets), len(defaults.Widgets))
	}

	explicitEmpty := Config{Token: "existing-token", Widgets: []Widget{}}
	got := merge(defaults, explicitEmpty)
	if got.Widgets == nil || len(got.Widgets) != 0 {
		t.Fatalf("an explicitly empty widget list must remain empty, got %#v", got.Widgets)
	}
}
