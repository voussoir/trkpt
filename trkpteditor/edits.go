package main

import (
	"cmp"
	"slices"
)

// A point_edit changes one point. Points are never really added or removed. A new
// point begins as one that was already erased, so that undoing it erases it.
type point_edit struct {
	before trkpt
	after  trkpt
}

// A home_edit changes one homepoint. Either side is nil if it doesn't exist.
type home_edit struct {
	before *homepoint
	after  *homepoint
}

// An edit_step is one thing that can be undone, such as a stroke of the eraser.
type edit_step struct {
	points []point_edit
	homes  []home_edit
}

func (step edit_step) is_empty() bool {
	return len(step.points) == 0 && len(step.homes) == 0
}

// reversed returns a step that undoes this one.
func (step edit_step) reversed() edit_step {
	var reversed edit_step
	for _, edit := range step.points {
		reversed.points = append(reversed.points, point_edit{before: edit.after, after: edit.before})
	}
	for _, edit := range step.homes {
		reversed.homes = append(reversed.homes, home_edit{before: edit.after, after: edit.before})
	}
	return reversed
}

// set_deleted makes a step that erases or restores points.
func set_deleted(points []trkpt, deleted bool) edit_step {
	var step edit_step
	for _, point := range points {
		changed := point
		changed.deleted = bit(deleted)
		step.points = append(step.points, point_edit{before: point, after: changed})
	}
	return step
}

func is_same_point(a trkpt, b trkpt) bool {
	return a.lat == b.lat && a.lon == b.lon && a.ele == b.ele && (a.deleted != 0) == (b.deleted != 0)
}

func is_same_home(a *homepoint, b *homepoint) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// A point_change is the difference between a point and what is in the database.
type point_change struct {
	// The point as it is in the database. This is nil for a new point.
	was *trkpt
	now trkpt
}

type home_change struct {
	was *homepoint
	now *homepoint
}

type change_set struct {
	points []point_change
	homes  []home_change
}

func (changes change_set) count() int {
	return len(changes.points) + len(changes.homes)
}

// An edit_log has every edit to the open database. Edits belong to points rather
// than to what is showing, so they aren't affected by looking at something else.
type edit_log struct {
	undo_steps []edit_step
	redo_steps []edit_step

	// The latest version of everything that has been edited, by ID. New points
	// have negative IDs until they are saved. A homepoint that was deleted is nil.
	points map[int64]trkpt
	homes  map[int64]*homepoint
	// What the database has for those, as far as we know. New points and
	// homepoints aren't in here.
	saved_points map[int64]trkpt
	saved_homes  map[int64]*homepoint
	// The ones that are different from what the database has.
	unsaved_points map[int64]bool
	unsaved_homes  map[int64]bool
	// Points that were added, whether or not they have been saved.
	added map[int64]bool
	// The last ID that was given to a new point.
	last_id int64
	// This goes up with every change.
	version int
}

func new_edit_log() *edit_log {
	return &edit_log{
		points:         make(map[int64]trkpt),
		homes:          make(map[int64]*homepoint),
		saved_points:   make(map[int64]trkpt),
		saved_homes:    make(map[int64]*homepoint),
		unsaved_points: make(map[int64]bool),
		unsaved_homes:  make(map[int64]bool),
		added:          make(map[int64]bool),
	}
}

// latest returns a point with any edits applied to it.
func (log *edit_log) latest(point trkpt) trkpt {
	if edited, ok := log.points[point.id]; ok {
		return edited
	}
	return point
}

func (log *edit_log) is_deleted(point *trkpt) bool {
	if edited, ok := log.points[point.id]; ok {
		return edited.deleted != 0
	}
	return point.deleted != 0
}

func (log *edit_log) unsaved_count() int {
	return len(log.unsaved_points) + len(log.unsaved_homes)
}

// time_edits returns the unsaved changes to which times a device has points at that
// are accurate enough.
func (log *edit_log) time_edits(device_id string, max_accuracy float64) time_edits {
	edits := time_edits{erased: make(map[int64]bool)}
	for id := range log.unsaved_points {
		point := log.points[id]
		switch {
		case point.device_id != device_id:
		case point.deleted != 0:
			edits.erased[point.time] = true
		case point.accuracy <= max_accuracy:
			edits.existing = append(edits.existing, point.time)
		}
	}
	slices.Sort(edits.existing)
	return edits
}

// new_point prepares a point to be added. The step that adds it must still be
// given to add.
func (log *edit_log) new_point(point trkpt) edit_step {
	log.last_id--
	point.id = log.last_id
	log.added[point.id] = true
	point.deleted = 0
	erased := point
	erased.deleted = 1
	return edit_step{points: []point_edit{{before: erased, after: point}}}
}

