package generate

import "testing"

// The secret's header is built from the app's name, and an app name may now
// hold hyphens: they stay word separators, and a name without one is as it was.
func TestAuthHeaderFromAppName(t *testing.T) {
	cases := map[string]string{
		"blog":               "X-Blog-Secret",
		"blog_api":           "X-BlogApi-Secret",
		"bogie-console-demo": "X-Bogie-Console-Demo-Secret",
		"my-app_v2":          "X-My-AppV2-Secret",
	}
	for name, want := range cases {
		if got := (auth{name: name}).header(); got != want {
			t.Errorf("header(%q) = %q, want %q", name, got, want)
		}
	}
}
