package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestShellExecuteInfoSize(t *testing.T) {
	// 锁定 SHELLEXECUTEINFOW 在 64 位下的 ABI 大小。
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit only")
	}
	if got := unsafe.Sizeof(shellExecuteInfo{}); got != 112 {
		t.Fatalf("shellExecuteInfo size = %d, want 112", got)
	}
}

func TestBuildCommand(t *testing.T) {
	tests := []struct {
		name    string
		alias   Alias
		want    []string
		wantErr bool
	}{
		{
			name:  "env path args",
			alias: Alias{Name: "a", Path: "prog.exe", DefaultEnv: "wrapper.exe", DefaultArgs: []string{"x", "y"}},
			want:  []string{"wrapper.exe", "prog.exe", "x", "y"},
		},
		{
			name:  "no env",
			alias: Alias{Name: "a", Path: "prog.exe", DefaultArgs: []string{"x"}},
			want:  []string{"prog.exe", "x"},
		},
		{
			name:  "no args",
			alias: Alias{Name: "a", Path: "prog.exe"},
			want:  []string{"prog.exe"},
		},
		{
			name:  "empty args slice",
			alias: Alias{Name: "a", Path: "prog.exe", DefaultArgs: []string{}},
			want:  []string{"prog.exe"},
		},
		{
			name:    "empty path",
			alias:   Alias{Name: "a", DefaultEnv: "wrapper.exe", DefaultArgs: []string{"x"}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildCommand(tt.alias)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestBuildCommandNoValidation(t *testing.T) {
	// 组合阶段不对参数内容做任何校验，原样透传。
	cmd, err := buildCommand(Alias{Name: "a", Path: "p", DefaultArgs: []string{"--x", "", "a b"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"p", "--x", "", "a b"}
	if len(cmd) != len(want) {
		t.Fatalf("got %q, want %q", cmd, want)
	}
	for i := range cmd {
		if cmd[i] != want[i] {
			t.Fatalf("got %q, want %q", cmd, want)
		}
	}
}

func TestBuildParams(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "b", "c"}, "a b c"},
		{[]string{"a b"}, `"a b"`},
		{[]string{""}, `""`},
	}
	for _, tt := range tests {
		if got := buildParams(tt.args); got != tt.want {
			t.Fatalf("buildParams(%q) = %q, want %q", tt.args, got, tt.want)
		}
	}
}

func TestIsElevationError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain", errors.New("boom"), false},
		{"740 direct", syscall.Errno(errorElevationRequired), true},
		{"740 wrapped", fmt.Errorf("fork/exec: %w", syscall.Errno(errorElevationRequired)), true},
		{"other errno", syscall.Errno(5), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isElevationError(tt.err); got != tt.want {
				t.Fatalf("isElevationError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestLaunchBlockedSmoke(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	a := Alias{Name: "t", Path: "cmd", DefaultArgs: []string{"/c", "exit", "0"}, Blocked: true}
	if err := launch(a); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLaunchBlockedPropagatesExitError(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	a := Alias{Name: "t", Path: "cmd", DefaultArgs: []string{"/c", "exit", "3"}, Blocked: true}
	err := launch(a)
	if err == nil {
		t.Fatal("expected non-zero exit error")
	}
	if isElevationError(err) {
		t.Fatalf("should not be classified as elevation error: %v", err)
	}
}

func TestLaunchEmptyPath(t *testing.T) {
	if err := launch(Alias{Name: "t"}); err == nil {
		t.Fatal("expected error for empty path")
	}
}

// writeFakePE 生成一个只含 isConsoleApp 所需字段的最小 PE 文件。
func writeFakePE(t *testing.T, subsystem uint16) string {
	t.Helper()
	const peOff = 0x40
	buf := make([]byte, peOff+24+68+2)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[0x3C:], peOff)
	copy(buf[peOff:], []byte{'P', 'E', 0, 0})
	binary.LittleEndian.PutUint16(buf[peOff+24+68:], subsystem)

	p := filepath.Join(t.TempDir(), "fake.exe")
	if err := os.WriteFile(p, buf, 0o644); err != nil {
		t.Fatalf("write fake PE: %v", err)
	}
	return p
}

func TestIsConsoleApp(t *testing.T) {
	t.Run("console subsystem", func(t *testing.T) {
		if !isConsoleApp(writeFakePE(t, 3)) {
			t.Fatal("subsystem 3 should be console app")
		}
	})

	t.Run("gui subsystem", func(t *testing.T) {
		if isConsoleApp(writeFakePE(t, 2)) {
			t.Fatal("subsystem 2 should be GUI app")
		}
	})

	t.Run("missing file defaults to console", func(t *testing.T) {
		if !isConsoleApp(filepath.Join(t.TempDir(), "nope.exe")) {
			t.Fatal("missing file should be treated as console")
		}
	})

	t.Run("non-PE file defaults to console", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "plain.txt")
		if err := os.WriteFile(p, []byte("hello world, definitely not a PE file"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if !isConsoleApp(p) {
			t.Fatal("non-PE file should be treated as console")
		}
	})

	t.Run("too short defaults to console", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "short.bin")
		if err := os.WriteFile(p, []byte("MZ"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if !isConsoleApp(p) {
			t.Fatal("short file should be treated as console")
		}
	})

	t.Run("bad PE signature defaults to console", func(t *testing.T) {
		const peOff = 0x40
		buf := make([]byte, peOff+24+68+2)
		buf[0], buf[1] = 'M', 'Z'
		binary.LittleEndian.PutUint32(buf[0x3C:], peOff)
		copy(buf[peOff:], []byte{'X', 'X', 0, 0}) // 伪造错误签名
		p := filepath.Join(t.TempDir(), "badsig.exe")
		if err := os.WriteFile(p, buf, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if !isConsoleApp(p) {
			t.Fatal("bad PE signature should be treated as console")
		}
	})

	t.Run("truncated before subsystem defaults to console", func(t *testing.T) {
		const peOff = 0x40
		buf := make([]byte, peOff+4) // 只有 PE 签名，没有 subsystem
		buf[0], buf[1] = 'M', 'Z'
		binary.LittleEndian.PutUint32(buf[0x3C:], peOff)
		copy(buf[peOff:], []byte{'P', 'E', 0, 0})
		p := filepath.Join(t.TempDir(), "trunc.exe")
		if err := os.WriteFile(p, buf, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if !isConsoleApp(p) {
			t.Fatal("truncated file should be treated as console")
		}
	})
}

func TestLaunchNonBlockedMissingProgram(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	err := launch(Alias{Name: "t", Path: "definitely-not-a-real-program-xyz"})
	if err == nil {
		t.Fatal("expected error for missing program")
	}
	if isElevationError(err) {
		t.Fatalf("should not be classified as elevation error: %v", err)
	}
}
