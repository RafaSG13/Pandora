package cli

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/RafaSG13/Pandora/internal/store"
	"github.com/RafaSG13/Pandora/internal/termsafe"
)

// AskpassProgram is the program name under which the binary behaves as
// `pandora askpass`: SUDO_ASKPASS, SSH_ASKPASS and GIT_ASKPASS point at a link
// or copy of the binary with this name.
const AskpassProgram = "pandora-askpass"

// askpassTagPrefix starts the tag that remembers which secret answers a prompt.
const askpassTagPrefix = "askpass:"

// askpassMaxRows is how many candidates the picker lists at once.
const askpassMaxRows = 15

// IsAskpassProgram reports whether argv0 is the askpass program name.
func IsAskpassProgram(argv0 string) bool {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(argv0)), ".exe") == AskpassProgram
}

// askpassTag is the tag that remembers the secret chosen for a prompt. It is a
// hash of the prompt because a readable slug would not fit store.MaxTagLen.
func askpassTag(prompt string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(prompt)))
	return askpassTagPrefix + hex.EncodeToString(sum[:])[:12]
}

// readAskpassLine reads one line without its line ending. A read that fails
// with nothing read (EOF included) returns the error.
func readAskpassLine(r *bufio.Reader) (string, error) {
	s, err := r.ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}

func isYes(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes":
		return true
	}
	return false
}

// cmdAskpass answers a password prompt for sudo -A, ssh and git. The prompt
// text and every question go to the controlling terminal; only the answer is
// written to stdout, because the calling program reads it from there.
func (a *app) cmdAskpass(args []string) error {
	fs := flag.NewFlagSet("askpass", flag.ContinueOnError)
	pos, err := a.parse("askpass", "askpass [--] [PROMPT]", fs, args, 0, 1)
	if err != nil {
		return err
	}
	prompt := ""
	if len(pos) == 1 {
		prompt = pos[0]
	}

	in, out, closeTTY, err := a.openTTY()
	if err != nil {
		return fmt.Errorf("askpass needs a terminal: %w", err)
	}
	savedIn, savedErr := a.in, a.err
	a.in, a.err = in, out
	defer func() {
		a.in, a.err = savedIn, savedErr
		_ = closeTTY()
	}()
	lines := bufio.NewReader(in)
	shown := termsafe.Sanitize(prompt)

	switch {
	case a.getenv("SSH_ASKPASS_PROMPT") == "confirm":
		fmt.Fprintf(out, "%s [y/N] ", shown)
		line, _ := readAskpassLine(lines)
		if isYes(line) {
			return nil
		}
		return &exitError{code: exitRuntime}
	case a.getenv("SSH_ASKPASS_PROMPT") == "none":
		fmt.Fprintln(out, shown)
		return nil
	case strings.Contains(strings.ToLower(prompt), "(yes/no"):
		fmt.Fprint(out, shown)
		line, err := readAskpassLine(lines)
		if err != nil {
			return &exitError{code: exitRuntime, msg: "askpass: cancelled"}
		}
		fmt.Fprintln(a.out, line)
		return nil
	}

	if prompt == "" {
		fmt.Fprintln(out, "Pandora askpass")
	} else {
		fmt.Fprintf(out, "Pandora askpass: %s\n", shown)
	}
	a.useVault()
	if !store.Exists() {
		return errors.New("askpass: no vault yet: run pandora once to create one")
	}
	if err := a.unlock(); err != nil {
		return err
	}
	metas, err := store.LoadMetadata()
	if err != nil {
		return err
	}
	if len(metas) == 0 {
		return errors.New("askpass: the vault has no secrets")
	}

	key := askpassTag(prompt)
	var tagged []store.SecretMeta
	for _, m := range metas {
		if slices.Contains(m.Tags, key) {
			tagged = append(tagged, m)
		}
	}
	var meta store.SecretMeta
	switch {
	case len(tagged) == 1:
		meta = tagged[0]
		fmt.Fprintf(out, "Filling with %q.\n", termsafe.Sanitize(meta.Title))
	case len(tagged) > 1:
		if meta, err = a.pickSecret(lines, tagged, nil); err != nil {
			return err
		}
	default:
		if meta, err = a.pickSecret(lines, metas, promptWords(prompt)); err != nil {
			return err
		}
		fmt.Fprintf(out, "Remember %q for this prompt? [y/N] ", termsafe.Sanitize(meta.Title))
		line, _ := readAskpassLine(lines)
		if isYes(line) {
			changed, err := store.EditSecret(meta.Title, nil, func(m *store.SecretMeta) { m.Tags = append(m.Tags, key) })
			if err != nil {
				fmt.Fprintf(out, "pandora: warning: could not remember the choice: %v\n", err)
			} else if changed {
				a.audit("edit", meta.Title)
			}
		}
	}

	var answer string
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(prompt)), "username") {
		if meta.Username == "" {
			return fmt.Errorf("askpass: %q has no username", meta.Title)
		}
		answer = meta.Username
	} else {
		value, err := secretValue(meta.Title)
		if err != nil {
			return err
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("askpass: %q has a multi-line value; askpass can pass only one line", meta.Title)
		}
		a.audit("askpass", meta.Title)
		answer = value
	}
	_, err = fmt.Fprintln(a.out, answer)
	return err
}

