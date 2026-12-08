package cli

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/RafaSG13/Pandora/internal/store"
)

// cmdEdit changes only the fields whose flags were given; history, Created and
// the record ID are kept. Without flags it opens the value and then the notes in
// the user's editor (editInEditor).
func (a *app) cmdEdit(args []string) error {
	const usage = "edit <title> [--title NEW] [-c CATEGORY] [-u USERNAME] [--tag TAG] [--notes TEXT] [--expires YYYY-MM-DD] [--value-stdin]"
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	var newTitle, category, username, notes, expires string
	var tagArgs repeatFlag
	var valueStdin bool
	fs.StringVar(&newTitle, "title", "", "new title")
	fs.StringVar(&category, "c", "", `category ("" clears it)`)
	fs.StringVar(&category, "category", "", `category ("" clears it)`)
	fs.StringVar(&username, "u", "", `user name / login ("" clears it)`)
	fs.StringVar(&username, "username", "", `user name / login ("" clears it)`)
	fs.Var(&tagArgs, "t", `replace the tags (repeat or comma-separate; "" clears them)`)
	fs.Var(&tagArgs, "tag", `replace the tags (repeat or comma-separate; "" clears them)`)
	fs.StringVar(&notes, "notes", "", `free-form notes ("" clears them)`)
	fs.StringVar(&expires, "expires", "", `expiry date, YYYY-MM-DD ("" clears it)`)
	fs.BoolVar(&valueStdin, "value-stdin", false, "also replace the value: read from stdin, or a hidden prompt on a terminal")
	pos, err := a.parse("edit", usage, fs, args, 1, 1)
	if err != nil {
		return err
	}
	title := pos[0]

	long := map[string]string{"c": "category", "u": "username", "t": "tag"}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		name := f.Name
		if l, ok := long[name]; ok {
			name = l
		}
		set[name] = true
	})
	if len(set) == 0 {
		return a.editInEditor(title)
	}

	newTitle = strings.TrimSpace(newTitle)
	if set["title"] && newTitle == "" {
		return usageErrorf("edit: --title must not be empty")
	}
	expires = strings.TrimSpace(expires)
	if _, err := store.ParseDate(expires); err != nil {
		return usageErrorf("edit: invalid --expires %q: %v", expires, err)
	}
	tags, err := store.ParseTags(strings.Join(tagArgs, ","))
	if err != nil {
		return usageErrorf("edit: invalid --tag: %v", err)
	}

	if err := a.unlock(); err != nil {
		return err
	}
	var newValue *string
	if valueStdin {
		items, err := store.LoadMetadata()
		if err != nil {
			return err
		}
		if !hasTitle(items, title) {
			return fmt.Errorf("secret %q not found", title)
		}
		v, err := a.readValue(title)
		if err != nil {
			return err
		}
		if v == "" {
			return errors.New("refusing to store an empty value")
		}
		newValue = &v
	}

	changed, err := store.EditSecret(title, newValue, func(m *store.SecretMeta) {
		if set["title"] {
			m.Title = newTitle
		}
		if set["category"] {
			m.Category = strings.TrimSpace(category)
		}
		if set["username"] {
			m.Username = strings.TrimSpace(username)
		}
		if set["tag"] {
			m.Tags = tags
		}
		if set["notes"] {
			m.Notes = notes
		}
		if set["expires"] {
			m.Expires = expires
		}
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return fmt.Errorf("secret %q not found", title)
		case errors.Is(err, store.ErrExists):
			return fmt.Errorf("secret %q already exists", newTitle)
		case errors.Is(err, store.ErrInvalidText):
			return usageErrorf("edit: %v", err)
		}
		return err
	}
	if !changed {
		fmt.Fprintf(a.err, "No change to %q.\n", title)
		return nil
	}
	final := title
	if set["title"] {
		final = newTitle
	}
	a.audit("edit", final)
	fmt.Fprintf(a.err, "Updated %q.\n", final)
	return nil
}

