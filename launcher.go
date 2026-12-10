package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

const (
	createNewConsole    = 0x00000010
	subsystemWindowsGUI = 2

	seeMaskNoCloseProcess = 0x00000040
	swShowNormal          = 1
	infinite              = 0xFFFFFFFF

	// Windows 系统错误码
	errorElevationRequired = syscall.Errno(740)  // ERROR_ELEVATION_REQUIRED
	errorCancelled         = syscall.Errno(1223) // ERROR_CANCELLED
)

var (
	modshell32  = syscall.NewLazyDLL("shell32.dll")
	modkernel32 = syscall.NewLazyDLL("kernel32.dll")

	procShellExecuteExW     = modshell32.NewProc("ShellExecuteExW")
	procWaitForSingleObject = modkernel32.NewProc("WaitForSingleObject")
	procCloseHandle         = modkernel32.NewProc("CloseHandle")
)

// shellExecuteInfo 对应 Windows SHELLEXECUTEINFOW。
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     uintptr
}

func launch(alias Alias) error {
	cmd, err := buildCommand(alias)
	if err != nil {
		return err
	}
	if alias.Blocked {
		return runBlocking(cmd)
	}
	return runDetached(cmd)
}

// 将 env、path、args 组合成一条命令。
// env 为空时跳过，path 为空时报错，args 原样追加。
func buildCommand(a Alias) ([]string, error) {
	if a.Path == "" {
		return nil, fmt.Errorf("alias %q has no path", a.Name)
	}
	cmd := make([]string, 0, len(a.DefaultArgs)+2)
	if a.DefaultEnv != "" {
		cmd = append(cmd, a.DefaultEnv)
	}
	cmd = append(cmd, a.Path)
	cmd = append(cmd, a.DefaultArgs...)
	return cmd, nil
}

// 在当前终端阻塞运行命令，stdio 直连 prun。
// 若程序需要提权，提权进程无法继承当前控制台，改用新窗口并等待其退出。
func runBlocking(cmd []string) error {
	c := exec.Command(cmd[0], cmd[1:]...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr

	if err := c.Run(); err != nil {
		if isElevationError(err) {
			return runElevated(cmd, true)
		}
		return err
	}
	return nil
}

// 在新窗口运行命令且不等待其退出。
func runDetached(cmd []string) error {
	c := exec.Command(cmd[0], cmd[1:]...)
	// 控制台程序才需要新建控制台窗口；GUI 程序自带窗口。
	if isConsoleApp(cmd[0]) {
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole}
	}

	if err := c.Start(); err != nil {
		if isElevationError(err) {
			return runElevated(cmd, false)
		}
		return err
	}
	return c.Process.Release()
}

// 通过 ShellExecuteEx(runas) 触发 UAC 提权启动。
// wait 为 true 时等待提权进程退出（blocked 模式）。
func runElevated(cmd []string, wait bool) error {
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(cmd[0])
	if err != nil {
		return err
	}
	var params *uint16
	if len(cmd) > 1 {
		params, err = syscall.UTF16PtrFromString(buildParams(cmd[1:]))
		if err != nil {
			return err
		}
	}

	var info shellExecuteInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	if wait {
		info.fMask = seeMaskNoCloseProcess
	}
	info.lpVerb = verb
	info.lpFile = file
	info.lpParameters = params
	info.nShow = swShowNormal

	r1, _, lastErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if r1 == 0 {
		if errno, ok := lastErr.(syscall.Errno); ok {
			switch errno {
			case errorCancelled:
				return errors.New("elevation cancelled by user")
			case 0:
				return errors.New("failed to launch elevated process")
			default:
				return fmt.Errorf("failed to launch elevated process: %w", errno)
			}
		}
		return fmt.Errorf("failed to launch elevated process: %w", lastErr)
	}

	if wait && info.hProcess != 0 {
		procWaitForSingleObject.Call(info.hProcess, uintptr(infinite))
		procCloseHandle.Call(info.hProcess)
	}
	return nil
}

// 将参数拼成 ShellExecuteEx 需要的单一命令行字符串。
func buildParams(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = syscall.EscapeArg(a)
	}
	return strings.Join(parts, " ")
}

// 判断错误是否为 ERROR_ELEVATION_REQUIRED(740)，即需要提权。
func isElevationError(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == errorElevationRequired
}

// 通过 PE 头的 Subsystem 判断程序是否需要控制台
func isConsoleApp(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()

	var dos [64]byte
	if _, err := f.ReadAt(dos[:], 0); err != nil {
		return true
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return true
	}

	peOff := int64(binary.LittleEndian.Uint32(dos[0x3C:]))

	var sig [4]byte
	if _, err := f.ReadAt(sig[:], peOff); err != nil {
		return true
	}
	if sig[0] != 'P' || sig[1] != 'E' || sig[2] != 0 || sig[3] != 0 {
		return true
	}

	var sub [2]byte
	if _, err := f.ReadAt(sub[:], peOff+24+68); err != nil {
		return true
	}

	return binary.LittleEndian.Uint16(sub[:]) != subsystemWindowsGUI
}
