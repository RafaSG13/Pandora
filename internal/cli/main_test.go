package cli

import (
	"os"
	"testing"
)

// TestMain lets a test run the test binary as the pandora command (the git
// merge driver test): with PANDORA_TEST_RUN_CLI=1 it runs the CLI on its
// arguments instead of the tests.
func TestMain(m *testing.M) {
	if os.Getenv("PANDORA_TEST_RUN_CLI") == "1" {
		os.Exit(Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}
