package main

// win_windows.go - prozor programa, poruke i zastita API kljuca preko Windows DPAPI.

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func prozorcic(t string) {
	a, _ := windows.UTF16PtrFromString(t)
	b, _ := windows.UTF16PtrFromString("eFaktura")
	_, _ = windows.MessageBox(0, a, b, windows.MB_ICONERROR)
}

var pdfDodatno []string

// sakrij: pomocni proces bez prozora
func sakrij(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

func nadjiPregledac() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`),
		filepath.Join(os.Getenv("LOCALAPPDATA"), `Google\Chrome\Application\chrome.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `BraveSoftware\Brave-Browser\Application\brave.exe`),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// otvoriProzor vraca true kada je prozor bio otvoren u sopstvenom procesu i zatim zatvoren
func otvoriProzor(url string) bool {
	profil := filepath.Join(os.Getenv("LOCALAPPDATA"), "eFaktura", "prozor")
	if p := nadjiPregledac(); p != "" {
		c := exec.Command(p, "--app="+url, "--user-data-dir="+profil, "--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--disable-extensions", "--window-size=1360,860")
		if c.Start() == nil {
			_ = c.Wait()
			return true
		}
	}
	// nema Edge-a ni Chrome-a: podrazumevani pregledac
	u, _ := windows.UTF16PtrFromString(url)
	o, _ := windows.UTF16PtrFromString("open")
	if err := windows.ShellExecute(0, o, u, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		prozorcic("Nije pronađen pregledač (Edge, Chrome). Otvori ručno: " + url)
	}
	return false
}

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}
func izBloba(d windows.DataBlob) []byte {
	b := append([]byte(nil), unsafe.Slice(d.Data, d.Size)...)
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(d.Data)))
	return b
}

func zakljucaj(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	var o windows.DataBlob
	if err := windows.CryptProtectData(blob([]byte(s)), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &o); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(izBloba(o)), nil
}

func otkljucaj(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	var o windows.DataBlob
	if err := windows.CryptUnprotectData(blob(b), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &o); err != nil {
		return "", err
	}
	return string(izBloba(o)), nil
}
