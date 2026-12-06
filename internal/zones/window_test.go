package zones

import (
	"os"
	"path/filepath"
	"testing"
)

func settingsFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestResolveWindowPrecedence(t *testing.T) {
	both := settingsFile(t, `{"autoCompactWindow": 300000, "modelSettings": {"claude-opus-5-5": {"autoCompactWindow": 400000}}}`)
	topOnly := settingsFile(t, `{"autoCompactWindow": 300000, "modelSettings": {"claude-fable-5-1": {"autoCompactWindow": 500000}}}`)
	auto := settingsFile(t, `{"modelSettings": {"claude-opus-5-5": {"autoCompactWindow": "auto"}}}`)
	autoTop := settingsFile(t, `{"autoCompactWindow": "auto"}`)
	twoForms := settingsFile(t, `{"modelSettings": {"claude-opus-5-5[1m]": {"autoCompactWindow": 500000}, "claude-opus-5-5-20261101": {"autoCompactWindow": 600000}}}`)
	broken := settingsFile(t, `{not json`)
	badEntry := settingsFile(t, `{"autoCompactWindow": 350000, "modelSettings": {"claude-opus-5-5": 5, "claude-fable-5-1": {"autoCompactWindow": 500000}}}`)
	badExact := settingsFile(t, `{"modelSettings": {"claude-opus-5-5": "big", "claude-opus-5-5[1m]": {"autoCompactWindow": 450000}}}`)
	cases := []struct {
		name   string
		env    map[string]string
		files  []string
		model  string
		tokens int
		source string
	}{
		{"env over settings", map[string]string{EnvWindow: "250000"}, []string{both}, "claude-opus-5-5", 250_000, "env " + EnvWindow},
		{"env with a k suffix", map[string]string{EnvWindow: "200k"}, nil, "", 200_000, "env " + EnvWindow},
		{"env below the minimum", map[string]string{EnvWindow: "200"}, nil, "", 100_000, "env " + EnvWindow},
		{"env above the maximum", map[string]string{EnvWindow: "2M"}, nil, "", 1_000_000, "env " + EnvWindow},
		{"unusable env falls through", map[string]string{EnvWindow: "lots"}, []string{both}, "claude-opus-5-5", 400_000, "modelSettings.claude-opus-5-5.autoCompactWindow in " + both},
		{"model entry over the top-level key", nil, []string{both}, "claude-opus-5-5", 400_000, "modelSettings.claude-opus-5-5.autoCompactWindow in " + both},
		{"1M and dated model ids match the entry", nil, []string{both}, "claude-opus-5-5-20261101[1m]", 400_000, "modelSettings.claude-opus-5-5.autoCompactWindow in " + both},
		{"top-level key for another model", nil, []string{topOnly}, "claude-opus-5-5", 300_000, "autoCompactWindow in " + topOnly},
		{"top-level key in a higher file over a model entry in a lower one", nil, []string{topOnly, both}, "claude-opus-5-5", 300_000, "autoCompactWindow in " + topOnly},
		{"model entry in a lower file when higher files set nothing", nil, []string{settingsFile(t, `{}`), both}, "claude-opus-5-5", 400_000, "modelSettings.claude-opus-5-5.autoCompactWindow in " + both},
		{"non-object entry skipped, top-level key of the same file kept", nil, []string{badEntry, both}, "claude-opus-5-5", 350_000, "autoCompactWindow in " + badEntry},
		{"non-object entry skipped, other entries of the file kept", nil, []string{badEntry}, "claude-fable-5-1", 500_000, "modelSettings.claude-fable-5-1.autoCompactWindow in " + badEntry},
		{"non-object exact key skipped for a canonical match", nil, []string{badExact}, "claude-opus-5-5", 450_000, "modelSettings.claude-opus-5-5[1m].autoCompactWindow in " + badExact},
		{"broken and missing files fall through", nil, []string{broken, filepath.Join(t.TempDir(), "none.json"), both}, "claude-opus-5-5", 400_000, "modelSettings.claude-opus-5-5.autoCompactWindow in " + both},
		{"auto model entry stops the search", nil, []string{auto, both}, "claude-opus-5-5", 967_000, "bushi thresholds.autoCompactWindowTokensK"},
		{"auto top-level key stops the search", nil, []string{autoTop, topOnly}, "claude-opus-5-5", 967_000, "bushi thresholds.autoCompactWindowTokensK"},
		{"canonical matches in sorted key order", nil, []string{twoForms}, "claude-opus-5-5", 600_000, "modelSettings.claude-opus-5-5-20261101.autoCompactWindow in " + twoForms},
		{"exact key before canonical matches", nil, []string{twoForms}, "claude-opus-5-5[1m]", 500_000, "modelSettings.claude-opus-5-5[1m].autoCompactWindow in " + twoForms},
		{"Bushi fallback last", nil, []string{auto}, "claude-opus-5-5", 967_000, "bushi thresholds.autoCompactWindowTokensK"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveWindow(Sources{Getenv: env(tt.env), SettingsFiles: tt.files, Model: tt.model, FallbackTokens: 967_000})
			if got.Tokens != tt.tokens || got.Source != tt.source {
				t.Errorf("ResolveWindow = %+v, want %d from %q", got, tt.tokens, tt.source)
			}
		})
	}
}

