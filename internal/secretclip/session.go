package secretclip

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
	"unicode/utf16"
)

// session is the kind of desktop the clipboard lives in.
type session int

const (
	sessionOther session = iota
	sessionWayland
	sessionX11
	sessionWSL
)

// detectSession tells which clipboard is in use from the environment and the
// kernel release string (/proc/sys/kernel/osrelease). WSL wins over the
// Wayland or X11 display WSLg provides, because the Windows clipboard is the
// one the user pastes from.
func detectSession(getenv func(string) string, osrelease string) session {
	if getenv("WSL_DISTRO_NAME") != "" || getenv("WSL_INTEROP") != "" || strings.Contains(strings.ToLower(osrelease), "microsoft") {
		return sessionWSL
	}
	switch getenv("XDG_SESSION_TYPE") {
	case "x11":
		return sessionX11
	case "wayland":
		return sessionWayland
	}
	switch {
	case getenv("WAYLAND_DISPLAY") != "":
		return sessionWayland
	case getenv("DISPLAY") != "":
		return sessionX11
	}
	return sessionOther
}

// clip is the Linux-side clipboard with its helpers injected for tests.
type clip struct {
	session                     session
	wlCopy, clipExe, powershell string
	plainWrite                  func(string) error
	plainRead                   func() (string, error)
}

// writeSecret copies s as concealed as the session allows and reports how.
func (c clip) writeSecret(s string) (Exposure, error) {
	switch c.session {
	case sessionWSL:
		if err := runIn(c.clipExe, utf16LEWithBOM(s)); err != nil {
			return PlainWSL, c.plainWrite(s)
		}
		return PlainWSL, nil
	case sessionWayland:
		if err := runIn(c.wlCopy, []byte(s), "--sensitive"); err == nil {
			return Concealed, nil
		}
		return PlainWayland, c.plainWrite(s)
	case sessionX11:
		return PlainX11, c.plainWrite(s)
	}
	return PlainOther, c.plainWrite(s)
}

// writePlain writes s without a marker. On WSL it goes to the Windows
// clipboard; an empty s sends no bytes at all, which empties it.
func (c clip) writePlain(s string) error {
	if c.session == sessionWSL {
		return runIn(c.clipExe, utf16LEWithBOM(s))
	}
	return c.plainWrite(s)
}

// readPlain reads the clipboard. On WSL it asks the Windows side.
func (c clip) readPlain() (string, error) {
	if c.session != sessionWSL {
		return c.plainRead()
	}
	path, err := exec.LookPath(c.powershell)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; Get-Clipboard -Raw").Output()
	return string(out), err
}

// runIn runs bin with args and stdin as its standard input. The value goes on
// stdin, never in argv, where other processes could read it. Stdout and stderr
// stay nil: wl-copy forks a background server that keeps serving the
// selection, and a pipe would make Run wait for it.
func runIn(bin string, stdin []byte, args ...string) error {
	path, err := exec.LookPath(bin)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(stdin)
	return cmd.Run()
}

// utf16LEWithBOM encodes s the way clip.exe reads piped text: a byte order
// mark and UTF-16 little-endian units. It returns nil for "".
func utf16LEWithBOM(s string) []byte {
	if s == "" {
		return nil
	}
	units := utf16.Encode([]rune(s))
	b := make([]byte, 0, 2+2*len(units))
	b = append(b, 0xFF, 0xFE)
	for _, u := range units {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}
