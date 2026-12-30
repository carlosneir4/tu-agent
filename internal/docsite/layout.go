package docsite

import "fmt"

type cell struct{ row, column int }

// cell returns false when the step has no valid position.
func (s *step) cell() (cell, bool) {
	if s.Row == nil || s.Column == nil || *s.Row < 0 || !validColumn(*s.Column) {
		return cell{}, false
	}
	return cell{*s.Row, *s.Column}, true
}

func validColumn(column int) bool { return column == 0 || column == 1 }

// impossibleArrow says why a route cannot join two cells, or returns "".
func impossibleArrow(route string, from, to cell) string {
	switch {
	case from == to:
		return "an arrow must join two different places"
	case route == "down" && (from.column != to.column || to.row < from.row):
		return `"down" goes to a lower step in the same column`
	case route == "across" && (from.row != to.row || from.column != 0):
		return `"across" goes from column 0 to column 1 in the same row`
	case route == "elbow" && (from.column != 1 || to.column != 0 || from.row == to.row):
		return `"elbow" goes from column 1 to a different row in column 0`
	}
	return ""
}

// passesBehind says if an arrow that is possible is drawn over the cell c.
func passesBehind(route string, from, to, c cell) bool {
	switch route {
	case "down":
		return c.column == from.column && from.row < c.row && c.row < to.row
	case "left":
		return besideAnEnd(c, 0, from, to)
	case "right":
		return besideAnEnd(c, 1, from, to)
	case "elbow":
		return c.column == 1 && c.row != from.row &&
			min(from.row, to.row) <= c.row && c.row <= max(from.row, to.row)
	}
	return false
}

// besideAnEnd says if c is between an end of the arrow and the side of the
// diagram where the arrow runs.
func besideAnEnd(c cell, side int, from, to cell) bool {
	if c.column != side {
		return false
	}
	return from.column != side && from.row == c.row || to.column != side && to.row == c.row
}

func (l *problemList) checkCells(location string, steps []*step) {
	taken := map[cell]string{}
	for _, s := range steps {
		c, ok := s.cell()
		if !ok {
			continue
		}
		if other, used := taken[c]; used {
			l.add(place{location: location}.stepPlace(s.ID).location,
				"row %d, column %d is already used by step %q", c.row, c.column, other)
			continue
		}
		taken[c] = s.ID
	}
}

func (l *problemList) checkWay(at place, a arrow, from, to *step, steps []*step) {
	start, startOK := from.cell()
	end, endOK := to.cell()
	if !startOK || !endOK {
		return
	}
	name := fmt.Sprintf("the arrow %q from %q to %q", a.Route, a.From, a.To)
	if reason := impossibleArrow(a.Route, start, end); reason != "" {
		// Two steps in one cell are already a problem of their own.
		if from == to || start != end {
			l.add(at.location, "%s is not possible: %s", name, reason)
		}
		return
	}
	var behind []string
	for _, s := range steps {
		if c, ok := s.cell(); ok && passesBehind(a.Route, start, end, c) {
			behind = append(behind, fmt.Sprintf("%q", s.ID))
		}
	}
	if len(behind) > 0 {
		l.add(at.location, "%s passes behind %s", name, joinWords(behind))
	}
}
