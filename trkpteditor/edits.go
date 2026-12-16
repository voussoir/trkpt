package main

import "sort"

// An edit_step is one thing that can be undone, such as a stroke of the eraser.
// Every point in it was changed by it.
type edit_step struct {
	points []trkpt
	// What the points were changed to.
	deleted bool
}

// A point_change is the difference between a point and what is in the database.
type point_change struct {
	// The point as it was loaded, for checking that it is still the same.
	point trkpt
	// What is in the database, as far as we know.
	was_deleted bool
	deleted     bool
}

// An edit_log has every edit to the open database. Edits belong to points rather
// than to what is showing, so they aren't affected by looking at something else.
type edit_log struct {
	undo_steps []edit_step
	redo_steps []edit_step
	// The changes that haven't been saved, by point ID.
	changes map[int64]point_change
	// What has been saved since the points were loaded.
	saved map[int64]bool
}

func new_edit_log() *edit_log {
	return &edit_log{
		changes: make(map[int64]point_change),
		saved:   make(map[int64]bool),
	}
}

func (log *edit_log) was_deleted(point *trkpt) bool {
	if deleted, ok := log.saved[point.id]; ok {
		return deleted
	}
	return point.deleted != 0
}

func (log *edit_log) is_deleted(point *trkpt) bool {
	if change, ok := log.changes[point.id]; ok {
		return change.deleted
	}
	return log.was_deleted(point)
}

func (log *edit_log) unsaved_count() int {
	return len(log.changes)
}

func (log *edit_log) apply(points []trkpt, deleted bool) {
	for index := range points {
		point := &points[index]
		was_deleted := log.was_deleted(point)
		if was_deleted == deleted {
			// This is back to what is already saved.
			delete(log.changes, point.id)
			continue
		}
		log.changes[point.id] = point_change{point: *point, was_deleted: was_deleted, deleted: deleted}
	}
}

func (log *edit_log) add(step edit_step) {
	log.apply(step.points, step.deleted)
	log.undo_steps = append(log.undo_steps, step)
	log.redo_steps = nil
}

// undo returns the step that was undone.
func (log *edit_log) undo() (edit_step, bool) {
	if len(log.undo_steps) == 0 {
		return edit_step{}, false
	}
	last := len(log.undo_steps) - 1
	step := log.undo_steps[last]
	log.undo_steps = log.undo_steps[:last]
	log.redo_steps = append(log.redo_steps, step)
	log.apply(step.points, !step.deleted)
	return step, true
}

func (log *edit_log) redo() (edit_step, bool) {
	if len(log.redo_steps) == 0 {
		return edit_step{}, false
	}
	last := len(log.redo_steps) - 1
	step := log.redo_steps[last]
	log.redo_steps = log.redo_steps[:last]
	log.undo_steps = append(log.undo_steps, step)
	log.apply(step.points, step.deleted)
	return step, true
}

// unsaved returns a copy, in order of ID.
func (log *edit_log) unsaved() []point_change {
	changes := make([]point_change, 0, len(log.changes))
	for _, change := range log.changes {
		changes = append(changes, change)
	}
	sort.Slice(changes, func(a int, b int) bool { return changes[a].point.id < changes[b].point.id })
	return changes
}

// mark_saved is called with what was written to the database. There may have been
// more edits in the meantime, so the same points can still have unsaved changes.
func (log *edit_log) mark_saved(written []point_change) {
	for _, change := range written {
		id := change.point.id
		current := change.deleted
		if newer, ok := log.changes[id]; ok {
			current = newer.deleted
		} else {
			// It was undone while saving.
			current = change.was_deleted
		}
		log.saved[id] = change.deleted
		log.apply([]trkpt{change.point}, current)
	}
}

// forget drops changes that can't be saved, and the steps that they were part of.
func (log *edit_log) forget(changes []point_change) {
	forgotten := make(map[int64]bool, len(changes))
	for _, change := range changes {
		forgotten[change.point.id] = true
		delete(log.changes, change.point.id)
	}
	clean := func(steps []edit_step) []edit_step {
		var remaining []edit_step
		for _, step := range steps {
			var points []trkpt
			for _, point := range step.points {
				if !forgotten[point.id] {
					points = append(points, point)
				}
			}
			if len(points) > 0 {
				remaining = append(remaining, edit_step{points: points, deleted: step.deleted})
			}
		}
		return remaining
	}
	log.undo_steps = clean(log.undo_steps)
	log.redo_steps = clean(log.redo_steps)
}

// split separates the points that are showing from those that are erased. When
// nothing is erased, this returns the same slice.
func (log *edit_log) split(points []trkpt) (remaining []trkpt, erased []trkpt) {
	for index := range points {
		if !log.is_deleted(&points[index]) {
			if erased != nil {
				remaining = append(remaining, points[index])
			}
			continue
		}
		if erased == nil {
			remaining = append(make([]trkpt, 0, len(points)), points[:index]...)
		}
		erased = append(erased, points[index])
	}
	if erased == nil {
		return points, nil
	}
	return remaining, erased
}