func TestResolveWindowAutoUsesTheCachedTunedWindow(t *testing.T) {
	auto := settingsFile(t, `{"modelSettings": {"claude-opus-5-5": {"autoCompactWindow": "auto"}}}`)
	fixed := settingsFile(t, `{"modelSettings": {"claude-opus-5-5": {"autoCompactWindow": 300000}}}`)
	growthBook := settingsFile(t, `{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 400000, "claude-fable-5-2": 500000}}}, "cachedFeatureFlags": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 600000}}}}`)
	flagsOnly := settingsFile(t, `{"cachedFeatureFlags": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 450000}}}}`)
	otherModel := settingsFile(t, `{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-fable-5-2": 500000}}}}`)
	broken := settingsFile(t, `{not json`)
	cases := []struct {
		name   string
		files  []string
		global string
		model  string
		tokens int
		source string
	}{
		{"auto takes the cached window for the model", []string{auto}, growthBook, "claude-opus-5-5", 400_000, "cached auto window for claude-opus-5-5 in " + growthBook},
		{"1M and dated model ids match the cached window", []string{auto}, growthBook, "claude-opus-5-5-20261101[1m]", 400_000, "cached auto window for claude-opus-5-5 in " + growthBook},
		{"feature flags when the GrowthBook cache lacks it", []string{auto}, flagsOnly, "claude-opus-5-5", 450_000, "cached auto window for claude-opus-5-5 in " + flagsOnly},
		{"no cached window for the model falls back", []string{auto}, otherModel, "claude-opus-5-5", 967_000, "bushi thresholds.autoCompactWindowTokensK"},
		{"unreadable global config falls back", []string{auto}, broken, "claude-opus-5-5", 967_000, "bushi thresholds.autoCompactWindowTokensK"},
		{"missing global config falls back", []string{auto}, filepath.Join(t.TempDir(), "none.json"), "claude-opus-5-5", 967_000, "bushi thresholds.autoCompactWindowTokensK"},
		{"a set number ignores the cache", []string{fixed}, growthBook, "claude-opus-5-5", 300_000, "modelSettings.claude-opus-5-5.autoCompactWindow in " + fixed},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveWindow(Sources{Getenv: env(nil), SettingsFiles: tt.files, Model: tt.model, FallbackTokens: 967_000, GlobalConfig: tt.global})
			if got.Tokens != tt.tokens || got.Source != tt.source {
				t.Errorf("ResolveWindow = %+v, want %d from %q", got, tt.tokens, tt.source)
			}
		})
	}
}

