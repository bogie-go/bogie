package commands

import "testing"

func TestExpandKnowsTheShortForms(t *testing.T) {
	cases := map[string]string{"s": "server", "t": "test", "g": "generate", "d": "destroy", "c": "console", "r": "recipe", "server": "server", "db:migrate": "db:migrate", "x": "x"}
	for in, want := range cases {
		if got := Expand(in); got != want {
			t.Errorf("Expand(%q) = %q, want %q", in, got, want)
		}
	}
}
