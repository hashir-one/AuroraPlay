//go:build !windows

package main

import "errors"

func dpapiProtect(plain []byte) ([]byte, error) {
	return nil, errors.New("Windows DPAPI unavailable on this platform")
}

func dpapiUnprotect(_ []byte) ([]byte, error) {
	return nil, errors.New("Windows DPAPI unavailable on this platform")
}

func protectFileToCurrentUser(_ string) error { return nil }

func acquireDaemonMutex() (func(), bool, error) {
	return func() {}, false, nil
}

func isDaemonAutostartEnabled() bool { return false }

func setDaemonAutostart(_ string, _ bool) error {
	return errors.New("Windows startup registration unavailable on this platform")
}