func TestResolveWindowWithNothingSetTakesTheCachedAutoWindow(t *testing.T) {
	growthBook := settingsFile(t, `{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 400000}}}}`)
	auto := settingsFile(t, `{"autoCompactWindow": "auto"}`)
	fixed := settingsFile(t, `{"autoCompactWindow": 300000}`)
	cases := []struct {
		name   string
		files  []string
		global string
		model  string
		want   Window
	}{
		{"nothing set takes the cached window", []string{settingsFile(t, `{}`)}, growthBook, "claude-opus-5-5", Window{Tokens: 400_000, Source: "cached auto window for claude-opus-5-5 in " + growthBook}},
		{"nothing set and no cached window is assumed", nil, growthBook, "claude-fable-5-2", Window{Tokens: 967_000, Source: "bushi thresholds.autoCompactWindowTokensK", Assumed: true}},
		{"auto with no cached window is assumed", []string{auto}, growthBook, "claude-fable-5-2", Window{Tokens: 967_000, Source: "bushi thresholds.autoCompactWindowTokensK", Assumed: true}},
		{"a set number is known", []string{fixed}, growthBook, "claude-opus-5-5", Window{Tokens: 300_000, Source: "autoCompactWindow in " + fixed}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveWindow(Sources{Getenv: env(nil), SettingsFiles: tt.files, Model: tt.model, FallbackTokens: 967_000, GlobalConfig: tt.global}); got != tt.want {
				t.Errorf("ResolveWindow = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDefaultBackstopFollowsAKnownWindow(t *testing.T) {
	cases := []struct {
		name   string
		window Window
		want   int
	}{
		{"zone high's share of a 400K window", Window{Tokens: 400_000}, 220_000},
		{"never below the floor on a small window", Window{Tokens: 200_000}, 150_000},
		{"the floor on an assumed window", Window{Tokens: 967_000, Assumed: true}, 150_000},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultBackstop(tt.window, 150_000); got != tt.want {
				t.Errorf("DefaultBackstop(%+v) = %d, want %d", tt.window, got, tt.want)
			}
		})
	}
}

func TestResolveWindowNeverWritesSettings(t *testing.T) {
	body := `{"autoCompactWindow": 300000}`
	path := settingsFile(t, body)
	ResolveWindow(Sources{Getenv: env(nil), SettingsFiles: []string{path}, FallbackTokens: 967_000})
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Errorf("settings changed to %q", got)
	}
}

func TestClassifyTakesTheWorseOfRatioAndAbsolute(t *testing.T) {
	cases := []struct {
		name         string
		used, window int
		want         Zone
	}{
		{"low on both", 50_000, 1_000_000, Normal},
		{"absolute elevated, ratio normal", 100_000, 1_000_000, Elevated},
		{"absolute high, ratio normal", 150_000, 1_000_000, High},
		{"ratio elevated, absolute normal", 40_000, 100_000, Elevated},
		{"ratio high, absolute elevated", 120_000, 200_000, High},
		{"ratio critical", 160_000, 200_000, Critical},
		{"ratio critical on a large window", 800_000, 1_000_000, Critical},
		{"high exactly at 0.55 of 200K", 110_000, 200_000, High},
		{"elevated just below 0.55 of 200K", 109_999, 200_000, Elevated},
		{"elevated exactly at 0.35 of 100K", 35_000, 100_000, Elevated},
		{"high exactly at 0.55 of 100K", 55_000, 100_000, High},
		{"critical exactly at 0.80 of 100K", 80_000, 100_000, Critical},
		{"elevated exactly at 0.35 of 180K", 63_000, 180_000, Elevated},
		{"high exactly at 0.55 of 180K", 99_000, 180_000, High},
		{"critical exactly at 0.80 of 180K", 144_000, 180_000, Critical},
		{"high exactly at 0.55 of 400K", 220_000, 400_000, High},
		{"critical exactly at 0.80 of 400K", 320_000, 400_000, Critical},
		{"high just below 0.80 of 400K", 319_999, 400_000, High},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(tt.used, Limits{Window: tt.window, Backstop: 150_000}); got != tt.want {
				t.Errorf("Classify(%d, %d) = %s, want %s", tt.used, tt.window, got, tt.want)
			}
		})
	}
}

func TestClassifyIntegerBoundaries(t *testing.T) {
	for _, tt := range []struct {
		used, window int
		want         Zone
	}{
		{69_999, 200_000, Normal},
		{70_000, 200_000, Elevated},
		{109_999, 200_000, Elevated},
		{110_000, 200_000, High},
		{159_999, 200_000, High},
		{160_000, 200_000, Critical},
		{773_599, 967_000, High},
		{773_600, 967_000, Critical},
	} {
		if got := Classify(tt.used, Limits{Window: tt.window, Backstop: 150_000}); got != tt.want {
			t.Errorf("Classify(%d, %d) = %s, want %s", tt.used, tt.window, got, tt.want)
		}
	}
}

func TestClassifyAbsoluteFloorsFollowTheBackstop(t *testing.T) {
	for _, tt := range []struct {
		used, backstop int
		want           Zone
	}{
		{150_000, 400_000, Normal},
		{266_666, 400_000, Elevated},
		{399_999, 400_000, Elevated},
		{400_000, 400_000, High},
		{66_666, 100_000, Elevated},
		{100_000, 100_000, High},
	} {
		if got := Classify(tt.used, Limits{Window: 1_000_000, Backstop: tt.backstop}); got != tt.want {
			t.Errorf("Classify(%d, backstop %d) = %s, want %s", tt.used, tt.backstop, got, tt.want)
		}
	}
}