func (log *edit_log) check_point(id int64) {
	saved, is_saved := log.saved_points[id]
	point := log.points[id]
	is_unsaved := !is_same_point(point, saved)
	if !is_saved {
		// There's no reason to save a new point that was erased again.
		is_unsaved = point.deleted == 0
	}
	if is_unsaved {
		log.unsaved_points[id] = true
	} else {
		delete(log.unsaved_points, id)
	}
}

func (log *edit_log) check_home(id int64) {
	if is_same_home(log.homes[id], log.saved_homes[id]) {
		delete(log.unsaved_homes, id)
	} else {
		log.unsaved_homes[id] = true
	}
}

func (log *edit_log) apply(step edit_step) {
	log.version++
	for _, edit := range step.points {
		id := edit.after.id
		if _, ok := log.points[id]; !ok && id > 0 {
			// This is the first edit, so the point is still as it was loaded.
			log.saved_points[id] = edit.before
		}
		log.points[id] = edit.after
		log.check_point(id)
	}
	for _, edit := range step.homes {
		id := home_edit_id(edit)
		if _, ok := log.homes[id]; !ok && edit.before != nil {
			log.saved_homes[id] = edit.before
		}
		log.homes[id] = edit.after
		log.check_home(id)
	}
}

func home_edit_id(edit home_edit) int64 {
	if edit.before != nil {
		return edit.before.id
	}
	return edit.after.id
}

func (log *edit_log) add(step edit_step) {
	log.apply(step)
	log.undo_steps = append(log.undo_steps, step)
	log.redo_steps = nil
}

// undo returns what was changed.
func (log *edit_log) undo() (edit_step, bool) {
	if len(log.undo_steps) == 0 {
		return edit_step{}, false
	}
	last := len(log.undo_steps) - 1
	step := log.undo_steps[last]
	log.undo_steps = log.undo_steps[:last]
	log.redo_steps = append(log.redo_steps, step)
	reversed := step.reversed()
	log.apply(reversed)
	return reversed, true
}

func (log *edit_log) redo() (edit_step, bool) {
	if len(log.redo_steps) == 0 {
		return edit_step{}, false
	}
	last := len(log.redo_steps) - 1
	step := log.redo_steps[last]
	log.redo_steps = log.redo_steps[:last]
	log.undo_steps = append(log.undo_steps, step)
	log.apply(step)
	return step, true
}

// unsaved returns a copy, in order of ID.
func (log *edit_log) unsaved() change_set {
	var changes change_set
	for id := range log.unsaved_points {
		change := point_change{now: log.points[id]}
		if saved, ok := log.saved_points[id]; ok {
			change.was = &saved
		}
		changes.points = append(changes.points, change)
	}
	slices.SortFunc(changes.points, func(a point_change, b point_change) int {
		return cmp.Compare(a.now.id, b.now.id)
	})
	for id := range log.unsaved_homes {
		changes.homes = append(changes.homes, home_change{was: log.saved_homes[id], now: log.homes[id]})
	}
	slices.SortFunc(changes.homes, func(a home_change, b home_change) int {
		return cmp.Compare(home_change_id(a), home_change_id(b))
	})
	return changes
}

func home_change_id(change home_change) int64 {
	return home_edit_id(home_edit{before: change.was, after: change.now})
}

// A saved_point says what happened to a new point when it was written.
type saved_point struct {
	old_id int64
	id     int64
	// This is different if another point already had the same time.
	time int64
}

// mark_saved is called with what was written to the database. There may have been
// more edits in the meantime, so the same points can still have unsaved changes.
func (log *edit_log) mark_saved(written change_set, new_points []saved_point) {
	given := make(map[int64]saved_point, len(new_points))
	for _, point := range new_points {
		given[point.old_id] = point
	}
	if len(given) > 0 {
		log.replace_ids(given)
	}
	for _, change := range written.points {
		point := change.now
		if replacement, ok := given[point.id]; ok {
			point.id = replacement.id
			point.time = replacement.time
		}
		log.saved_points[point.id] = point
		log.check_point(point.id)
	}
	for _, change := range written.homes {
		id := home_change_id(change)
		if change.now == nil {
			delete(log.saved_homes, id)
		} else {
			log.saved_homes[id] = change.now
		}
		log.check_home(id)
	}
}