// askpassStopwords are prompt words that say nothing about which secret is meant.
var askpassStopwords = map[string]bool{
	"password": true, "passphrase": true, "enter": true, "for": true, "key": true,
	"username": true, "https": true, "http": true, "the": true,
}

// promptWords extracts the words of a prompt worth matching against secrets:
// "Password for 'https://rafa@github.com': " gives rafa, github.com, github.
func promptWords(prompt string) []string {
	fields := strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' && r != '_' && r != '-'
	})
	var words []string
	add := func(w string) {
		if utf8.RuneCountInString(w) >= 3 && !askpassStopwords[w] && !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	for _, f := range fields {
		w := strings.Trim(f, ".")
		add(w)
		if head, _, ok := strings.Cut(w, "."); ok {
			add(head)
		}
	}
	return words
}

func askpassHaystack(m store.SecretMeta) string {
	return strings.ToLower(m.Title + " " + m.Username + " " + m.Category + " " + strings.Join(m.Tags, " "))
}

// pickSecret is a line-oriented picker on the terminal: it lists the
// candidates (best matches for words first), and the user types a number, a
// text to filter by, or nothing to cancel.
func (a *app) pickSecret(lines *bufio.Reader, metas []store.SecretMeta, words []string) (store.SecretMeta, error) {
	scores := make(map[string]int, len(metas))
	var ranked []store.SecretMeta
	for _, m := range metas {
		h := askpassHaystack(m)
		for _, w := range words {
			if strings.Contains(h, w) {
				scores[m.Title]++
			}
		}
		if scores[m.Title] > 0 {
			ranked = append(ranked, m)
		}
	}
	byTitle := func(x, y store.SecretMeta) int { return strings.Compare(x.Title, y.Title) }
	if len(ranked) == 0 {
		ranked = slices.Clone(metas)
		slices.SortFunc(ranked, byTitle)
	} else {
		slices.SortFunc(ranked, func(x, y store.SecretMeta) int {
			if d := scores[y.Title] - scores[x.Title]; d != 0 {
				return d
			}
			return byTitle(x, y)
		})
	}

	list := ranked
	for {
		shown := min(len(list), askpassMaxRows)
		for i, m := range list[:shown] {
			extra := ""
			if m.Username != "" {
				extra = "  (" + termsafe.Sanitize(m.Username) + ")"
			}
			fmt.Fprintf(a.err, "%3d  %s%s\n", i+1, termsafe.Sanitize(m.Title), extra)
		}
		if n := len(list) - shown; n > 0 {
			fmt.Fprintf(a.err, "  … %d more: type to filter\n", n)
		}
		fmt.Fprint(a.err, "Number, text to filter, or empty to cancel: ")
		line, err := readAskpassLine(lines)
		line = strings.TrimSpace(line)
		if err != nil || line == "" {
			return store.SecretMeta{}, &exitError{code: exitRuntime, msg: "askpass: cancelled"}
		}
		var n int
		if _, serr := fmt.Sscanf(line, "%d", &n); serr == nil && fmt.Sprint(n) == line && n >= 1 && n <= shown {
			return list[n-1], nil
		}
		needle := strings.ToLower(line)
		var next []store.SecretMeta
		for _, m := range metas {
			if strings.Contains(askpassHaystack(m), needle) {
				next = append(next, m)
			}
		}
		if len(next) == 0 {
			fmt.Fprintln(a.err, "No match.")
			continue
		}
		slices.SortFunc(next, byTitle)
		list = next
	}
}
