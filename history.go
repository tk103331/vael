package main

// Reading history: the places the editor has been, so that a jump to a
// definition, a search result or another file can be taken back, as See and
// an IDE's Go Back do.

// location is one place in the editor: a file and a caret, kept as a line
// and a column so that edits do not move it far.
type location struct {
	path      string
	line, col int
}

// historyLimit is how many places back and forward are kept.
const historyLimit = 50

// Record the departure only after resolving the destination. Repeated
// jumps to the same caret should not consume the forward history.
func (a *app) rememberNavigation(from location, path string) {
	if from.path == "" || from.path == path && from == a.currentLocation() {
		return
	}
	a.navBack = append(a.navBack, from)
	if len(a.navBack) > historyLimit {
		a.navBack = a.navBack[len(a.navBack)-historyLimit:]
	}
	a.navForward = nil
}

// currentLocation is where the editor is, or empty when no file is open.
func (a *app) currentLocation() location {
	tab := a.active()
	if tab == nil {
		return location{}
	}
	loc := location{path: tab.path}
	if tab.state != nil {
		at := tab.state.CursorPos()
		loc.line, loc.col = at.Line, at.Col
	}
	return loc
}

// goBack returns to the place before this one, as a browser's back goes.
func (a *app) goBack() {
	a.travelHistory(&a.navBack, &a.navForward, "没有可以后退的位置。")
}

// goForward returns to the place left by a step back.
func (a *app) goForward() {
	a.travelHistory(&a.navForward, &a.navBack, "没有可以前进的位置。")
}

// travelHistory moves one place from one stack to the other, opening the
// file and putting the caret back where it was.
func (a *app) travelHistory(from, to *[]location, empty string) {
	if len(*from) == 0 {
		a.message, a.messageKind = empty, "info"
		return
	}
	current := a.currentLocation()
	loc := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	if current.path != "" {
		*to = append(*to, current)
		if len(*to) > historyLimit {
			*to = (*to)[len(*to)-historyLimit:]
		}
	}
	a.navGoing = true
	a.openFileLine(loc.path, loc.line+1, loc.col+1)
	a.navGoing = false
}

// clearHistory forgets where the editor has been, as opening another
// project does.
func (a *app) clearHistory() {
	a.navBack, a.navForward, a.navGoing = nil, nil, false
}
