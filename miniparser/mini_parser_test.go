package miniparser

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// newTestParser 注册一组常用选项，用于解析相关的集成测试。
// 不含 Required 选项，方便各用例自由组合参数。
func newTestParser() *MiniParser {
	mp := NewMiniParser()
	mp.SetOption(Option{Name: "--verbose", ShortName: "-v"})
	mp.SetOption(Option{Name: "--env", ShortName: "-e", RequiredValue: true})
	mp.SetOption(Option{Name: "--block", ShortName: "-b", OptionalValue: true})
	return mp
}

func mustParse(t *testing.T, mp *MiniParser, args ...string) *ParsedArgs {
	t.Helper()
	pa, err := mp.Parse(args)
	if err != nil {
		t.Fatalf("Parse(%q) unexpected error: %v", args, err)
	}
	return pa
}

func wantPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic, got none")
		}
	}()
	fn()
}

func TestValidOptionName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"--help", true},
		{"--dry-run", true},
		{"--stop-at-first-non-option", true},
		{"--max2", true},
		{"-h", true},
		{"-1", true},

		{"--", false},
		{"", false},
		{"-", false},
		{"help", false},
		{"--Help", false},
		{"--dry_run", false},
		{"--dryRun", false},
		{"--1abc", false},
		{"---foo", false},
		{"--foo-", false},
		{"--foo--bar", false},
		{"--foo bar", false},
		{"--foo=bar", false},
		{"-ab", false},
		{"--help=-x", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidOptionName(tt.name); got != tt.want {
				t.Fatalf("ValidOptionName(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestOptionName(t *testing.T) {
	tests := []struct {
		arg     string
		name    string
		isLong  bool
		isShort bool
	}{
		{"--help", "--help", true, false},
		{"--env=prod", "--env", true, false},
		{"-v", "-v", false, true},
		{"-vb", "-v", false, true},
		{"--", "--", false, true},
		{"-", "", false, false},
		{"", "", false, false},
		{"file", "", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.arg, func(t *testing.T) {
			name, isLong, isShort := optionName(tt.arg)
			if name != tt.name || isLong != tt.isLong || isShort != tt.isShort {
				t.Fatalf("optionName(%q) = (%q,%v,%v), want (%q,%v,%v)",
					tt.arg, name, isLong, isShort, tt.name, tt.isLong, tt.isShort)
			}
		})
	}
}

func TestSetOptionValidationPanics(t *testing.T) {
	tests := []struct {
		name string
		fn   func()
	}{
		{"empty name", func() { NewMiniParser().SetOption(Option{}) }},
		{"terminator as name", func() { NewMiniParser().SetOption(Option{Name: "--"}) }},
		{"short name as name", func() { NewMiniParser().SetOption(Option{Name: "-v"}) }},
		{"long without prefix", func() { NewMiniParser().SetOption(Option{Name: "help"}) }},
		{"uppercase long", func() { NewMiniParser().SetOption(Option{Name: "--Help"}) }},
		{"underscore long", func() { NewMiniParser().SetOption(Option{Name: "--dry_run"}) }},
		{"trailing hyphen", func() { NewMiniParser().SetOption(Option{Name: "--foo-"}) }},
		{"required and optional value", func() {
			NewMiniParser().SetOption(Option{Name: "--x", RequiredValue: true, OptionalValue: true})
		}},
		{"short without prefix", func() {
			NewMiniParser().SetOption(Option{Name: "--x", ShortName: "x"})
		}},
		{"multi-char short", func() {
			NewMiniParser().SetOption(Option{Name: "--x", ShortName: "-xy"})
		}},
		{"long as short", func() {
			NewMiniParser().SetOption(Option{Name: "--x", ShortName: "--y"})
		}},
		{"short conflict with another option", func() {
			mp := NewMiniParser()
			mp.SetOption(Option{Name: "--foo", ShortName: "-f"})
			mp.SetOption(Option{Name: "--bar", ShortName: "-f"})
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantPanic(t, tt.fn)
		})
	}
}

func TestSetOptionOverwritesSameOption(t *testing.T) {
	mp := NewMiniParser()
	mp.SetOption(Option{Name: "--verbose", ShortName: "-v"})

	// 同名同短名重复注册应被允许，并更新属性。
	mp.SetOption(Option{Name: "--verbose", ShortName: "-v", Required: true})
	if _, ok := mp.GetOption("-v"); !ok {
		t.Fatal("short name lost after re-register")
	}
	if _, err := mp.Parse(nil); err == nil || !strings.Contains(err.Error(), "missing required options") {
		t.Fatalf("required flag not applied on overwrite, err=%v", err)
	}

	// 去掉短名重新注册后，旧短名不应残留。
	mp.SetOption(Option{Name: "--verbose"})
	if _, ok := mp.GetOption("-v"); ok {
		t.Fatal("stale short name mapping after re-register without short name")
	}
	// Required 同时被清除。
	if _, err := mp.Parse([]string{"--verbose"}); err != nil {
		t.Fatalf("required flag not cleared on overwrite: %v", err)
	}
}

func TestSetOptionShortReassignedWithinSameOption(t *testing.T) {
	mp := NewMiniParser()
	mp.SetOption(Option{Name: "--verbose", ShortName: "-v"})
	mp.SetOption(Option{Name: "--verbose", ShortName: "-V"})

	if _, ok := mp.GetOption("-v"); ok {
		t.Fatal("old short name still resolves")
	}
	if opt, ok := mp.GetOption("-V"); !ok || opt.Name != "--verbose" {
		t.Fatalf("new short name not registered: %+v, %v", opt, ok)
	}
}

func TestDelOption(t *testing.T) {
	t.Run("by long name", func(t *testing.T) {
		mp := newTestParser()
		mp.DelOption("--verbose")
		if _, ok := mp.GetOption("--verbose"); ok {
			t.Fatal("long name still resolves")
		}
		if _, ok := mp.GetOption("-v"); ok {
			t.Fatal("short name still resolves after deleting by long name")
		}
	})

	t.Run("by short name", func(t *testing.T) {
		mp := newTestParser()
		mp.DelOption("-v")
		if _, ok := mp.GetOption("--verbose"); ok {
			t.Fatal("long name still resolves after deleting by short name")
		}
	})

	t.Run("short name reusable after delete", func(t *testing.T) {
		mp := newTestParser()
		mp.DelOption("--verbose")
		mp.SetOption(Option{Name: "--version", ShortName: "-v"})
		if opt, ok := mp.GetOption("-v"); !ok || opt.Name != "--version" {
			t.Fatalf("short name not reusable: %+v, %v", opt, ok)
		}
	})

	t.Run("removes required and custom parser", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetCustomParser(Option{Name: "--num", Required: true}, func(args []string, i int) (any, int, error) {
			return 1, 1, nil
		})
		mp.DelOption("--num")

		if _, err := mp.Parse([]string{"--num"}); err == nil || !strings.Contains(err.Error(), "unknown option") {
			t.Fatalf("custom parser still registered, err=%v", err)
		}
		if _, err := mp.Parse(nil); err != nil {
			t.Fatalf("required state not cleared: %v", err)
		}
	})

	t.Run("unknown name is a no-op", func(t *testing.T) {
		mp := newTestParser()
		mp.DelOption("--nope")
		mp.DelOption("-z")
		if _, ok := mp.GetOption("--verbose"); !ok {
			t.Fatal("unrelated option was deleted")
		}
	})
}

func TestGetOption(t *testing.T) {
	mp := newTestParser()

	if opt, ok := mp.GetOption("--verbose"); !ok || opt.Name != "--verbose" {
		t.Fatalf("GetOption(long) = %+v, %v", opt, ok)
	}
	if opt, ok := mp.GetOption("-v"); !ok || opt.Name != "--verbose" {
		t.Fatalf("GetOption(short) = %+v, %v", opt, ok)
	}
	if _, ok := mp.GetOption("--nope"); ok {
		t.Fatal("unknown option resolved")
	}
	if _, ok := mp.GetOption("-z"); ok {
		t.Fatal("unknown short option resolved")
	}
}

func TestSetCustomParserNilPanics(t *testing.T) {
	wantPanic(t, func() {
		NewMiniParser().SetCustomParser(Option{Name: "--num"}, nil)
	})
}

func TestSetCustomParserOverridesOption(t *testing.T) {
	mp := NewMiniParser()
	mp.SetOption(Option{Name: "--num"})
	mp.SetCustomParser(Option{Name: "--num"}, func(args []string, i int) (any, int, error) {
		return 7, 1, nil
	})

	pa := mustParse(t, mp, "--num")
	if v, ok, err := CustomV[int](pa, "--num", nil); err != nil || !ok || v != 7 {
		t.Fatalf("custom parser not applied: v=%d ok=%v err=%v", v, ok, err)
	}
}

func TestClone(t *testing.T) {
	mp := NewMiniParser()
	mp.StopAtFirstNonOption = true
	mp.SetOption(Option{Name: "--verbose", ShortName: "-v", Required: true})
	mp.SetCustomParser(Option{Name: "--num"}, func(args []string, i int) (any, int, error) {
		return 1, 1, nil
	})

	clone := mp.Clone()

	if !clone.StopAtFirstNonOption {
		t.Fatal("StopAtFirstNonOption not copied")
	}
	if _, err := clone.Parse(nil); err == nil || !strings.Contains(err.Error(), "missing required options") {
		t.Fatalf("required options not copied, err=%v", err)
	}
	pa := mustParse(t, clone, "--verbose", "--num")
	if _, ok, _ := CustomV[int](pa, "--num", nil); !ok {
		t.Fatal("custom parser not copied")
	}

	// 双向独立：修改任一侧都不影响另一侧。
	clone.SetOption(Option{Name: "--extra"})
	if _, ok := mp.GetOption("--extra"); ok {
		t.Fatal("clone shares state with original")
	}
	mp.SetOption(Option{Name: "--other"})
	if _, ok := clone.GetOption("--other"); ok {
		t.Fatal("original shares state with clone")
	}
}

func TestReset(t *testing.T) {
	mp := newTestParser()
	mp.StopAtFirstNonOption = true
	mp.SetCustomParser(Option{Name: "--num"}, func(args []string, i int) (any, int, error) {
		return 1, 1, nil
	})

	mp.Reset()

	if mp.StopAtFirstNonOption {
		t.Fatal("StopAtFirstNonOption not reset")
	}
	if _, ok := mp.GetOption("--verbose"); ok {
		t.Fatal("options not reset")
	}
	if _, err := mp.Parse([]string{"--verbose"}); err == nil || !strings.Contains(err.Error(), "unknown option") {
		t.Fatalf("parser accepts options after reset, err=%v", err)
	}
	if _, err := mp.Parse([]string{"--num"}); err == nil || !strings.Contains(err.Error(), "unknown option") {
		t.Fatalf("custom parser not reset, err=%v", err)
	}
}

func TestParseLongOptions(t *testing.T) {
	t.Run("flag", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--verbose")
		if !pa.HasFlag("--verbose") {
			t.Fatal("flag not detected")
		}
	})

	t.Run("value with equals", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--env=prod")
		if v, ok, err := pa.StringV("--env"); err != nil || !ok || v != "prod" {
			t.Fatalf("env = %q, %v, %v", v, ok, err)
		}
	})

	t.Run("value in next arg", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--env", "prod")
		if v, _, _ := pa.StringV("--env"); v != "prod" {
			t.Fatalf("env = %q, want prod", v)
		}
	})

	t.Run("optional value omitted", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--block")
		if !pa.HasFlag("--block") {
			t.Fatal("block should be truthy when omitted")
		}
		if v, ok, err := pa.StringV("--block"); err != nil || !ok || v != "" {
			t.Fatalf("block = %q, %v, %v", v, ok, err)
		}
	})

	t.Run("empty value with equals", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--env=")
		if v, ok, err := pa.StringV("--env"); err != nil || !ok || v != "" {
			t.Fatalf("env = %q, %v, %v", v, ok, err)
		}
	})

	t.Run("last one wins", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--env=a", "--env=b")
		if v, _, _ := pa.StringV("--env"); v != "b" {
			t.Fatalf("env = %q, want b", v)
		}
	})

	t.Run("value looks like an option", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--env", "-x")
		if v, _, _ := pa.StringV("--env"); v != "-x" {
			t.Fatalf("env = %q, want -x", v)
		}
	})
}

