package scaffold

import "testing"

// A hyphen cannot be part of an environment variable or an unquoted Postgres
// database name, so both are derived from the app's name with underscores. A
// name without a hyphen must come out as it always did.
func TestEnvPrefixAndDBName(t *testing.T) {
	cases := []struct{ name, env, db string }{
		{"blog", "BLOG", "blog"},
		{"my_app", "MY_APP", "my_app"},
		{"a", "A", "a"},
		{"app2", "APP2", "app2"},
		{"bogie-console-demo", "BOGIE_CONSOLE_DEMO", "bogie_console_demo"},
		{"my-app_2", "MY_APP_2", "my_app_2"},
		{"a--b", "A__B", "a__b"},
	}
	for _, c := range cases {
		if got := EnvPrefix(c.name); got != c.env {
			t.Errorf("EnvPrefix(%q) = %q, want %q", c.name, got, c.env)
		}
		if got := DBName(c.name); got != c.db {
			t.Errorf("DBName(%q) = %q, want %q", c.name, got, c.db)
		}
	}
}
