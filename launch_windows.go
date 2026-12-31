//go:build windows

package main

import (
	"errors"
	"syscall"
	"unsafe"
)

func openBrowser(url string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	address, err := syscall.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	fn := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	result, _, _ := fn.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(address)), 0, 0, 1)
	if result <= 32 {
		return errors.New("Could not open the default browser.")
	}
	return nil
}

func showError(message string) {
	title, _ := syscall.UTF16PtrFromString("TokenYear")
	body, _ := syscall.UTF16PtrFromString(message)
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x10)
}