func TestParseShortOptions(t *testing.T) {
	t.Run("flag", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-v")
		if !pa.HasFlag("--verbose") {
			t.Fatal("short flag not stored under canonical name")
		}
	})

	t.Run("value in next arg", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-e", "prod")
		if v, _, _ := pa.StringV("--env"); v != "prod" {
			t.Fatalf("env = %q, want prod", v)
		}
	})

	t.Run("attached value", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-eprod")
		if v, _, _ := pa.StringV("--env"); v != "prod" {
			t.Fatalf("env = %q, want prod", v)
		}
	})

	t.Run("attached numeric value", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-e42")
		if v, _, _ := pa.StringV("--env"); v != "42" {
			t.Fatalf("env = %q, want 42", v)
		}
	})

	t.Run("grouped flags", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-vb")
		if !pa.HasFlag("--verbose") || !pa.HasFlag("--block") {
			t.Fatal("grouped flags not both set")
		}
	})

	t.Run("grouped with trailing value option", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-veprod")
		if !pa.HasFlag("--verbose") {
			t.Fatal("verbose not set")
		}
		if v, _, _ := pa.StringV("--env"); v != "prod" {
			t.Fatalf("env = %q, want prod", v)
		}
	})

	t.Run("grouped unknown short reports unknown option", func(t *testing.T) {
		_, err := newTestParser().Parse([]string{"-vz"})
		if err == nil || !strings.Contains(err.Error(), "unknown option") {
			t.Fatalf("err = %v, want unknown option", err)
		}
	})
}

