//go:build windows

package cli

import (
	"io"
	"os"
)

// openTerminal opens the console input and output buffers, which stay
// available when stdin and stdout belong to the program that called us.
func openTerminal() (io.Reader, io.Writer, func() error, error) {
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, nil, err
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		in.Close()
		return nil, nil, nil, err
	}
	return in, out, func() error {
		err := in.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return err
	}, nil
}
