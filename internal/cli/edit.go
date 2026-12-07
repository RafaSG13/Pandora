package cli

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/RafaSG13/Pandora/internal/store"
)

// cmdEdit changes only the fields whose flags were given; history, Created and
// the record ID are kept.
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
		return usageErrorf("edit: nothing to change: give at least one flag")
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