func TestParsePositionalAndTerminator(t *testing.T) {
	t.Run("mixed with options preserved", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "foo", "--verbose", "bar", "-e", "prod", "baz")
		want := []string{"foo", "bar", "baz"}
		if got := pa.PositionalArgs(); !slices.Equal(got, want) {
			t.Fatalf("positional = %q, want %q", got, want)
		}
	})

	t.Run("single dash is positional", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "-", "x")
		want := []string{"-", "x"}
		if got := pa.PositionalArgs(); !slices.Equal(got, want) {
			t.Fatalf("positional = %q, want %q", got, want)
		}
	})

	t.Run("terminator stops option parsing", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--verbose", "--", "--env", "x")
		if !pa.HasFlag("--verbose") {
			t.Fatal("verbose not set before terminator")
		}
		if _, ok, _ := pa.StringV("--env"); ok {
			t.Fatal("--env after terminator should not be parsed")
		}
		want := []string{"--env", "x"}
		if got := pa.PositionalArgs(); !slices.Equal(got, want) {
			t.Fatalf("positional = %q, want %q", got, want)
		}
	})

	t.Run("terminator as option value", func(t *testing.T) {
		pa := mustParse(t, newTestParser(), "--env", "--")
		if v, _, _ := pa.StringV("--env"); v != "--" {
			t.Fatalf("env = %q, want --", v)
		}
		if got := pa.PositionalArgs(); len(got) != 0 {
			t.Fatalf("positional = %q, want empty", got)
		}
	})

	t.Run("empty args", func(t *testing.T) {
		pa := mustParse(t, newTestParser())
		if got := pa.PositionalArgs(); len(got) != 0 {
			t.Fatalf("positional = %q, want empty", got)
		}
	})
}