// replace_ids gives new points the IDs that they have in the database.
func (log *edit_log) replace_ids(given map[int64]saved_point) {
	replace := func(point trkpt) trkpt {
		if replacement, ok := given[point.id]; ok {
			point.id = replacement.id
			point.time = replacement.time
		}
		return point
	}
	for old_id, replacement := range given {
		log.points[replacement.id] = replace(log.points[old_id])
		log.added[replacement.id] = true
		delete(log.points, old_id)
		delete(log.added, old_id)
		delete(log.unsaved_points, old_id)
	}
	for _, steps := range [][]edit_step{log.undo_steps, log.redo_steps} {
		for _, step := range steps {
			for index := range step.points {
				step.points[index].before = replace(step.points[index].before)
				step.points[index].after = replace(step.points[index].after)
			}
		}
	}
}

// forget drops changes that can't be saved, and the parts of steps that made them.
func (log *edit_log) forget(changes change_set) {
	points := make(map[int64]bool)
	for _, change := range changes.points {
		id := change.now.id
		points[id] = true
		delete(log.points, id)
		delete(log.saved_points, id)
		delete(log.unsaved_points, id)
		delete(log.added, id)
	}
	homes := make(map[int64]bool)
	for _, change := range changes.homes {
		id := home_change_id(change)
		homes[id] = true
		delete(log.homes, id)
		delete(log.saved_homes, id)
		delete(log.unsaved_homes, id)
	}
	clean := func(steps []edit_step) []edit_step {
		var remaining []edit_step
		for _, step := range steps {
			var cleaned edit_step
			for _, edit := range step.points {
				if !points[edit.after.id] {
					cleaned.points = append(cleaned.points, edit)
				}
			}
			for _, edit := range step.homes {
				if !homes[home_edit_id(edit)] {
					cleaned.homes = append(cleaned.homes, edit)
				}
			}
			if !cleaned.is_empty() {
				remaining = append(remaining, cleaned)
			}
		}
		return remaining
	}
	log.undo_steps = clean(log.undo_steps)
	log.redo_steps = clean(log.redo_steps)
}

// forget_saved is for when another program has changed the database. Points that
// don't have unsaved changes should be shown as they are now.
func (log *edit_log) forget_saved() {
	for id := range log.points {
		if !log.unsaved_points[id] {
			delete(log.points, id)
			delete(log.saved_points, id)
			delete(log.added, id)
		}
	}
	for id := range log.homes {
		if !log.unsaved_homes[id] {
			delete(log.homes, id)
			delete(log.saved_homes, id)
		}
	}
}

// added_points returns the points that were added to a device, in order of time.
// This includes ones that have been erased.
func (log *edit_log) added_points(device_id string) []trkpt {
	var found []trkpt
	for id := range log.added {
		if point, ok := log.points[id]; ok && point.device_id == device_id {
			found = append(found, point)
		}
	}
	slices.SortFunc(found, func(a trkpt, b trkpt) int {
		return cmp.Compare(a.time, b.time)
	})
	return found
}

// with_added merges added points into a track. Any that have been saved might have
// been loaded since then, so those are left out.
func with_added(points []trkpt, added []trkpt) []trkpt {
	if len(added) == 0 {
		return points
	}
	merged := make([]trkpt, 0, len(points)+len(added))
	for _, point := range points {
		for len(added) > 0 && added[0].time < point.time {
			merged = append(merged, added[0])
			added = added[1:]
		}
		if len(added) > 0 && added[0].time == point.time {
			added = added[1:]
		}
		merged = append(merged, point)
	}
	return append(merged, added...)
}

// split applies the edits to some points, and separates the ones that are showing
// from those that are erased. When nothing was edited, this returns the same
// slice.
func (log *edit_log) split(points []trkpt) (remaining []trkpt, erased []trkpt) {
	is_copied := false
	for index := range points {
		point := points[index]
		edited, is_edited := log.points[point.id]
		if is_edited {
			point = edited
		}
		if (is_edited || point.deleted != 0) && !is_copied {
			is_copied = true
			remaining = append(make([]trkpt, 0, len(points)), points[:index]...)
		}
		switch {
		case point.deleted != 0:
			erased = append(erased, point)
		case is_copied:
			remaining = append(remaining, point)
		}
	}
	if !is_copied {
		return points, nil
	}
	return remaining, erased
}

// current_homepoints applies the edits to the homepoints that were loaded.
func (log *edit_log) current_homepoints(loaded []homepoint) []homepoint {
	var current []homepoint
	seen := make(map[int64]bool)
	for _, home := range loaded {
		seen[home.id] = true
		edited, is_edited := log.homes[home.id]
		switch {
		case !is_edited:
			current = append(current, home)
		case edited != nil:
			current = append(current, *edited)
		}
	}
	for id, edited := range log.homes {
		if edited != nil && !seen[id] {
			current = append(current, *edited)
		}
	}
	sort_homepoints(current)
	return current
}
