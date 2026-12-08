package cli

import (
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/RafaSG13/Pandora/internal/termsafe"
)

const (
	refPrefix = "pandora://"
	// maxTemplateBytes bounds what inject reads, so a wrong -i cannot fill memory.
	maxTemplateBytes = 8 << 20
)

// refPattern finds secret references: pandora:// followed by a title. The
// title ends at whitespace, a quote or a bracket/shell character, so anything
// else in a title (spaces included) is written percent-encoded: pandora://My%20Key.
var refPattern = regexp.MustCompile(`pandora://[^\s"'` + "`" + `<>(){}\[\]$,;\\|&]+`)

// refTitle decodes the title of one reference match.
func refTitle(ref string) (string, error) {
	title, err := url.PathUnescape(strings.TrimPrefix(ref, refPrefix))
	if err != nil || title == "" {
		return "", fmt.Errorf("invalid reference %q (write special characters percent-encoded, e.g. %%20)", ref)
	}
	return title, nil
}

// refTitles lists the distinct titles referenced in text, in order of first use.
func refTitles(text string) ([]string, error) {
	var titles []string
	seen := map[string]bool{}
	for _, ref := range refPattern.FindAllString(text, -1) {
		title, err := refTitle(ref)
		if err != nil {
			return nil, err
		}
		if !seen[title] {
			seen[title] = true
			titles = append(titles, title)
		}
	}
	return titles, nil
}

// resolveRefs looks up every title before anything is written or started, so
// an unknown title fails the whole command.
func resolveRefs(titles []string) (map[string]string, error) {
	values := make(map[string]string, len(titles))
	for _, title := range titles {
		v, err := secretValue(title)
		if err != nil {
			return nil, err
		}
		values[title] = v
	}
	return values, nil
}

// substituteRefs replaces each reference in text by its value in a single
// pass: a value that itself contains "pandora://" is not expanded again.
func substituteRefs(text string, values map[string]string) string {
	return refPattern.ReplaceAllStringFunc(text, func(ref string) string {
		title, _ := refTitle(ref) // validated by refTitles
		return values[title]
	})
}

func (a *app) cmdInject(args []string) error {
	const usage = "inject [-i TEMPLATE] [-o FILE] [--force]"
	fs := flag.NewFlagSet("inject", flag.ContinueOnError)
	var input, output string
	var force bool
	fs.StringVar(&input, "i", "", "template to read (default or -: stdin)")
	fs.StringVar(&input, "input", "", "same as -i")
	fs.StringVar(&output, "o", "", "write to `FILE` (mode 0600) instead of stdout")
	fs.StringVar(&output, "output", "", "same as -o")
	fs.BoolVar(&force, "force", false, "overwrite an existing output file, or print to a terminal")
	if _, err := a.parse("inject", usage, fs, args, 0, 0); err != nil {
		return err
	}
	toStdout := output == "" || output == "-"
	switch {
	case toStdout && a.isOutTTY() && !force:
		return usageErrorf("inject: refusing to print secret values to a terminal; use -o FILE, redirect the output or pass --force")
	case !toStdout && !force:
		if _, err := os.Lstat(output); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", output)
		}
	}

	var r io.Reader = a.in
	if input != "" && input != "-" {
		f, err := os.Open(input)
		if err != nil {
			return err
		}
		defer f.Close()
		r = f
	}
	data, err := io.ReadAll(io.LimitReader(r, maxTemplateBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxTemplateBytes {
		return fmt.Errorf("inject: template is larger than %d MB", maxTemplateBytes>>20)
	}
	text := string(data)
	titles, err := refTitles(text)
	if err != nil {
		return usageErrorf("inject: %v", err)
	}

	if err := a.unlock(); err != nil {
		return err
	}
	values, err := resolveRefs(titles)
	if err != nil {
		return err
	}
	out := substituteRefs(text, values)

	if toStdout {
		if a.isOutTTY() { // only possible with --force
			out = termsafe.Sanitize(out)
		}
		if _, err := io.WriteString(a.out, out); err != nil {
			return err
		}
	} else if err := writeFile(output, []byte(out), force); err != nil {
		return err
	}
	for _, title := range titles {
		a.audit("inject", title)
	}
	switch {
	case len(titles) == 0:
		fmt.Fprintln(a.err, "pandora: no pandora:// references found; the template was copied unchanged")
	case !toStdout:
		fmt.Fprintf(a.err, "Injected %d secrets into %s.\n", len(titles), output)
	}
	return nil
}

// envFileEntry is one NAME=value line of an --env-file; the value may hold
// references.
type envFileEntry struct{ name, value string }

// readEnvFiles parses dotenv files (the syntax `import --format dotenv`
// reads). Empty values are ignored.
func readEnvFiles(paths []string) ([]envFileEntry, error) {
	var entries []envFileEntry
	seen := map[string]string{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		batch, err := parseDotenv(data, importOptions{})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, s := range batch.secrets {
			if prev, dup := seen[s.Title]; dup {
				return nil, usageErrorf("run: %s is set by both %s and %s", s.Title, prev, path)
			}
			seen[s.Title] = path
			entries = append(entries, envFileEntry{s.Title, *s.Value})
		}
	}
	return entries, nil
}