func TestParseStopAtFirstNonOption(t *testing.T) {
	t.Run("stops at first positional", func(t *testing.T) {
		mp := newTestParser()
		mp.StopAtFirstNonOption = true

		pa := mustParse(t, mp, "--verbose", "sub", "--env", "x")
		if !pa.HasFlag("--verbose") {
			t.Fatal("verbose not set")
		}
		if _, ok, _ := pa.StringV("--env"); ok {
			t.Fatal("options after positional should not be parsed")
		}
		want := []string{"sub", "--env", "x"}
		if got := pa.PositionalArgs(); !slices.Equal(got, want) {
			t.Fatalf("positional = %q, want %q", got, want)
		}
	})

	t.Run("option value does not stop parsing", func(t *testing.T) {
		mp := newTestParser()
		mp.StopAtFirstNonOption = true

		pa := mustParse(t, mp, "--env", "prod", "sub", "-v")
		if v, _, _ := pa.StringV("--env"); v != "prod" {
			t.Fatalf("env = %q, want prod", v)
		}
		want := []string{"sub", "-v"}
		if got := pa.PositionalArgs(); !slices.Equal(got, want) {
			t.Fatalf("positional = %q, want %q", got, want)
		}
	})

	t.Run("without flag unknown options after positional error", func(t *testing.T) {
		_, err := newTestParser().Parse([]string{"sub", "-z"})
		if err == nil || !strings.Contains(err.Error(), "unknown option") {
			t.Fatalf("err = %v, want unknown option", err)
		}
	})
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"unknown long", []string{"--nope"}, "unknown option"},
		{"unknown short", []string{"-z"}, "unknown option"},
		{"flag with value", []string{"--verbose=1"}, "does not accept a value"},
		{"missing long value", []string{"--env"}, "requires a value"},
		{"missing short value", []string{"-e"}, "requires a value"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newTestParser().Parse(tt.args)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseRequiredOptions(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetOption(Option{Name: "--name", Required: true})

		_, err := mp.Parse(nil)
		if err == nil || !strings.Contains(err.Error(), "missing required options: [--name]") {
			t.Fatalf("err = %v, want missing required options", err)
		}
	})

	t.Run("satisfied by short name", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetOption(Option{Name: "--name", ShortName: "-n", Required: true})

		pa := mustParse(t, mp, "-n")
		if !pa.HasFlag("--name") {
			t.Fatal("required flag not satisfied by short name")
		}
	})

	t.Run("satisfied by custom parser", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetCustomParser(Option{Name: "--num", Required: true}, func(args []string, i int) (any, int, error) {
			return 1, 1, nil
		})

		pa := mustParse(t, mp, "--num")
		if v, ok, _ := CustomV[int](pa, "--num", nil); !ok || v != 1 {
			t.Fatalf("custom value = %d, %v", v, ok)
		}
	})

	t.Run("reports every missing option", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetOption(Option{Name: "--a", Required: true})
		mp.SetOption(Option{Name: "--b", Required: true})

		_, err := mp.Parse(nil)
		if err == nil || !strings.Contains(err.Error(), "--a") || !strings.Contains(err.Error(), "--b") {
			t.Fatalf("err = %v, want both --a and --b reported", err)
		}
	})
}

