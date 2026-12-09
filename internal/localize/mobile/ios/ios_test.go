package ios

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/project-init/devex/internal/localize/catalog"
	"github.com/project-init/devex/internal/localize/config"
	"github.com/project-init/devex/internal/ui"
)

func TestGenerate(t *testing.T) {
	root := t.TempDir()
	localesDir := filepath.Join(root, "locales")
	outputDir := filepath.Join(root, "output")

	writeTestFile(t, filepath.Join(localesDir, "en-US", catalog.OutFile), `{
  "language": "en-US",
  "messages": [
    {"id": "Welcome, {Email}", "translation": "Welcome, {Email}"},
    {"id": "Sign in", "translation": "Sign in"},
    {"id": "Web only", "translation": "Web only"},
    {"id": ["codeSentText", "{Count} digits sent to {Email}"], "message": "{Count} digits sent to {Email}", "translation": "{Count} digits sent to {Email}"}
  ]
}
`)
	writeTestFile(t, filepath.Join(localesDir, "es-US", catalog.OutFile), `{
  "language": "es-US",
  "messages": [
    {"id": "Sign in", "translation": "Iniciar sesión"},
    {"id": "Welcome, {Email}", "translation": ""}
  ]
}
`)
	writeTestFile(t, filepath.Join(outputDir, "l10n-stale.json"), "stale")
	writeTestFile(t, filepath.Join(outputDir, "keep.json"), "keep")
	writeTestFile(t, filepath.Join(localesDir, ".DS_Store"), "junk")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := Generate(
		localesDir,
		config.IOSConfiguration{OutputDir: outputDir},
		ui.NewWithStreams(nil, &stdout, &stderr, ui.Options{}),
	)
	if err != nil {
		t.Fatalf("generate() error = %v", err)
	}

	assertTestFile(t, filepath.Join(outputDir, "l10n-en-US.json"), `{
  "language": "en-US",
  "messages": {
    "Welcome, {Email}": "Welcome, {Email}",
    "Sign in": "Sign in",
    "Web only": "Web only",
    "codeSentText": "{Count} digits sent to {Email}"
  }
}
`)
	assertTestFile(t, filepath.Join(outputDir, "l10n-es-US.json"), `{
  "language": "es-US",
  "messages": {
    "Sign in": "Iniciar sesión"
  }
}
`)
	if _, err := os.Stat(filepath.Join(outputDir, "l10n-stale.json")); !os.IsNotExist(err) {
		t.Errorf("stale bundle was not removed")
	}
	assertTestFile(t, filepath.Join(outputDir, "keep.json"), "keep")
	if !strings.Contains(stderr.String(), "l10n-en-US.json (4 messages)") {
		t.Errorf("stderr = %q", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", stdout.String())
	}
}

func TestGenerateValidatesCatalog(t *testing.T) {
	tests := []struct {
		name      string
		catalog   string
		wantError string
	}{
		{
			name: "plural translation",
			catalog: `{"language":"en-US","messages":[{
  "id":"Items","translation":{"one":"Item","other":"Items"}
}]}`,
			wantError: "contains plural/select translations",
		},
		{
			name: "unexpected placeholder",
			catalog: `{"language":"en-US","messages":[{
  "id":"Welcome","translation":"Welcome, {Name}"
}]}`,
			wantError: "placeholders their source message lacks",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			localesDir := filepath.Join(root, "locales")
			writeTestFile(t, filepath.Join(localesDir, "en-US", catalog.OutFile), tt.catalog)

			err := Generate(
				localesDir,
				config.IOSConfiguration{OutputDir: filepath.Join(root, "output")},
				ui.NewWithStreams(nil, &bytes.Buffer{}, &bytes.Buffer{}, ui.Options{}),
			)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("generate() error = %v, want containing %q", err, tt.wantError)
			}
		})
	}
}

func writeTestFile(t *testing.T, path string, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertTestFile(t *testing.T, path string, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s contents =\n%s\nwant:\n%s", path, got, want)
	}
}
