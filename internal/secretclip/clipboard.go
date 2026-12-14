// Package secretclip copies secret values to the system clipboard. It is
// shared by the TUI and the CLI so both conceal the entry the same way.
package secretclip

// Exposure says how a copy was protected from clipboard history and other
// programs.
type Exposure int

const (
	// Concealed: macOS ConcealedType, Windows exclusion formats, Wayland wl-copy --sensitive.
	Concealed Exposure = iota
	// PlainX11: X11 has no marker.
	PlainX11
	// PlainWayland: a Wayland session, but wl-copy is missing or failed.
	PlainWayland
	// PlainWSL: the Windows clipboard through clip.exe, which cannot conceal.
	PlainWSL
	// PlainOther: the marked copy failed (macOS, Windows) or no known session.
	PlainOther
)

// Warning is one sentence for the CLI saying why the copy is not concealed,
// or "" when it is.
func (e Exposure) Warning() string {
	switch e {
	case PlainX11:
		return "X11 cannot conceal clipboard entries: any X client can read the copy and clipboard managers record it. Prefer 'pandora run' or 'get' into a pipe"
	case PlainWayland:
		return "wl-copy (wl-clipboard) is missing or failed, so the copy is not marked sensitive and clipboard managers may record it; install wl-clipboard"
	case PlainWSL:
		return "WSL copies to the Windows clipboard with clip.exe, which cannot conceal: Windows clipboard history (Win+V) and cloud clipboard may record it"
	case PlainOther:
		return "the copy could not be concealed here, so clipboard managers may record it"
	}
	return ""
}

// Short is the same message for a TUI toast (at most 30 columns), or "" when
// the copy is concealed.
func (e Exposure) Short() string {
	switch e {
	case PlainX11:
		return "not concealed (X11)"
	case PlainWayland:
		return "not concealed: no wl-copy"
	case PlainWSL:
		return "not concealed (WSL)"
	case PlainOther:
		return "not concealed"
	}
	return ""
}

// Write puts a secret value on the system clipboard, marked (where the OS has
// a convention for it) so clipboard-history managers and cloud clipboard sync
// skip it: org.nspasteboard.ConcealedType on macOS, the history/monitor/cloud
// exclusion formats on Windows, `wl-copy --sensitive` (which sets
// x-kde-passwordManagerHint) on Wayland. The returned Exposure says what
// happened; copying never stops working because a marker failed, so a plain
// copy is reported as success with its Exposure.
func Write(s string) (Exposure, error) { return platformWrite(s) }

// ReadPlain reads the session's clipboard without any marker.
func ReadPlain() (string, error) { return platformReadPlain() }

// WritePlain writes the session's clipboard without a marker (clearing and
// user names).
func WritePlain(s string) error { return platformWritePlain(s) }
