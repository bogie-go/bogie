package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewNameRule(t *testing.T) {
	valid := []string{"blog", "a", "my_app", "my-app", "bogie-console-demo", "app2", "a1_", "a_", "a-b-c", "x--y"}
	invalid := []string{"", "-app", "app-", "a-", "My-App", "Blog", "1app", "_app", "my app", "my.app", "my/app", "app!", "é"}
	for _, name := range valid {
		if !namePattern.MatchString(name) {
			t.Errorf("%q is rejected; want it accepted", name)
		}
	}
	for _, name := range invalid {
		if namePattern.MatchString(name) {
			t.Errorf("%q is accepted; want it rejected", name)
		}
	}
}

func TestNewRejectsABadNameAndSaysWhy(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"app-", "My-App", "1app"} {
		err := New([]string{name, "--skip-tidy"}, &bytes.Buffer{})
		if err == nil {
			t.Fatalf("new %q succeeded", name)
		}
		for _, want := range []string{name, "hyphens", "starting with a letter", "not ending in a hyphen"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("new %q: error %q does not mention %q", name, err, want)
			}
		}
		if _, statErr := os.Stat(name); statErr == nil {
			t.Errorf("new %q wrote a directory", name)
		}
	}
}

// A hyphenated app is made as typed for the directory, module, binary, image
// and service, and with underscores wherever a hyphen cannot go: the
// environment variables and the Postgres databases.
func TestNewHyphenatedApp(t *testing.T) {
	t.Chdir(t.TempDir())
	const name = "bogie-console-demo"
	if err := New([]string{name, "--skip-tidy"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(name, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	has := func(rel string, want ...string) {
		t.Helper()
		got := read(rel)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s lacks %q", rel, w)
			}
		}
	}
	lacks := func(rel string, bad ...string) {
		t.Helper()
		got := read(rel)
		for _, w := range bad {
			if strings.Contains(got, w) {
				t.Errorf("%s has %q", rel, w)
			}
		}
	}

	// As typed.
	has("bogie.toml", `name = "bogie-console-demo"`, `module = "bogie-console-demo"`)
	has("go.mod", "module bogie-console-demo\n")
	has("Makefile", "go build -o bin/bogie-console-demo .", "docker exec -it bogie-console-demo-db psql -U postgres -d bogie_console_demo_development")
	has("docker-compose.yml", "name: bogie-console-demo-service", "container_name: bogie-console-demo-db", "POSTGRES_DB: bogie_console_demo_development", "-d bogie_console_demo_development")
	has("Dockerfile", "-o /out/bogie-console-demo .", "adduser -D -u 10001 bogie-console-demo", "USER bogie-console-demo", "COPY --from=builder /out/bogie-console-demo /usr/local/bin/bogie-console-demo", `ENTRYPOINT ["bogie-console-demo"]`)
	has("config/deploy.yml", "service: bogie-console-demo", "image: CHANGE-ME/bogie-console-demo", "staging-bogie-console-demo.example.com")
	has("config/deploy.production.yml", "service: bogie-console-demo", "- bogie-console-demo.example.com")
	has("lib/logger/logger.go", `"service", "bogie-console-demo"`)
	has("app/application.go", `"bogie-console-demo/config"`)

	// Underscored: the environment variables.
	has("config/config.go",
		`EnvVar         = "BOGIE_CONSOLE_DEMO_ENV"`,
		`CredentialsVar = "BOGIE_CONSOLE_DEMO_CREDENTIALS"`,
		`MasterKeyVar = "BOGIE_CONSOLE_DEMO_MASTER_KEY"`,
		`ConfigDirVar = "BOGIE_CONSOLE_DEMO_CONFIG_DIR"`,
		`TestDatabaseURLVar = "BOGIE_CONSOLE_DEMO_TEST_DATABASE_URL"`)
	has("Makefile", "BOGIE_CONSOLE_DEMO_ENV=test go test")
	has("bin/ci", "export BOGIE_CONSOLE_DEMO_ENV=test")
	has("config/deploy.yml", "BOGIE_CONSOLE_DEMO_ENV: production", "BOGIE_CONSOLE_DEMO_CREDENTIALS: staging", "- BOGIE_CONSOLE_DEMO_MASTER_KEY")
	has(".kamal/secrets", "BOGIE_CONSOLE_DEMO_MASTER_KEY=")
	has("Dockerfile", "BOGIE_CONSOLE_DEMO_MASTER_KEY")

	// Underscored: the databases.
	has("config/config.go", `localhost:5440/bogie_console_demo_" + env`)
	has("config/config.go", `SecretKeyBase string`, "`mapstructure:\"secret_key_base\"`")
	has("config/config_test.go", "bogie_console_demo_test", "bogie_console_demo_development")

	// And no hyphen where one cannot go: an environment variable, a database.
	for _, rel := range []string{"config/config.go", "config/config_test.go", "Makefile", "bin/ci", "docker-compose.yml", "config/deploy.yml", "README.md", "Dockerfile", "app/services/database/database_test.go"} {
		lacks(rel, "BOGIE-CONSOLE-DEMO", "bogie-console-demo_development", "bogie-console-demo_test", "bogie-console-demo_staging", "bogie-console-demo_production")
	}
	if strings.Contains(read("config/config.go"), "BOGIE_CONSOLE_DEMO-") {
		t.Error("an environment variable keeps a hyphen")
	}

	// The credentials file: sealed with the underscored database name, and
	// the tool resolves the same URL the app would, and the env prefix it
	// reads is the underscored one.
	clearDBEnv(t, "BOGIE_CONSOLE_DEMO")
	root, err := filepath.Abs(name)
	if err != nil {
		t.Fatal(err)
	}
	got, err := databaseURL(root, name)
	if err != nil {
		t.Fatal(err)
	}
	if want := "postgres://postgres:postgres@localhost:5440/bogie_console_demo_development?sslmode=disable"; got != want {
		t.Errorf("databaseURL (development, from the credentials) = %q, want %q", got, want)
	}
	t.Setenv("BOGIE_CONSOLE_DEMO_ENV", "test")
	got, err = databaseURL(root, name)
	if err != nil {
		t.Fatal(err)
	}
	if want := "postgres://postgres:postgres@localhost:5440/bogie_console_demo_test?sslmode=disable"; got != want {
		t.Errorf("databaseURL (test) = %q, want %q", got, want)
	}
	if got, want := defaultDatabaseURL(name, "development"), "postgres://postgres:postgres@localhost:5440/bogie_console_demo_development?sslmode=disable"; got != want {
		t.Errorf("defaultDatabaseURL = %q, want %q", got, want)
	}
}

// A name without a hyphen is as it always was.
func TestNewUnhyphenatedAppIsUnchanged(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := New([]string{"blog", "--skip-tidy"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("blog/config/config.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`EnvVar         = "BLOG_ENV"`, `localhost:5440/blog_" + env`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("config.go lacks %q", want)
		}
	}
}

// bogie server reads <PREFIX>_ENV to decide whether to reload; a hyphenated
// app's is the underscored one, since that is the one a shell can set.
func TestReloadReadsTheUnderscoredEnvPrefix(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(Marker, "bogie = \"0.1.0\"\nname = \"bogie-console-demo\"\nmodule = \"bogie-console-demo\"\n")
	write(airConfig, "root = \".\"\n")
	write("go.mod", "module bogie-console-demo\n\ngo 1.25\n\ntool (\n\t"+airModule+"\n)\n")

	t.Setenv("BOGIE_CONSOLE_DEMO_ENV", "")
	if steps, _ := reloadSteps(root, "server", nil); steps == nil {
		t.Error("development does not reload")
	}
	t.Setenv("BOGIE_CONSOLE_DEMO_ENV", "production")
	if steps, _ := reloadSteps(root, "server", nil); steps != nil {
		t.Error("BOGIE_CONSOLE_DEMO_ENV=production reloads; want the plain binary")
	}
}
