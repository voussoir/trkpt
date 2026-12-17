package main

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// interrupt_save leaves a database as it would be if the power went off at the very
// end of a save: everything has been written, but the journal is still there. The
// save would have deleted every point.
func interrupt_save(t *testing.T, path string) {
	t.Helper()
	connection, err := open_database(path, "rw")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	connection.SetMaxOpenConns(1)
	// Otherwise, the beginning of the journal is only filled in later.
	must_exec(t, connection, "PRAGMA synchronous = OFF")
	must_exec(t, connection, "BEGIN IMMEDIATE")
	must_exec(t, connection, "UPDATE trkpt SET deleted = 1")
	journal, err := os.ReadFile(path + "-journal")
	if err != nil {
		t.Fatal(err)
	}
	must_exec(t, connection, "COMMIT")
	if err := os.WriteFile(path+"-journal", journal, 0o644); err != nil {
		t.Fatal(err)
	}
}

// answering gives the same answer to every question, and counts them.
func answering(gui *editor, answer prompt_answer) *int {
	count := 0
	gui.ask = func(question prompt, answered func(prompt_answer)) {
		count++
		answered(answer)
	}
	return &count
}

func TestOpeningAfterAnInterruptedSave(t *testing.T) {
	path := erasing_tester(t).gui.current.path
	interrupt_save(t, path)

	tester := new_editor_tester(t)
	gui := tester.gui
	questions := answering(gui, answer_cancel)
	gui.open(path)
	tester.wait(t)
	if *questions != 1 || gui.current != nil || !has_journal(path) || !strings.Contains(gui.problem, "Don't delete") {
		t.Errorf("after cancelling %d questions, the problem is %q", *questions, gui.problem)
	}

	questions = answering(gui, answer_yes)
	gui.open(path)
	tester.wait(t)
	tester.wait(t)
	if *questions != 1 || gui.problem != "" || has_journal(path) || gui.current == nil || len(gui.shown) == 0 {
		t.Fatalf("after repairing, the problem is %q", gui.problem)
	}
	expect_deleted(t, path)
	expect_rtree(t, path)
}

func TestSavingAfterAnInterruptedSave(t *testing.T) {
	for _, is_repaired := range []bool{true, false} {
		tester := erasing_tester(t)
		gui := tester.gui
		path := gui.current.path
		tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
		interrupt_save(t, path)
		finished := false
		if !is_repaired {
			answering(gui, answer_cancel)
			gui.save(false, func() { finished = true })
			if finished || !gui.has_unsaved() || !has_journal(path) || gui.problem == "" {
				t.Errorf("after cancelling, the problem is %q", gui.problem)
			}
			continue
		}
		questions := answering(gui, answer_yes)
		gui.save(false, func() { finished = true })
		if !finished || *questions != 1 || gui.has_unsaved() || gui.problem != "" {
			t.Errorf("after repairing, the problem is %q", gui.problem)
		}
		// Only what was erased here, and nothing from the interrupted save.
		expect_deleted(t, path, "phone 1 09:04")
		expect_rtree(t, path)
	}
}

func TestLoadingAfterAnInterruptedSave(t *testing.T) {
	tester := erasing_tester(t)
	gui := tester.gui
	path := gui.current.path
	tester.drag(tester.on_map(40.0002, 10), tester.on_map(40.0002, 10))
	shown := describe_shown(gui)
	interrupt_save(t, path)
	questions := answering(gui, answer_yes)
	gui.reload()
	tester.wait(t)
	tester.wait(t)
	if *questions != 1 || gui.problem != "" || has_journal(path) {
		t.Errorf("the problem is %q after %d questions", gui.problem, *questions)
	}
	if got := describe_shown(gui); got != shown || !gui.has_unsaved() {
		t.Errorf("showing %s, want %s", got, shown)
	}
}

func TestRepairingLeftoverJournals(t *testing.T) {
	for name, contents := range map[string][]byte{
		"empty":                {},
		"never used":           make([]byte, 1024),
		"not really a journal": []byte("something else"),
	} {
		path := erasing_tester(t).gui.current.path
		if err := os.WriteFile(path+"-journal", contents, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := repair_database(path); err != nil || has_journal(path) {
			t.Errorf("%s: %v", name, err)
		}
		expect_deleted(t, path)
	}
}

func TestNotRepairingWhileAnotherProgramWrites(t *testing.T) {
	for _, lock := range []string{"IMMEDIATE", "EXCLUSIVE"} {
		path := erasing_tester(t).gui.current.path
		other, err := open_database(path, "rw")
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		other.SetMaxOpenConns(1)
		must_exec(t, other, "BEGIN "+lock)
		must_exec(t, other, "UPDATE trkpt SET deleted = 1 WHERE device_id = 'tablet'")
		if err := repair_database(path); err == nil || !strings.Contains(err.Error(), "another program is writing") {
			t.Errorf("%s: repairing reported %v", lock, err)
		}
		if !has_journal(path) {
			t.Errorf("%s: the other program's journal is gone", lock)
		}
		must_exec(t, other, "COMMIT")
		if has_journal(path) {
			t.Errorf("%s: the other program left a journal", lock)
		}
		expect_deleted(t, path, "tablet 5 12:02", "tablet 5 12:03")
	}
}

func TestReadingAnInterruptedSave(t *testing.T) {
	path := erasing_tester(t).gui.current.path
	interrupt_save(t, path)
	_, err := open_database(path, "ro")
	var unfinished *unfinished_save
	if !errors.As(err, &unfinished) || unfinished.path != path {
		t.Errorf("opening reported %v", err)
	}
}
