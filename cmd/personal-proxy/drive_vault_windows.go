//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const autostartRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`

func dpapiProtect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("cannot encrypt empty vault payload")
	}
	var inBlob windows.DataBlob
	inBlob.Size = uint32(len(plain))
	inBlob.Data = &plain[0]
	var outBlob windows.DataBlob
	desc, _ := windows.UTF16PtrFromString("AuroraDriveVault")
	if err := windows.CryptProtectData(&inBlob, desc, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return nil, fmt.Errorf("CryptProtectData: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	out := make([]byte, outBlob.Size)
	copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	return out, nil
}

func dpapiUnprotect(cipher []byte) ([]byte, error) {
	if len(cipher) == 0 {
		return nil, nil
	}
	var inBlob windows.DataBlob
	inBlob.Size = uint32(len(cipher))
	inBlob.Data = &cipher[0]
	var outBlob windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return nil, fmt.Errorf("CryptUnprotectData: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))
	out := make([]byte, outBlob.Size)
	copy(out, unsafe.Slice(outBlob.Data, outBlob.Size))
	return out, nil
}

// protectFileToCurrentUser replaces a file's DACL with a protected ACE granting Full Access solely to the current user SID.
func protectFileToCurrentUser(filePath string) error {
	tok := windows.GetCurrentProcessToken()
	user, err := tok.GetTokenUser()
	if err != nil {
		return err
	}
	sidStr := user.User.Sid.String()
	sddl := fmt.Sprintf("D:P(A;;FA;;;%s)", sidStr)
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(
		filePath,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

func acquireDaemonMutex() (func(), bool, error) {
	namePtr, err := windows.UTF16PtrFromString(daemonMutexName)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			return nil, true, nil
		}
		return nil, false, err
	}
	release := func() {
		_ = windows.CloseHandle(h)
	}
	return release, false, nil
}

func isDaemonAutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRegPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(daemonAutostartName)
	return err == nil && strings.TrimSpace(val) != ""
}

func setDaemonAutostart(exePath string, enable bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autostartRegPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enable {
		err := k.DeleteValue(daemonAutostartName)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	cmd := fmt.Sprintf(`"%s" --daemon`, strings.TrimSpace(exePath))
	return k.SetStringValue(daemonAutostartName, cmd)
}
