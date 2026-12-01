//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

func setupConsole() {
	k := syscall.NewLazyDLL("kernel32.dll")
	if title, err := syscall.UTF16PtrFromString("Tally"); err == nil {
		k.NewProc("SetConsoleTitleW").Call(uintptr(unsafe.Pointer(title)))
	}
	h, err := syscall.GetStdHandle(syscall.STD_INPUT_HANDLE)
	if err != nil {
		return
	}
	var mode uint32
	if r, _, _ := k.NewProc("GetConsoleMode").Call(uintptr(h), uintptr(unsafe.Pointer(&mode))); r == 0 {
		return
	}
	const quickEdit, extended = 0x0040, 0x0080
	k.NewProc("SetConsoleMode").Call(uintptr(h), uintptr((mode&^quickEdit)|extended))
}