func TestParseCustomParser(t *testing.T) {
	// 自定义解析器读取紧随选项后的一个整数参数。
	numParser := func(args []string, i int) (any, int, error) {
		if i+1 >= len(args) {
			return nil, 1, strconv.ErrSyntax
		}
		n, err := strconv.Atoi(args[i+1])
		if err != nil {
			return nil, 2, err
		}
		return n, 2, nil
	}

	t.Run("consumes following args", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetCustomParser(Option{Name: "--num"}, numParser)

		pa := mustParse(t, mp, "--num", "42", "tail")
		if v, ok, err := CustomV[int](pa, "--num", nil); err != nil || !ok || v != 42 {
			t.Fatalf("num = %d, %v, %v", v, ok, err)
		}
		if got := pa.PositionalArgs(); !slices.Equal(got, []string{"tail"}) {
			t.Fatalf("positional = %q, want [tail]", got)
		}
	})

	t.Run("short name stores under canonical name", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetCustomParser(Option{Name: "--num", ShortName: "-n"}, numParser)

		pa := mustParse(t, mp, "-n", "7")
		if v, ok, _ := CustomV[int](pa, "--num", nil); !ok || v != 7 {
			t.Fatalf("num = %d, %v, want 7 via canonical name", v, ok)
		}
		if _, ok, _ := CustomV[int](pa, "-n", nil); ok {
			t.Fatal("value stored under short name, want canonical name")
		}
	})

	t.Run("error propagates", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetCustomParser(Option{Name: "--num"}, numParser)

		if _, err := mp.Parse([]string{"--num", "abc"}); err == nil {
			t.Fatal("expected error from custom parser")
		}
	})

	t.Run("zero consumed panics", func(t *testing.T) {
		mp := NewMiniParser()
		mp.SetCustomParser(Option{Name: "--num"}, func(args []string, i int) (any, int, error) {
			return 1, 0, nil
		})

		wantPanic(t, func() {
			_, _ = mp.Parse([]string{"--num"})
		})
	})
}

