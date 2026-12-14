package secretclip

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDetectSession(t *testing.T) {
	cases := []struct {
		name      string
		env       map[string]string
		osrelease string
		want      session
	}{
		{"WSL env beats WSLg's Wayland", map[string]string{"WSL_DISTRO_NAME": "Ubuntu", "WAYLAND_DISPLAY": "wayland-0"}, "", sessionWSL},
		{"WSL interop", map[string]string{"WSL_INTEROP": "/run/WSL/1_interop"}, "", sessionWSL},
		{"WSL kernel release", map[string]string{"DISPLAY": ":0"}, "5.15.0-microsoft-standard-WSL2\n", sessionWSL},
		{"x11 session type beats a Wayland display", map[string]string{"XDG_SESSION_TYPE": "x11", "WAYLAND_DISPLAY": "wayland-0"}, "6.1.0-generic", sessionX11},
		{"wayland session type", map[string]string{"XDG_SESSION_TYPE": "wayland", "DISPLAY": ":0"}, "", sessionWayland},
		{"wayland display only", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, "", sessionWayland},
		{"display only", map[string]string{"DISPLAY": ":0"}, "", sessionX11},
		{"nothing set", map[string]string{}, "", sessionOther},
	}
	for _, c := range cases {
		if got := detectSession(func(k string) string { return c.env[k] }, c.osrelease); got != c.want {
			t.Errorf("%s: session = %v, want %v", c.name, got, c.want)
		}
	}
}

// fakeTool writes a stand-in for a clipboard program that records its
// arguments and stdin, prints out, then exits with code.
func fakeTool(t *testing.T, name, out, code string) (bin, args, stdin string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	dir := t.TempDir()
	bin, args, stdin = filepath.Join(dir, name), filepath.Join(dir, "args"), filepath.Join(dir, "stdin")
	script := "#!/bin/sh\necho \"$@\" > " + args + "\ncat > " + stdin + "\nprintf '%s' '" + out + "'\nexit " + code + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, args, stdin
}

// recorder is a stub plain clipboard.
type recorder struct{ writes []string }

func (r *recorder) write(s string) error { r.writes = append(r.writes, s); return nil }

func (r *recorder) clip(sess session) clip {
	return clip{session: sess, plainWrite: r.write, plainRead: func() (string, error) { return "plain", nil }}
}

func TestWaylandUsesWlCopySensitive(t *testing.T) {
	bin, args, stdin := fakeTool(t, "wl-copy", "", "0")
	rec := &recorder{}
	c := rec.clip(sessionWayland)
	c.wlCopy = bin
	exp, err := c.writeSecret("v")
	if err != nil || exp != Concealed {
		t.Fatalf("= %v, %v, want Concealed", exp, err)
	}
	if got, _ := os.ReadFile(args); strings.TrimSpace(string(got)) != "--sensitive" {
		t.Errorf("argv = %q, want --sensitive only (the value must not be an argument)", got)
	}
	if got, _ := os.ReadFile(stdin); string(got) != "v" {
		t.Errorf("stdin = %q, want the value", got)
	}
	if len(rec.writes) != 0 {
		t.Errorf("plain clipboard written too: %q", rec.writes)
	}
}

func TestWaylandWithoutWlCopyFallsBackAndSaysSo(t *testing.T) {
	rec := &recorder{}
	c := rec.clip(sessionWayland)
	c.wlCopy = filepath.Join(t.TempDir(), "wl-copy") // does not exist
	exp, err := c.writeSecret("v")
	if err != nil || exp != PlainWayland {
		t.Fatalf("= %v, %v, want PlainWayland", exp, err)
	}
	if len(rec.writes) != 1 || rec.writes[0] != "v" {
		t.Errorf("plain writes = %q, want the value once", rec.writes)
	}
}

func TestWaylandWithFailingWlCopyFallsBack(t *testing.T) {
	bin, _, _ := fakeTool(t, "wl-copy", "", "1")
	rec := &recorder{}
	c := rec.clip(sessionWayland)
	c.wlCopy = bin
	if exp, _ := c.writeSecret("v"); exp != PlainWayland || len(rec.writes) != 1 {
		t.Errorf("exposure %v, plain writes %q, want PlainWayland and one plain write", exp, rec.writes)
	}
}

