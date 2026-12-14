//go:build !windows

package cli

import (
	"io"
	"os"
)

// openTerminal opens the controlling terminal for reading and writing, which
// stays available when stdin and stdout belong to the program that called us.
func openTerminal() (io.Reader, io.Writer, func() error, error) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	return f, f, f.Close, nil
}