func TestParsedArgsGetters(t *testing.T) {
	pa := &ParsedArgs{
		positionalArgs: []string{"a", "b"},
		options: map[string]parsedOption{
			"--flag":   {Name: "--flag"},
			"--opt":    {Name: "--opt", OptionalValue: true},
			"--str":    {Name: "--str", Value: "hello", HasValue: true, RequiredValue: true},
			"--upper":  {Name: "--upper", Value: "TRUE", HasValue: true, OptionalValue: true},
			"--false":  {Name: "--false", Value: "false", HasValue: true, OptionalValue: true},
			"--bad":    {Name: "--bad", Value: "xyz", HasValue: true, OptionalValue: true},
			"--int":    {Name: "--int", Value: "42", HasValue: true, RequiredValue: true},
			"--intbad": {Name: "--intbad", Value: "4x", HasValue: true, RequiredValue: true},
			"--int64":  {Name: "--int64", Value: "9223372036854775807", HasValue: true, RequiredValue: true},
			"--float":  {Name: "--float", Value: "-3.5", HasValue: true, RequiredValue: true},
		},
		restArgs: map[string]any{"--num": 7},
	}

	t.Run("BoolV", func(t *testing.T) {
		tests := []struct {
			name     string
			value    bool
			hasValue bool
			hasErr   bool
		}{
			{"--flag", true, true, false},
			{"--upper", true, true, false},
			{"--false", false, true, false},
			{"--bad", false, true, true},
			{"--missing", false, false, false},
		}
		for _, tt := range tests {
			v, ok, err := pa.BoolV(tt.name)
			if v != tt.value || ok != tt.hasValue || (err != nil) != tt.hasErr {
				t.Fatalf("BoolV(%q) = %v,%v,%v; want %v,%v,err=%v",
					tt.name, v, ok, err, tt.value, tt.hasValue, tt.hasErr)
			}
		}
	})

	t.Run("HasFlag", func(t *testing.T) {
		tests := map[string]bool{
			"--flag":    true,
			"--upper":   true,
			"--opt":     true,
			"--false":   false,
			"--bad":     false,
			"--missing": false,
		}
		for name, want := range tests {
			if got := pa.HasFlag(name); got != want {
				t.Fatalf("HasFlag(%q) = %v, want %v", name, got, want)
			}
		}
	})

	t.Run("StringV", func(t *testing.T) {
		if v, ok, err := pa.StringV("--str"); err != nil || !ok || v != "hello" {
			t.Fatalf("StringV(--str) = %q,%v,%v", v, ok, err)
		}
		if _, ok, err := pa.StringV("--flag"); err == nil || !ok {
			t.Fatal("StringV on flag should error")
		}
		if v, ok, err := pa.StringV("--opt"); err != nil || !ok || v != "" {
			t.Fatalf("StringV(--opt) = %q,%v,%v", v, ok, err)
		}
		if v, ok, err := pa.StringV("--missing"); err != nil || ok || v != "" {
			t.Fatalf("StringV(--missing) = %q,%v,%v", v, ok, err)
		}
	})

	t.Run("IntV", func(t *testing.T) {
		if v, ok, err := pa.IntV("--int"); err != nil || !ok || v != 42 {
			t.Fatalf("IntV(--int) = %d,%v,%v", v, ok, err)
		}
		if _, ok, err := pa.IntV("--flag"); err == nil || !ok {
			t.Fatal("IntV on flag should error")
		}
		if _, ok, err := pa.IntV("--intbad"); err == nil || !ok {
			t.Fatal("IntV on invalid value should error")
		}
		if v, ok, err := pa.IntV("--missing"); err != nil || ok || v != 0 {
			t.Fatalf("IntV(--missing) = %d,%v,%v", v, ok, err)
		}
	})

	t.Run("Int64V", func(t *testing.T) {
		if v, ok, err := pa.Int64V("--int64"); err != nil || !ok || v != 9223372036854775807 {
			t.Fatalf("Int64V(--int64) = %d,%v,%v", v, ok, err)
		}
		if _, ok, err := pa.Int64V("--intbad"); err == nil || !ok {
			t.Fatal("Int64V on invalid value should error")
		}
		if _, ok, err := pa.Int64V("--flag"); err == nil || !ok {
			t.Fatal("Int64V on flag should error")
		}
		if _, ok, err := pa.Int64V("--missing"); err != nil || ok {
			t.Fatal("Int64V on missing should be zero value")
		}
	})

	t.Run("FloatV", func(t *testing.T) {
		if v, ok, err := pa.FloatV("--float"); err != nil || !ok || v != -3.5 {
			t.Fatalf("FloatV(--float) = %v,%v,%v", v, ok, err)
		}
		if _, ok, err := pa.FloatV("--intbad"); err == nil || !ok {
			t.Fatal("FloatV on invalid value should error")
		}
		if _, ok, err := pa.FloatV("--flag"); err == nil || !ok {
			t.Fatal("FloatV on flag should error")
		}
		if _, ok, err := pa.FloatV("--missing"); err != nil || ok {
			t.Fatal("FloatV on missing should be zero value")
		}
	})

	t.Run("CustomV", func(t *testing.T) {
		if v, ok, err := CustomV[int](pa, "--num", nil); err != nil || !ok || v != 7 {
			t.Fatalf("CustomV(--num) = %d,%v,%v", v, ok, err)
		}
		if _, ok, err := CustomV[string](pa, "--num", nil); err == nil || !ok {
			t.Fatal("type mismatch should error")
		}
		if v, ok, err := CustomV[int](pa, "--missing", nil); err != nil || ok || v != 0 {
			t.Fatalf("CustomV(--missing) = %d,%v,%v", v, ok, err)
		}
		if v, ok, err := CustomV[int](pa, "--num", func(n int) bool { return n > 10 }); err != nil || ok || v != 7 {
			t.Fatalf("predicate false: %d,%v,%v", v, ok, err)
		}
		if v, ok, err := CustomV[int](pa, "--num", func(n int) bool { return n == 7 }); err != nil || !ok || v != 7 {
			t.Fatalf("predicate true: %d,%v,%v", v, ok, err)
		}
	})

	t.Run("PositionalArgsIsACopy", func(t *testing.T) {
		got := pa.PositionalArgs()
		if !slices.Equal(got, []string{"a", "b"}) {
			t.Fatalf("positional = %q", got)
		}
		got[0] = "mutated"
		if !slices.Equal(pa.PositionalArgs(), []string{"a", "b"}) {
			t.Fatal("PositionalArgs exposes internal slice")
		}
	})
}
