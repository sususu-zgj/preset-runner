package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rconfig "github.com/sususu-zgj/preset-runner/internal/config"
)

const runSampleConfig = `{
  "version": "v0.1.0",
  "envs": [
    {"name": "dev", "path": "/dev"},
    {"name": "prod", "path": "/prod"}
  ],
  "aliases": [
    {"name": "build", "path": "go.exe", "blocked": true, "default.args": ["build"], "default.env": "dev"},
    {"name": "plain", "path": "app.exe"}
  ]
}`

// setupConfigContent 在独立临时目录写入指定配置，并把配置基准目录指向该目录。
func setupConfigContent(t *testing.T, content string) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)

	origExecutableDir := executableDir
	executableDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { executableDir = origExecutableDir })

	if err := os.WriteFile(defaultConfigFile, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// setupRunConfig 在独立临时目录写入配置并切换工作目录。
func setupRunConfig(t *testing.T) {
	t.Helper()
	setupConfigContent(t, runSampleConfig)
}

func loadRunConfig(t *testing.T) *rconfig.RunConfig {
	t.Helper()
	rc := rconfig.NewRunConfig(defaultConfigFile)
	if err := rc.Load(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	return rc
}

func wantErrContains(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("error %q does not contain %q", err, substr)
	}
}

// runExecConfig 含一个以 cmd 为基础、可真实执行且无副作用的别名，用于验证 launch 链路。
const runExecConfig = `{
  "version": "v0.1.0",
  "envs": [],
  "aliases": [
    {"name": "ok", "path": "cmd", "blocked": true, "default.args": ["/c", "exit", "0"]}
  ]
}`

const runMultiAliasConfig = `{
  "version": "v0.1.0",
  "envs": [],
  "aliases": [
    {"name": "first", "path": "cmd", "blocked": true, "default.args": ["/c", "echo first>>order.txt"]},
    {"name": "second", "path": "cmd", "blocked": true, "default.args": ["/c", "echo second>>order.txt"]}
  ]
}`

func TestRunCommand(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		setupConfigContent(t, runExecConfig)
		if err := runCommand([]string{"ok"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("alias name is first argument", func(t *testing.T) {
		setupConfigContent(t, runExecConfig)
		if err := runCommand([]string{"ok", "--block=true"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("unknown alias", func(t *testing.T) {
		setupRunConfig(t)
		if err := runCommand([]string{"nope"}); err == nil {
			t.Fatal("expected error for unknown alias")
		}
	})

	t.Run("second alias unknown propagates makeAlias error", func(t *testing.T) {
		setupRunConfig(t)
		wantErrContains(t, runCommand([]string{"build", "extra"}), `alias "extra" not found`)
	})

	t.Run("multiple aliases run in order", func(t *testing.T) {
		setupConfigContent(t, runMultiAliasConfig)
		if err := runCommand([]string{"first", "second"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		data, err := os.ReadFile("order.txt")
		if err != nil {
			t.Fatalf("read order file: %v", err)
		}
		got := strings.ReplaceAll(strings.TrimSpace(string(data)), "\r\n", "\n")
		if got != "first\nsecond" {
			t.Fatalf("order = %q, want first then second", got)
		}
	})

	t.Run("second alias option error before launch", func(t *testing.T) {
		setupConfigContent(t, runMultiAliasConfig)
		wantErrContains(t, runCommand([]string{"first", "second", "--nope"}), "unknown option")
		if _, err := os.Stat("order.txt"); !os.IsNotExist(err) {
			t.Fatalf("no alias should be launched on parse error, stat err = %v", err)
		}
	})
}

// makeOneAlias 调用 makeAlias 并要求解析不报错。
func makeOneAlias(t *testing.T, name string, args []string) (Alias, []string) {
	t.Helper()
	a, rest, err := makeAlias(name, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return a, rest
}

func TestMakeAlias(t *testing.T) {
	t.Run("no flags keeps defaults", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", nil)
		if a.Path != "go.exe" || !a.Blocked || !slices.Equal(a.DefaultArgs, []string{"build"}) {
			t.Fatalf("alias unexpectedly changed: %+v", a)
		}
	})

	t.Run("unknown alias", func(t *testing.T) {
		setupRunConfig(t)
		_, _, err := makeAlias("nope", nil)
		wantErrContains(t, err, `alias "nope" not found`)
	})

	t.Run("returns remaining positional args", func(t *testing.T) {
		setupRunConfig(t)
		a, rest := makeOneAlias(t, "build", []string{"--block=false", "plain", "--block"})
		if a.Blocked {
			t.Fatal("options after the next alias must not apply to the current alias")
		}
		if want := []string{"plain", "--block"}; !slices.Equal(rest, want) {
			t.Fatalf("remaining = %q, want %q", rest, want)
		}
	})

	t.Run("unknown option", func(t *testing.T) {
		setupRunConfig(t)
		_, _, err := makeAlias("build", []string{"--nope"})
		wantErrContains(t, err, "unknown option")
	})

	t.Run("env resolves registered env to path", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--env", "prod"})
		if a.DefaultEnv != "/prod" {
			t.Fatalf("default env = %q, want /prod", a.DefaultEnv)
		}
	})

	t.Run("unregistered env used as-is", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--env", "literal"})
		if a.DefaultEnv != "literal" {
			t.Fatalf("default env = %q, want literal", a.DefaultEnv)
		}
	})

	t.Run("raw-env keeps name", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--env", "prod", "--raw-env"})
		if a.DefaultEnv != "prod" {
			t.Fatalf("default env = %q, want prod", a.DefaultEnv)
		}
	})

	t.Run("reg-env with registered env", func(t *testing.T) {
		setupRunConfig(t)
		if _, _, err := makeAlias("build", []string{"--env", "prod", "--reg-env"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("reg-env without env uses alias default", func(t *testing.T) {
		setupRunConfig(t)
		if _, _, err := makeAlias("build", []string{"--reg-env"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("reg-env rejects unregistered env", func(t *testing.T) {
		setupRunConfig(t)
		_, _, err := makeAlias("build", []string{"--env", "literal", "--reg-env"})
		wantErrContains(t, err, `env "literal" not found`)
	})

	t.Run("reg-env conflicts with raw-env", func(t *testing.T) {
		setupRunConfig(t)
		_, _, err := makeAlias("build", []string{"--reg-env", "--raw-env"})
		wantErrContains(t, err, "cannot be used with")
	})

	t.Run("block set true", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "plain", []string{"--block"})
		if !a.Blocked {
			t.Fatal("blocked should be true")
		}
	})

	t.Run("block set false", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--block=false"})
		if a.Blocked {
			t.Fatal("blocked should be false")
		}
	})

	t.Run("invalid block value", func(t *testing.T) {
		setupRunConfig(t)
		_, _, err := makeAlias("build", []string{"--block=maybe"})
		wantErrContains(t, err, "invalid boolean value")
	})

	t.Run("args replace defaults", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--args", "run", "-x"})
		if !slices.Equal(a.DefaultArgs, []string{"run", "-x"}) {
			t.Fatalf("default args = %q, want [run -x]", a.DefaultArgs)
		}
	})

	t.Run("args consumes remaining aliases", func(t *testing.T) {
		setupRunConfig(t)
		a, rest := makeOneAlias(t, "build", []string{"--args", "run", "plain"})
		if !slices.Equal(a.DefaultArgs, []string{"run", "plain"}) {
			t.Fatalf("default args = %q, want [run plain]", a.DefaultArgs)
		}
		if len(rest) != 0 {
			t.Fatalf("remaining = %q, want empty", rest)
		}
	})

	t.Run("args with default-args appends", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--default-args", "--args", "run"})
		if !slices.Equal(a.DefaultArgs, []string{"build", "run"}) {
			t.Fatalf("default args = %q, want [build run]", a.DefaultArgs)
		}
	})

	t.Run("args does not mutate config", func(t *testing.T) {
		setupRunConfig(t)
		if _, _, err := makeAlias("build", []string{"--args", "run"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if a, _ := loadRunConfig(t).Alias("build"); !slices.Equal(a.DefaultArgs, []string{"build"}) {
			t.Fatalf("config should be untouched, default args = %q", a.DefaultArgs)
		}
	})

	t.Run("empty args sets empty slice", func(t *testing.T) {
		setupRunConfig(t)
		a, _ := makeOneAlias(t, "build", []string{"--args"})
		if len(a.DefaultArgs) != 0 {
			t.Fatalf("default args = %q, want empty", a.DefaultArgs)
		}
	})

	t.Run("missing env value", func(t *testing.T) {
		setupRunConfig(t)
		_, _, err := makeAlias("build", []string{"--env"})
		wantErrContains(t, err, "requires a value")
	})
}

func TestResolvePathUsesExecutableDir(t *testing.T) {
	dir := t.TempDir()
	orig := executableDir
	executableDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { executableDir = orig })

	got, err := resolvePath("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(dir, defaultConfigFile); got != want {
		t.Fatalf("resolvePath(\"\") = %q, want %q", got, want)
	}

	got, err = resolvePath("custom.json")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := filepath.Join(dir, "custom.json"); got != want {
		t.Fatalf("resolvePath(custom.json) = %q, want %q", got, want)
	}
}

func TestResolvePathError(t *testing.T) {
	orig := executableDir
	executableDir = func() (string, error) { return "", errors.New("boom") }
	t.Cleanup(func() { executableDir = orig })

	if _, err := resolvePath(""); err == nil {
		t.Fatal("expected error when executable dir lookup fails")
	}
}

func TestResolveCommandPath(t *testing.T) {
	cwd, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		in   string
		want string
	}{
		{"git", "git"},
		{"prog.exe", "prog.exe"},
		{"", ""},
		{".", cwd},
		{"..", filepath.Dir(cwd)},
		{`E:foo`, `E:foo`},
		{`C:foo`, `C:foo`},
		{`C:\tools\run.exe`, `C:\tools\run.exe`},
		{"bin/run", filepath.Join(cwd, "bin", "run")},
		{`sub\run.exe`, filepath.Join(cwd, "sub", "run.exe")},
		{`..\..\x`, filepath.Join(filepath.Dir(filepath.Dir(cwd)), "x")},
	}
	for _, tt := range tests {
		got, err := resolveCommandPath(tt.in)
		if err != nil {
			t.Fatalf("resolveCommandPath(%q) error: %v", tt.in, err)
		}
		if got != tt.want {
			t.Errorf("resolveCommandPath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestAliasAndEnvResolvePath(t *testing.T) {
	dir := t.TempDir()
	orig := executableDir
	executableDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { executableDir = orig })

	absOf := func(p string) string {
		t.Helper()
		want, err := filepath.Abs(p)
		if err != nil {
			t.Fatal(err)
		}
		return want
	}

	if err := env([]string{"add", "dev", `bin\prog.exe`}); err != nil {
		t.Fatal(err)
	}
	if err := env([]string{"add", "bare", "notepad"}); err != nil {
		t.Fatal(err)
	}
	if err := alias([]string{"add", "a1", `bin\prog.exe`, "--env", `wrap\w.exe`}); err != nil {
		t.Fatal(err)
	}
	if err := alias([]string{"set", "a1", "--path", `..\up\x.exe`, "--env", "dev"}); err != nil {
		t.Fatal(err)
	}

	rc := rconfig.NewRunConfig(filepath.Join(dir, defaultConfigFile))
	if err := rc.Load(); err != nil {
		t.Fatal(err)
	}

	if e, _ := rc.Env("dev"); e.Path != absOf(`bin\prog.exe`) {
		t.Errorf("env dev path = %q, want %q", e.Path, absOf(`bin\prog.exe`))
	}
	if e, _ := rc.Env("bare"); e.Path != "notepad" {
		t.Errorf("env bare path = %q, want notepad", e.Path)
	}
	a, ok := rc.Alias("a1")
	if !ok {
		t.Fatal("alias a1 not found")
	}
	if want := absOf(`..\up\x.exe`); a.Path != want {
		t.Errorf("alias path = %q, want %q", a.Path, want)
	}
	if a.DefaultEnv != "dev" {
		t.Errorf("alias default env = %q, want dev", a.DefaultEnv)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	fn()

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestListOutput(t *testing.T) {
	dir := t.TempDir()
	orig := executableDir
	executableDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { executableDir = orig })

	cfg := `{"version":"v0.1.0","envs":[{"name":"py","path":"a.exe"}],"aliases":[{"name":"tool","path":"b.exe","default.args":["-v"],"default.env":"py"}]}`
	if err := os.WriteFile(filepath.Join(dir, defaultConfigFile), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}

	names := captureStdout(t, func() {
		if err := list(nil); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(names, "  py\n") {
		t.Errorf("list should print env name only, got:\n%s", names)
	}
	if !strings.Contains(names, "  tool\n") {
		t.Errorf("list should print alias name only, got:\n%s", names)
	}
	if strings.Contains(names, "path") || strings.Contains(names, "blocked") {
		t.Errorf("list should not print details without --detail, got:\n%s", names)
	}

	details := captureStdout(t, func() {
		if err := list([]string{"--detail"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(details, "name          py") || !strings.Contains(details, "path          a.exe") {
		t.Errorf("list --detail should print env details, got:\n%s", details)
	}
	if !strings.Contains(details, "default.env   py") {
		t.Errorf("list --detail should print alias details, got:\n%s", details)
	}
}
