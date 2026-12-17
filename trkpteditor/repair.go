package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"modernc.org/sqlite"
)

const (
	// These are SQLite's own numbers.
	sqlite_busy              = 5
	sqlite_readonly_rollback = 776
)

// An unfinished_save is when a program or the computer stopped in the middle of
// writing. SQLite's journal, which is next to the database, has what is needed to
// undo it. Only opening the database for writing does that.
type unfinished_save struct {
	path string
}

func (unfinished *unfinished_save) Error() string {
	name := filepath.Base(unfinished.path)
	return fmt.Sprintf(
		"%s has an unfinished save and needs to be repaired. Don't delete %s-journal, which is needed for that.", name, name,
	)
}

func has_sqlite_code(err error, code int) bool {
	var found *sqlite.Error
	return errors.As(err, &found) && (found.Code() == code || found.Code()&0xff == code)
}

func has_journal(path string) bool {
	_, err := os.Stat(path + "-journal")
	return err == nil
}

// repair_database undoes an unfinished save. It leaves everything to SQLite, which
// uses locks to make sure that no other program is still writing. The journal must
// never be deleted without that, because the database could be half written.
func repair_database(path string) error {
	err := try_repair_database(path)
	switch {
	case has_sqlite_code(err, sqlite_busy):
		return fmt.Errorf("another program is writing to %s, so it wasn't repaired", filepath.Base(path))
	case err != nil:
		return fmt.Errorf("could not repair %s: %w", filepath.Base(path), err)
	}
	return nil
}

func try_repair_database(path string) error {
	// Opening reads the version, and reading is what makes SQLite undo the save.
	database, err := open_database(path, "rw")
	if err != nil {
		return err
	}
	defer database.Close()
	ctx := context.Background()
	connection, err := database.Conn(ctx)
	if err != nil {
		return err
	}
	defer connection.Close()
	// This fails if another program is in the middle of writing.
	if _, err := connection.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if _, err := connection.ExecContext(ctx, "ROLLBACK"); err != nil {
		return err
	}
	if !has_journal(path) {
		return nil
	}

	// The journal was abandoned before anything was written to the database, or was
	// kept to be used again. Changing the mode makes SQLite delete it.
	var mode string
	if err := connection.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return err
	}
	if mode == "delete" {
		for _, next := range []string{"persist", "delete"} {
			if err := connection.QueryRowContext(ctx, "PRAGMA journal_mode = "+next).Scan(&mode); err != nil {
				return err
			}
		}
	}
	if has_journal(path) {
		return fmt.Errorf("%s-journal is still there", filepath.Base(path))
	}
	return nil
}

// offer_repair asks before repairing, because SQLite can't notice a program on another
// computer that has the same file. The database is used again afterwards.
func (gui *editor) offer_repair(unfinished *unfinished_save, afterwards func()) {
	gui.problem = unfinished.Error()
	name := filepath.Base(unfinished.path)
	gui.ask(prompt{
		message: fmt.Sprintf(
			"%s has an unfinished save, probably because a program or the computer stopped suddenly. "+
				"Repairing it will undo that save, and nothing from before it will be lost. "+
				"First, make sure that no other program is using the file. Do you want to repair it now?",
			name,
		),
		yes: "Repair",
	}, func(answer prompt_answer) {
		if answer != answer_yes {
			return
		}
		gui.problem = ""
		gui.notice = "Repairing " + name + "..."
		gui.run_in_background(func() func() {
			err := repair_database(unfinished.path)
			return func() {
				gui.notice = ""
				if err != nil {
					gui.problem = err.Error()
					return
				}
				gui.notice = "Repaired " + name
				afterwards()
			}
		})
	})
}