func TestX11AndOtherWritePlainAndReport(t *testing.T) {
	for sess, want := range map[session]Exposure{sessionX11: PlainX11, sessionOther: PlainOther} {
		rec := &recorder{}
		exp, err := rec.clip(sess).writeSecret("v")
		if err != nil || exp != want || len(rec.writes) != 1 {
			t.Errorf("session %v: %v, %v, writes %q, want %v and one write", sess, exp, err, rec.writes, want)
		}
	}
}

func TestWSLCopiesWithClipExeInUTF16(t *testing.T) {
	bin, _, stdin := fakeTool(t, "clip.exe", "", "0")
	rec := &recorder{}
	c := rec.clip(sessionWSL)
	c.clipExe = bin
	exp, err := c.writeSecret("vé")
	if err != nil || exp != PlainWSL {
		t.Fatalf("= %v, %v, want PlainWSL", exp, err)
	}
	got, _ := os.ReadFile(stdin)
	if want := []byte{0xFF, 0xFE, 0x76, 0x00, 0xE9, 0x00}; !reflect.DeepEqual(got, want) {
		t.Errorf("stdin = % x, want % x", got, want)
	}
	if len(rec.writes) != 0 {
		t.Errorf("plain clipboard written too: %q", rec.writes)
	}
}

func TestWSLWithoutClipExeFallsBackToThePlainClipboard(t *testing.T) {
	rec := &recorder{}
	c := rec.clip(sessionWSL)
	c.clipExe = filepath.Join(t.TempDir(), "clip.exe")
	if exp, err := c.writeSecret("v"); exp != PlainWSL || err != nil || len(rec.writes) != 1 {
		t.Errorf("= %v, %v, writes %q", exp, err, rec.writes)
	}
}

func TestWSLClearSendsNoBytes(t *testing.T) {
	bin, args, stdin := fakeTool(t, "clip.exe", "", "0")
	c := (&recorder{}).clip(sessionWSL)
	c.clipExe = bin
	if err := c.writePlain(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(args); err != nil {
		t.Fatal("clip.exe did not run")
	}
	if got, _ := os.ReadFile(stdin); len(got) != 0 {
		t.Errorf("stdin = % x, want no bytes: a BOM alone would not empty the clipboard", got)
	}
}

func TestWSLReadsThroughPowerShell(t *testing.T) {
	bin, args, _ := fakeTool(t, "powershell.exe", "from windows\r\n", "0")
	c := (&recorder{}).clip(sessionWSL)
	c.powershell = bin
	got, err := c.readPlain()
	if err != nil || got != "from windows\r\n" {
		t.Fatalf("= %q, %v", got, err)
	}
	if a, _ := os.ReadFile(args); !strings.Contains(string(a), "Get-Clipboard") {
		t.Errorf("argv = %q, want Get-Clipboard", a)
	}
}

func TestPlainAccessOutsideWSLUsesTheSessionClipboard(t *testing.T) {
	rec := &recorder{}
	c := rec.clip(sessionX11)
	if got, _ := c.readPlain(); got != "plain" {
		t.Errorf("read = %q", got)
	}
	if err := c.writePlain("x"); err != nil || len(rec.writes) != 1 || rec.writes[0] != "x" {
		t.Errorf("write: %v %q", err, rec.writes)
	}
}

func TestUTF16LEWithBOM(t *testing.T) {
	if got := utf16LEWithBOM(""); got != nil {
		t.Errorf("empty = % x, want nil", got)
	}
	// U+1F511 is a surrogate pair.
	want := []byte{0xFF, 0xFE, 0x3D, 0xD8, 0x11, 0xDD}
	if got := utf16LEWithBOM("🔑"); !reflect.DeepEqual(got, want) {
		t.Errorf("= % x, want % x", got, want)
	}
}

func TestExposureMessages(t *testing.T) {
	if Concealed.Warning() != "" || Concealed.Short() != "" {
		t.Error("a concealed copy has a warning")
	}
	for _, e := range []Exposure{PlainX11, PlainWayland, PlainWSL, PlainOther} {
		if e.Warning() == "" {
			t.Errorf("exposure %d has no warning", e)
		}
		if n := utf8.RuneCountInString(e.Short()); n == 0 || n > 30 {
			t.Errorf("exposure %d: Short %q is %d runes, want 1 to 30", e, e.Short(), n)
		}
	}
}
