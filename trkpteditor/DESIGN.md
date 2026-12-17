trkpteditor design
==================

Status: all of the milestones are done. See [Milestones](#milestones).

trkpteditor is a desktop viewer and editor for trkpt databases. It shows recorded tracks on a map, lets you choose what to view by time or by place, and lets you edit trackpoints and homepoints. It can also export what you're viewing to GPX.

It also adds something trkpt doesn't have: an eraser, like the one in an image editor, for removing many points at once. This is useful for cleaning up the clouds of points that build up while the phone is stationary.

## Decisions

| Topic | Decision |
|---|---|
| Toolkit | Go with Gio, for Windows and Mac |
| Location | `trkpt/trkpteditor`, as its own Go module |
| Data | One combined trkpt database, merged from several phones' files, currently 1.4 GB |
| Phones | Edits stay in the combined file and don't go back to the phones |
| Saving | Edits stay in memory until Save; no automatic backups |
| Devices | Treated like layers: all start visible and unlocked, and tools affect any that are both |
| Starting view | Today, or the latest day with points |
| Choosing points | By time, or by place with **When was I here** |
| Eraser | Removes every visible point under the brush |
| Homepoints | Create, edit, move, resize and delete |
| GPX export | **File > Export to GPX**: one file, with a separate track for each device |
| Number of points | No built-in limit; optimize only if it turns out to be slow |
| Time zone | The computer's, switchable |
| Appearance | Light or dark, applied to the map and interface together |
| Layout | Panels dock at the sides or float over the map |
| Version | One `VERSION` constant, starting at `0.1.0` |
| Icons | Reused from the Android app where possible |

Not included: importing GPX, recording, merging databases, upgrading database schemas, and sending edits back to the phones.

## Layout

- **Menu bar:** **File** contains Open, Open Recent, Save, Export to GPX and Quit. Open Recent has the last five databases that were opened, with the latest first. Files that can't be found stay in the list, in case they're on a drive that isn't connected. On a Mac, Quit is in the menu named after the program. **Edit** contains Undo, Redo and the tools. **View** shows or hides each panel and switches between light and dark. It also has Zoom in, Zoom out and Fit track.
- **Toolbar:** Back, then Undo, Redo and Save, then the tools: Select, the lasso, the restore brush and the eraser. After those, there's room for messages, such as the number of unsaved changes. The version number is at the right end. The size of the brush is shown over the map.
- **Center:** the map.
- **Panels:** Days, Tracks, Homepoints, Details and Timeline.

Light and dark apply to the map and interface together. Dark mode inverts the OSM tiles, as trkpt does.

### Panels

Panels start docked: Days and Homepoints as tabs at the top left, Tracks below them, Details on the right, and Timeline along the bottom.

- **Float:** drag a panel by its title bar, or a tab by its label, to detach it. It then floats over the map and can be moved anywhere inside the main window.
- **Dock:** drag it to the left, right or bottom edge. Dropping it on another panel's title makes it a tab there, and dropping it on either half of a docked panel puts it on that side.
- **Close:** use the X in the title bar. The **View** menu brings it back.
- **Hide everything:** Ctrl+\ (Cmd+\ on a Mac) hides all the panels, so the map fills the window. Pressing it again restores them.

Each panel's position, size and docked state are remembered. If the main window gets smaller, floating panels are moved to stay inside it. Clicks and brush strokes on a panel don't reach the map underneath.

The main window's position, size and maximized state are remembered too. Gio can't set a window's position, so `window_windows.go` and `window_darwin.m` use each system's own functions. A window that would be off the screen is moved back onto it. On a Mac, full screen isn't remembered, only the window's size from before it.

Panels can't leave the main window. Gio supports several windows but can't set their positions, so separate windows would need extra code for each platform.

### Tracks panel

This lists the tracks that match what was chosen, with the latest first. See [Choosing what to view](#choosing-what-to-view). Each row is one continuous track from one device, with its date, starting time, length and number of points. Many are very short, which can make them worth cleaning up.

At the top, Previous and Next step to the earlier or later track. Ctrl+[ goes up the list, to the later track, and Ctrl+] goes down, to the earlier one (Cmd on a Mac).

- All tracks are ticked at first. Untick one to hide it, which also protects it from editing. Nothing else in this panel hides or shows anything.
- Click a track to select its points, or Shift-click to add them to the selection. An unticked track can't be clicked. A track is highlighted while all of its points are selected, however that was done.
- If the whole track is already in view, the map doesn't move, so clicking through several isn't disorienting. Otherwise it pans, and only zooms out if the track doesn't fit.

While the same area is chosen, unticked tracks stay unticked, even if the range of times changes. Without an area, they stay unticked for as long as they are within the range.

### Days panel

The days are shortcuts for choosing a range of times. Previous and Next go to the nearest day with points. Ctrl+Shift+[ goes up the list, to the later day, and Ctrl+Shift+] goes down, to the earlier one (Cmd on a Mac).

While an area is chosen, only the days with points inside it are listed. Choosing one keeps the area, and only moves the map if it needs to. The first row, such as **All 12 days**, goes back to every day.

Settings from when Visits was a panel still work. Tracks takes its place, and goes below Days if they were tabs in the same place.

### Timeline panel

The title bar has the typed start and end times in the middle, and the time zone at the right. If the panel is too narrow, they move below the title.

Each device has a row, like the layers in a drawing program or the tracks in an audio editor. Beside the graph, it has the device's color and name, an eye to show or hide it, and a lock. When there are more devices than fit, the rows scroll.

Every device starts visible and unlocked. Locked and hidden devices have faded names:

- **Locked** devices stay visible, but editing tools don't affect them.
- **Hidden** devices keep their rows, but the rows are empty. Days that only have their points are left out of the list of days and skipped by the previous and next day buttons.

### Details panel

With nothing selected, this shows distance, duration, pauses and speed for each device. A selected homepoint has its settings. One selected point has its time, coordinates, elevation, accuracy, satellites and provider.

Several selected points have how many there are, the first and last times, distance, duration and speed. If they are from several devices, each device has its own. Deleted points are counted separately and left out of the rest.

Distance and duration are added up over each run of selected points, without the gaps between runs. A run ends at:

- a point that isn't selected,
- a gap over 5 minutes, or
- a place where the track left the When was I here area. Otherwise, a straight line across the gap would be counted.

Below those are the actions for the selection:

| Button | Shown when |
|---|---|
| Delete, Restore | Something selected can be deleted or restored |
| Interpolate | One point is selected, then another is clicked. Or two points from one device are selected |
| Straighten | The same as Interpolate, or one unbroken run is selected |
| Use as start, Use as end | Any points are selected. These use the earliest or the latest |
| Isolate segment | Everything selected is in one segment, even if it's in separate runs |

## Choosing what to view

Everything on the map matches three choices, and the Tracks panel lists the results:

| Choice | Made with |
|---|---|
| Time | The timeline, the Days panel, or **Use as start** and **Use as end** |
| Area | **When was I here**. The Homepoints panel helps to get to the place |
| Devices | The eyes in the timeline |

### By time

When a database is opened, today is loaded. If today has no points, the most recent day that has some is loaded instead, and the timeline and the Days panel make that clear.

- Click a day to load it, or Shift-click for a span. A range can cross midnight.
- The timeline shows point density for each device. Scroll with a wheel or pinch to zoom from hours to months, drag the ends to resize the range, or drag the middle to move it. Dragging from outside the range selects a new one. Dragging anywhere with the right or middle button pans.
- Typed times give exact ranges.
- Days and times use the computer's time zone until another is chosen. The zone in use is always shown, and daylight saving changes are respected.

### By accuracy

Each point has an accuracy, which is how far away it could really be. A smaller number is better. Points that are less accurate than a limit are hidden, as in trkpt, which helps with junk from a poor signal.

- The button before the start and end times shows the limit, such as **30 m or better**, and opens a slider. It's in the View menu too, for when the timeline is too narrow for the button. The map changes while the slider moves.
- The limit starts at 30 m, trkpt's default. It's remembered between runs, and Back doesn't change it.
- Next to the button is how many points are hidden because of it, from the visible devices in the range of times or the area. Deleted points aren't included.
- The days, the timeline and the tracks only include points that are accurate enough. Hiding points can leave a gap of more than 5 minutes, which splits a track in two.
- Hidden points can't be selected, edited or exported. Straighten leaves them where they are.
- Points without an accuracy are only shown with **Any accuracy**.

Every point in the range is loaded, and the filter is applied in memory, so moving the slider doesn't read the database. The counts for the days and the timeline are read again once it's let go. Until each part is ready, it keeps its old counts.

### By place: When was I here

1. Move the map to a place, by panning or choosing a homepoint.
2. Press **When was I here**, which is the button with the crosshair below the zoom buttons on the map. It's highlighted while an area is chosen.

As in trkpt, this shows every point inside the area visible on the map, from any date. The start and end times change to the earliest and latest of those points, so any day that was chosen before is forgotten. To combine them, press **When was I here** first, and then choose a day.

The Tracks panel then lists each time that a device was there. A trip that passes through twice is listed twice, because each has its own time. To see a whole trip, click it and choose **Isolate segment**. This extends it in both directions until it reaches a gap over 5 minutes, like trkpt's `expand_to_trkseg_bounds`, and clears the area.

A track is a run of one device's points, with no gap over 5 minutes. This is trkpt's `STOP_OVER_THRESHOLD`. Erased points still count towards this, so erasing the middle of a long stay doesn't split it into two tracks. A track that is completely erased is only listed while the restore brush is in use.

If nothing is found, the list is simply empty, and the range of times stays the same.

The area is outlined and stays fixed while you pan. It only changes when you press **When was I here** again.

**Clearing the area.** There's an X on the top right corner of the outline. If that corner is out of view, the X stays at the edge of the map, because there is no other button for this. It shows everything again, wherever it is, without moving the map. The range of times becomes:

1. The one that's showing, if it was changed since the search, such as by choosing a day.
2. Otherwise, the whole days of whatever is selected, from the first until the last.
3. Otherwise, the one from before the search.

The range from the search itself isn't kept, because a place that's visited often would load almost the whole database. In a test database, the ranges found at 6 of 7 homepoints contained 77 to 100% of all the points. For the same reason, if the selected days are far enough apart to have over a million points between them, only the day of the track that was clicked last is shown.

While an area is chosen, clicking a track only selects the part inside the area. Once the area is cleared, the rest of it is selected too, as far as it's within the range. Points that were selected by themselves stay as they are.

### Going back

**Back**, at the left of the toolbar, returns to what was showing before, like in a web browser. Alt+Left does the same. It restores the range of times, the area, the ticks and the position of the map. The last 50 steps are remembered until another database is opened.

- **These are steps:** choosing a day, **When was I here**, clearing the area, **Isolate segment**, **Use as start** and **Use as end**, typing a time, and each drag on the timeline.
- **These aren't:** ticks, the eyes of the devices, and moving the map. Back never changes the eyes, because they can be reversed with one click.

For example, after searching a place, choosing a day, and clearing the area to see that whole day, going back twice returns to the results of the search.

Back doesn't affect edits, which have Undo. Changing what's shown never discards unsaved edits.

### Example: cleaning up a cloud

1. Move the map to the place and press **When was I here**.
2. Untick any tracks you want to leave alone.
3. Erase the cloud. One stroke covers every ticked track on unlocked devices.
4. Save.

## Map

- Drag with the right or middle button to pan, or with the left button while holding Space. Scroll with a wheel to zoom at the cursor. With the Select tool, double-click to zoom in.
- On a touchpad, swiping with two fingers pans and pinching zooms. On the timeline, swiping sideways pans, swiping up or down does nothing, and pinching zooms. Holding Ctrl (or Cmd on a Mac) while scrolling always zooms. Gio doesn't report pinches or the kind of device, so `touchpad_windows.go` and `touchpad_darwin.m` do. Windows sends the same messages for a wheel and a swipe, but it also reports when fingers are on a touchpad, so scrolling just after that is a swipe. The size of the steps isn't used, because many mice have smooth wheels. This needs a precision touchpad, which most laptops have. Others zoom like a wheel.
- The start and end of each segment are marked, and lines break at gaps over 5 minutes.
- Individual points can be selected from zoom 16, as in trkpt. The eraser works at any zoom.
- Tiles are cached on disk. While a tile loads, a scaled-up tile from a lower zoom is shown.
- OSM's tile policy requires attribution, a User-Agent that identifies the program, and caching, and forbids bulk downloading. The tile URL is configurable.
- The User-Agent is `voussoir/trkpteditor v0.1.0`, with the number taken from `VERSION`.
- Requesting tiles reveals the areas being viewed to the tile server. Trackpoints are never sent anywhere.

### When the map moves by itself

Going somewhere new moves the map, but narrowing down what is already showing doesn't.

- **Shows everything:** opening a database, choosing a day without an area, and **Fit track**.
- **Moves only if something isn't completely in view:** choosing a track, or a day while an area is chosen. It pans, and only zooms out if it has to.
- **Shows everything only if no points are in view:** typing a time.
- **Goes to one place:** choosing a homepoint, and **Back**, which returns to where the map was.
- **Stays:** everything else, such as **When was I here**, clearing the area, **Isolate segment**, dragging the timeline, **Use as start** and **Use as end**, ticks, devices and editing.

## Editing points

| Tool | Behavior |
|---|---|
| Eraser | Marks points under the brush as deleted |
| Restore brush | Shows deleted points as hollow circles and brings back those under the brush |
| Select | Click to select a point or homepoint. If both are near the mouse, the homepoint is selected. Drag something that's selected to move it. Drag from anywhere else to select the points in a rectangle, or hold Shift to add them to the ones already selected |
| Lasso | The same as Select, but draws around the points freely |
| Interpolate | Add a point halfway between the two selected points |
| Straighten | Move the points between the first and last selected points onto a line, skipping any that would move more than 30 m |
| Use as start / end | Set the start or end time to the earliest or latest selected point's |
| Isolate segment | Show only the segment containing the selected points |

**Selection.** Every way of selecting points makes the same kind of selection, which is a set of points. The Details panel describes it.

- Changing tools keeps the selection, including for the eraser and restore brush. Deleted points can only be seen and selected with the restore brush, so they are unselected when changing to another tool.
- Points leave the selection when they are hidden, deleted or restored.
- Shift-click adds or removes a point. Clicking an empty part of the map unselects everything, and so does Ctrl+D (Cmd+D on a Mac).
- Ctrl+A selects every point that matches what was chosen to view, even outside the part of the map in view, except on locked devices and in unticked tracks. Deleted points are included with the restore brush. While typing, it selects the text instead.
- Right-clicking a selected point keeps the selection.

**Brush.** It's a circle sized in screen pixels, with its size also shown in meters. Points are tested against the whole path between mouse positions, so fast strokes don't skip any. Affected points turn hollow during the stroke, and each stroke is one undo step. Escape cancels a stroke. `[` and `]` change the size of the brush, and `S`, `L`, `R` and `E` choose Select, the lasso, the restore brush and the eraser.

**What can be edited.** A point is affected only if its device is visible and unlocked, it's inside the time range and ticked tracks, and it passes the accuracy filter.

**Right-click menu.** Right-clicking a point, a homepoint or the map shows what can be done there. Like the menu bar, it's the system's own menu. The same actions are in the Details panel. It shows the same shortcuts as the menu bar.

**Moving points.** They have to be selected before they can be dragged, which prevents accidents. Dragging any selected point moves all of them together, as one undo step. While they're dragged, lines show where they will connect. Escape puts them back. Points on locked devices stay where they are. Points can only be dragged from zoom 16, where they can also be clicked. Otherwise, a small movement while zoomed out could move them by kilometers.

**Keys for the selection.** These do nothing if they don't apply, and are in the Edit menu too:

| Key | Action |
|---|---|
| `Delete` | Erase the selected points, or delete the selected homepoint |
| `Shift+Delete` | Restore the selected points |
| `T` | Straighten |
| `I` | Isolate segment |

**One device at a time.** Interpolate and Straighten need all of the selected points to be from the same device. Interpolate needs exactly two. Straighten also works with more, if they are in a row with none left out.

**Finding the segment.** Points don't record which segment they belong to. A segment is one device's points, in order of time, with no gap over 5 minutes. If the earliest and latest selected points are from the same device and the same segment, so is everything between them.

- **By time:** the start of each segment is already noted when points are loaded, so this only needs a lookup.
- **During When was I here:** only points inside the area are loaded, so a trip that leaves and comes back looks like it has a gap. If there seems to be one, the device's times are read from the database, from the earliest selected point until the first real gap or the latest selected point. This uses the `(device_id, time)` index and runs in the background, so the button may appear a moment late. Unsaved edits are taken into account.

Deleted points don't count, so deleting more than 5 minutes from the middle of a segment splits it, as it does on the map. For scale, finding all 689 segments among the 224,697 points of a test database took 0.36 seconds.

After a long stay is erased, the line breaks there if the gap is over 5 minutes. If it's shorter, a straight line joins the remaining points.

## Homepoints

Homepoints look as they do in trkpt: a yellow house icon with a translucent circle showing the radius. They can be hidden.

- **Create:** right-click the map and choose **Add homepoint here**. This replaces trkpt's long press.
- **Edit:** while a homepoint is selected, its name, radius in meters and pruning level can be changed in the Details panel. A new homepoint is selected right away, ready for its name to be typed.
- **Move and resize:** click a homepoint to select it. Then drag the icon to move it, or the edge of the circle to change the radius. Selecting it first prevents accidental moves.
- **Delete:** from the right-click menu, the Details panel or the Delete key.
- **Go to:** choose one in the **Homepoints** panel to center the map on it.

The pruning levels use trkpt's wording: "Keep all, no sleep", "Prune stays, can sleep" and "Prune all, can sleep". New homepoints default to "Prune stays, can sleep", as in trkpt, with a radius of 25 m. The name can't be blank, and the radius must be more than 0.

Homepoint changes are included in undo and are written on Save, like point edits.

Three things to know:

- **Homepoints here don't affect recording.** Pruning happens on the phone, using the homepoints in the phone's own database. In the combined file, they only mark and name places.
- **Deletion is permanent once saved.** Unlike trackpoints, homepoints have no `deleted` column, so the row is removed.
- **The merge doesn't copy homepoints.** The phones' homepoints won't appear in the combined file, and the ones you create, change or delete here aren't affected by merging.

## Exporting to GPX

**File > Export to GPX** exports the track being viewed. A save dialog suggests a name in trkpt's style, such as `2026-12-11 phone.gpx`, or `2026-12-11--2026-12-13 phone.gpx` for several days.

**What's exported:** the points shown on the map, from all visible devices, within the time range, ticked tracks and accuracy filter. Locked devices are included, since a lock only prevents editing. Unsaved edits are included too, so the file matches the screen. Deleted points and homepoints are left out.

**Format:** the same as `export_gpx` in `Track.kt`:

- GPX 1.1, with the name, application and device in `<metadata>`. The application is `trkpteditor` followed by `VERSION`.
- A new `<trkseg>` wherever there's a gap over 5 minutes.
- For each point: `lat`, `lon`, `<time>` in UTC with milliseconds, `<unix>`, `<ele>`, `<accuracy>` and `<sat>`.

`<application>`, `<device>`, `<unix>` and `<accuracy>` aren't part of the GPX standard. Most programs should ignore them, but a strict validator would reject the file. They are kept because `import_gpx.py` reads most of them.

**Differences from trkpt:**

- Each device gets its own `<trk>`, named after the device. trkpt writes a single track, so points from several devices would be joined together.
- With several devices, `<device>` is left out of `<metadata>`, because it can't describe them all. `import_gpx.py` would then assign every point to a device called `import_gpx`. To keep devices separate for importing, show and export one at a time.
- If a point has no elevation, `<ele>` is left out. trkpt writes 0.

## Icons

Icons come from the Android app's `res/drawable` folder. They are simple filled shapes with no strokes or gradients, so they can be converted once to IconVG, the format Gio uses, and tinted for light or dark mode. The converted files are kept in the project, so building doesn't need the conversion step.

| Use | Android icon |
|---|---|
| Homepoint | `ic_homepoint_24dp` |
| Track start and end | `ic_marker_track_start_48dp`, `ic_marker_track_end_48dp` |
| Selected point | None, it is a circle in the color of the device |
| When was I here | `ic_gps_24dp` |
| Use as start, use as end | `ic_start_here_24dp`, `ic_end_here_24dp` |
| Isolate segment | `ic_timeline_24dp` |
| Interpolate, Straighten | `ic_interpolate_24dp`, `ic_straighten_24dp` |
| Delete, Undo | `ic_delete_24dp`, `ic_undo_24dp` |
| Zoom in, zoom out | `ic_zoom_in_24dp`, `ic_zoom_out_24dp` |
| Export to GPX | `ic_save_to_storage_24dp` |
| Device, locked | `ic_smartphone_24dp`, `ic_lock_24dp` |

The Android app has no icons for the eraser, Select, restore brush, lasso, show/hide or unlocked, so those need new ones in a matching style. The program's own icon can be made from `trkpt.svg`.

## Database

The schema is defined in `Database.kt`. The editor opens only version 3 databases, and asks you to upgrade older ones with trkpt first.

- **Delete and restore** a point by setting `deleted` to 1 or 0. Point rows are never removed.
- **Move** a point by updating `lat`, `lon` and, for Straighten, `ele`.
- **Interpolate** by inserting a row with the provider `interpolated` and an accuracy of 0, as trkpt does.
- **Homepoints** are inserted, updated and deleted in `homepoints`. New ones get a random ID, as in trkpt.
- The existing triggers keep `trkpt_rtree` up to date.

Two behaviors to handle, both confirmed with SQLite:

1. **The R-tree is approximate.** It stores 32-bit values, so a current timestamp became a range 262 seconds wide, and positions were off by about a meter. **When was I here** can use it to narrow down the points, but must then check the exact `lat` and `lon`. Time ranges must use the `(device_id, time)` index.
2. **Deleted points still reserve their timestamp.** `UNIQUE (device_id, time)` includes them, so interpolating at the time of a deleted point fails. The editor uses the nearest free millisecond. It checks again while saving, because another program could have added points since then.

### Merging again later

Your merge skips points that already exist, so edits survive it:

- **Erased points stay erased**, because the row is still there with the same device and time.
- **Moved points stay where you put them**, for the same reason.

This relies on erasing never removing rows, so the editor won't offer to purge deleted points.

## Saving

1. Start a transaction that stops other programs from writing.
2. Apply each edit only if its point still has the same ID, device, time, position and deleted state as when it was loaded.
3. If every edit could be applied, commit. Otherwise, roll back everything and keep the edits in memory.

This means a file that changed in the meantime, such as after a merge, can still be saved to, as long as the edited points are the same. If some of them aren't, the editor says how many and offers to save the others.

The file's size, modified time and SQLite's internal change counter are used to notice when another program has changed it, so that nothing out of date is shown.

**Other safeguards:**

- The file is opened only while loading or saving, so other programs can use it in between.
- If there is a `-journal` file, saving waits for the database to be repaired, as described below.
- Closing the window, quitting, or opening another database with unsaved edits asks first. Quitting a Mac program doesn't close its windows first, so `menu_darwin.m` handles that separately.
- Undo still works after saving. Undoing a saved edit counts as a new unsaved edit.

**No automatic backups.** The program never copies the database. Erased points can be brought back at any time with the restore brush, but these saved changes can only be reversed with Undo, until the program is closed:

- The original positions of points that were moved or straightened.
- Homepoints that were changed or deleted.

A crash loses unsaved edits.

**Unfinished saves.** If the computer stops during a save, the database can be half written, but SQLite's `-journal` file next to it has what is needed to undo that. The journal must never be deleted by hand. SQLite only uses it when the file is opened for writing, and the editor opens files for reading, so `repair.go` offers to do that. It asks first, because SQLite can't notice a program on another computer that has the same file, such as in a synced folder. On the same computer, SQLite's locks show whether another program is still writing, and then nothing is repaired.

## Technical approach

- **Version:** `version.go` defines `const VERSION = "0.1.0"`. The User-Agent, GPX files and Windows build details all take the number from there, so it only needs changing in one place.
- **SQLite:** `modernc.org/sqlite` is pure Go, which keeps the `CGO_ENABLED=0` Windows build used for PGUI. Tests confirm that it supports the R-tree and runs trkpt's triggers correctly.
- **Memory:** points being viewed are loaded into memory. Edits are kept separately, so they survive changing the view.
- **Large files:** the whole database is never loaded at once. Loading a time range uses an index, so it doesn't depend on the size of the file. Listing every day that has points does have to read the whole table, so the list of days and the timeline fill in while the map is already usable.
- **Drawing:** `shape_tiles.go` draws tracks and points into images, which Gio then shows. Giving the shapes to Gio was slower, and each one leaves a tiny error in the pixels below it. With hundreds of thousands of points, those added up to visible streaks. The images are kept while the map is panned, and drawn again after zooming or a change. Points that land on the same pixel are skipped.
- **File dialogs:** `gioui.org/x/explorer`. Dropping files onto the window isn't planned, because Gio doesn't appear to support it.
- **Panels:** Gio has no docking or floating panels, so these are our own code. Their positions are saved with the other settings.
- **Saved files:** settings, including the recent files and the position of the window, are in `%AppData%\trkpteditor\settings.json` on Windows and `~/Library/Application Support/trkpteditor/settings.json` on a Mac. Map tiles are cached in `%LocalAppData%\trkpteditor\tiles` and `~/Library/Caches/trkpteditor/tiles`. The cache can be deleted at any time, and has no size limit.
- **Menus:** native menus on both platforms. Gio doesn't provide them, so `menu_windows.go` and `menu_darwin.m` attach them to Gio's window, and both use the list in `menu.go`. On a Mac, they're in the system menu bar. On Windows, the menu bar stays light in dark mode, because Windows has no official way to change it.
- **Building:** run `compile.bat` on Windows or `compile.sh` on a Mac. Mac builds must be made on a Mac, because Gio needs cgo there.
- **Icons:** after changing an icon in the Android app, run `go run ./tools/convert_icons`.
- **Testing:** automated tests use generated databases with the version 3 schema, never a real one. Most important are the brush, the save checks, undo and GPX output.

## Milestones

1. **Foundation (done).** Confirm that the SQLite driver can read the R-tree and run the triggers, show the map, and convert the icons.
2. **Viewer (done).** Docked and floating panels, devices, days, time range, When was I here, visits, homepoints, details and GPX export. Never writes to the database.
3. **Eraser and saving (done).** Eraser, restore brush, undo and Save.
4. **Remaining editing (done).** Homepoint editing, select, drag, lasso, interpolate, straighten and isolate.
5. **One selection (done).** The same selection for every tool, described by the Details panel, and dragging several points.
6. **Choices and results (done).** Days, When was I here and devices choose what to view, and one list has the results. Back returns to earlier choices.