// cmdTag adds or removes tags without touching any other field.
func (a *app) cmdTag(args []string) error {
	const usage = "tag add|rm <title> TAG..."
	fs := flag.NewFlagSet("tag", flag.ContinueOnError)
	pos, err := a.parse("tag", usage, fs, args, 3, math.MaxInt)
	if err != nil {
		return err
	}
	action, title := pos[0], pos[1]
	if action != "add" && action != "rm" {
		return usageErrorf("tag: unknown action %q: use add or rm", action)
	}
	tags, err := store.ParseTags(strings.Join(pos[2:], ","))
	if err != nil {
		return usageErrorf("tag: invalid tag: %v", err)
	}
	if len(tags) == 0 {
		return usageErrorf("tag: no tags given")
	}

	if err := a.unlock(); err != nil {
		return err
	}
	changed, err := store.EditSecret(title, nil, func(m *store.SecretMeta) {
		if action == "add" {
			m.Tags = append(m.Tags, tags...)
			return
		}
		m.Tags = slices.DeleteFunc(m.Tags, func(t string) bool { return slices.Contains(tags, t) })
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return fmt.Errorf("secret %q not found", title)
		case errors.Is(err, store.ErrInvalidTag):
			return fmt.Errorf("tag: %v", err)
		}
		return err
	}
	if !changed {
		fmt.Fprintf(a.err, "No change to %q.\n", title)
		return nil
	}
	a.audit("edit", title)
	fmt.Fprintf(a.err, "Updated %q.\n", title)
	return nil
}

// editInEditor opens the value and then the notes of title in $VISUAL or
// $EDITOR. Each goes through a file of mode 0600 in a private directory that
// is overwritten and removed afterwards, also when the editor fails or a
// signal arrives (a.start forwards it to the editor and returns). Nothing is
// written when neither changed.
func (a *app) editInEditor(title string) error {
	editor := strings.Fields(a.getenv("VISUAL"))
	if len(editor) == 0 {
		editor = strings.Fields(a.getenv("EDITOR"))
	}
	if len(editor) == 0 {
		return errors.New("edit: no editor: set VISUAL or EDITOR, or give flags to change fields")
	}
	if err := a.unlock(); err != nil {
		return err
	}
	items, err := store.LoadMetadata()
	if err != nil {
		return err
	}
	var cur store.SecretMeta
	found := false
	for _, m := range items {
		if m.Title == title {
			cur, found = m, true
			break
		}
	}
	if !found {
		return fmt.Errorf("secret %q not found", title)
	}
	value, err := secretValue(title)
	if err != nil {
		return err
	}

	fmt.Fprintln(a.err, "pandora: warning: editors may keep swap, backup or undo files that contain the secret; check your editor's settings")
	newValue, err := a.editText(editor, "value.txt", value)
	if err != nil {
		return err
	}
	if newValue == "" {
		return errors.New("refusing to store an empty value")
	}
	newNotes, err := a.editText(editor, "notes.txt", cur.Notes)
	if err != nil {
		return err
	}

	var valuePtr *string
	if newValue != value {
		valuePtr = &newValue
	}
	changed, err := store.EditSecret(title, valuePtr, func(m *store.SecretMeta) { m.Notes = newNotes })
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return fmt.Errorf("secret %q not found", title)
		case errors.Is(err, store.ErrInvalidText):
			return usageErrorf("edit: notes must be one line without control characters")
		}
		return err
	}
	if !changed {
		fmt.Fprintf(a.err, "No change to %q.\n", title)
		return nil
	}
	a.audit("edit", title)
	fmt.Fprintf(a.err, "Updated %q.\n", title)
	return nil
}

// editText writes text and a newline to name in a fresh private directory,
// runs the editor on it and returns the content with one trailing newline
// removed. The file is overwritten with zeros and the directory removed
// whatever happens.
func (a *app) editText(editor []string, name, text string) (string, error) {
	dir, err := os.MkdirTemp("", "pandora-edit-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	defer func() {
		if st, err := os.Stat(path); err == nil {
			if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
				_, _ = f.Write(make([]byte, st.Size()))
				_ = f.Sync()
				_ = f.Close()
			}
		}
		_ = os.RemoveAll(dir)
	}()
	if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
		return "", err
	}
	cmd := exec.Command(editor[0], append(editor[1:], path)...)
	cmd.Env = childBase(a.environ())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.in, a.out, a.err
	if err := a.start(cmd); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errors.New("edit: the edited text is not valid UTF-8")
	}
	return strings.TrimSuffix(string(data), "\n"), nil
}
