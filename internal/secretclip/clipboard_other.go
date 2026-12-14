//go:build !darwin && !windows

package secretclip

import (
	"os"

	"github.com/atotto/clipboard"
)

func platformWrite(s string) (Exposure, error) { return currentClip().writeSecret(s) }
func platformReadPlain() (string, error)       { return currentClip().readPlain() }
func platformWritePlain(s string) error        { return currentClip().writePlain(s) }

// currentClip is the clipboard of the running session.
func currentClip() clip {
	return clip{
		session:    detectSession(os.Getenv, osRelease()),
		wlCopy:     "wl-copy",
		clipExe:    "clip.exe",
		powershell: "powershell.exe",
		plainWrite: clipboard.WriteAll,
		plainRead:  clipboard.ReadAll,
	}
}

// osRelease is the kernel release, which names Microsoft on WSL; "" when unreadable.
func osRelease() string {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return string(b)
}
