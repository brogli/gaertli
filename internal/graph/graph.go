// Package graph assigns lanes to a streamed commit sequence for the commit
// graph. Standard library only.
package graph

import "slices"

// Commit is the minimal input one layout step needs.
type Commit struct {
	SHA       string
	Parents   []string // full SHAs, first parent first
	BranchTip bool     // a local branch points at it
}

// EdgeKind is the shape of one line inside a row. Lanes keep their index,
// so only a line that ends at or starts from the row's commit changes lane.
type EdgeKind uint8

const (
	Through EdgeKind = iota // the lane passes the row, top to bottom
	In                      // from the lane at the row's top into the commit: from a child
	Out                     // from the commit to the lane at the row's bottom: to a parent
	Down                    // from the lane at the row's top into an arrow: a line cut short
	Up                      // from an arrow in the lane into the commit: the cut lines' ends
)

// Edge is one line on a row.
type Edge struct {
	Lane   uint8
	Kind   EdgeKind
	Colour int32 // the lane's own colour
}

// Row is one commit's lane data. The lanes at a row's bottom (Through and
// Out) are the lanes at the next row's top (Through, In and Down).
type Row struct {
	Ends []Edge // the lines that end at or start from the commit or an arrow: Ins, Ups, Outs, then Downs
	// Below is each lane's colour at the row's bottom, -1 for a free lane.
	// Rows share it while their lanes stay the same: never modify it.
	Below    []int32
	Colour   int32 // 0-based colour number, stable for Lane's lifetime, never reused
	Overflow int32 // lines hidden at this row, beyond laneCap; 0 = none
	Lane     uint8 // the lane this row's own commit sits in
}

// Edges returns every line on the row: Ends, then Throughs. A Through is a
// lane open at the row's bottom that the commit has no line to.
func (r Row) Edges() []Edge {
	edges := slices.Grow(slices.Clone(r.Ends), len(r.Below))
	for i, colour := range r.Below {
		out := slices.ContainsFunc(r.Ends, func(e Edge) bool { return e.Kind == Out && int(e.Lane) == i })
		if colour >= 0 && !out {
			edges = append(edges, Edge{Lane: uint8(i), Kind: Through, Colour: colour})
		}
	}
	return edges
}

// laneCap is how many lanes a Layout draws; a line that finds none free is
// hidden, counted in Row.Overflow, and cut at once.
const laneCap = 32

// spareLanes is how many lanes a Layout keeps free below each row for the
// next row's new lines, by cutting the longest-running lines: each ends in
// a Down arrow and enters its parent by an Up arrow.
const spareLanes = 2

// Cut is a line cut short. Its Down arrow shares its Colour, which no other
// cut line has; ChildRow is the row of the commit it leaves, Parent the
// commit it heads for.
type Cut struct {
	Colour   int32
	ChildRow int
	Parent   string
}

// openLane is one lane's state: whether it is open, the line in it (the
// parent it waits for and the row of the child it leaves), its
// colour, and whether a commit sits on it already (not so for a lane a
// merge opened for its further parent).
type openLane struct {
	open    bool
	sha     string
	start   int
	colour  int32
	hasDots bool
}

// Layout assigns lanes to a streamed commit sequence, ported from
// lazygit's getNextPipes (MIT; its notice is in
// tools/licensecheck/adapted/lazygit.LICENSE). Stateful, one per repo load,
// not for concurrent use.
type Layout struct {
	lanes   []openLane          // index = lane number; from laneCap on, hidden
	cutFor  map[string]openLane // parent -> the line cut on its way to it that left the nearest child
	colours int32               // next colour to assign
	rows    int                 // rows laid out so far
	below   []int32             // the last row's Below, handed on while the lanes stay the same

	// scratch, reused by every Next
	closing, armed []int
	ends           []Edge
	cuts           []Cut
	nextBelow      []int32
}

// NewLayout returns a Layout ready for the first commit of a load.
func NewLayout() *Layout {
	return &Layout{cutFor: map[string]openLane{}}
}

// Cuts returns the lines the last Next cut, valid until the next call.
func (l *Layout) Cuts() []Cut { return l.cuts }

// Next consumes only l's own state from previous calls and c — never the
// whole history. Every open lane waiting for c's SHA ends in c (Kind In):
// c takes the first of them, and more than one is a fork. If no lane was
// waiting, c opens a new lane at the lowest free index. The lines cut on
// their way to c enter it by one arrow (Kind Up) in the colour of the one
// from the nearest child, in a lane free at the row's top, preferring one
// that is neither c's own nor starts a line out of c. c's first parent re-arms c's own lane to
// wait for it next; each further parent (a merge) opens a fresh lane
// waiting for that parent; each is a line out of c (Kind Out). Every other
// open lane passes the row (Kind Through). A line that found no lane under
// laneCap is hidden: counted in Row.Overflow and cut at once, a commit in
// one drawn in the last lane. While fewer than spareLanes lanes would stay
// free below the row, the line that has run longest is cut (Kind Down) and
// its lane freed. A colour is assigned when its lane opens, and anew where
// a lane that holds commits reaches a local branch tip, so a branch's own
// commits stand apart from the branch it was started on; a colour is never
// reused. Lane indices are not compacted once assigned.
func (l *Layout) Next(c Commit) Row {
	top := l.below
	l.ends = l.ends[:0]

	l.closing = l.closingLanes(l.closing[:0], c.SHA)
	for _, i := range l.closing {
		l.ends = l.drawn(l.ends, i, In, l.lanes[i].colour)
	}

	recolour := c.BranchTip && len(l.closing) > 0 && l.lanes[l.closing[0]].hasDots
	own, colour := l.ownLane(l.closing)
	if recolour {
		colour = l.newColour()
	}
	row := Row{Lane: uint8(min(own, laneCap-1)), Colour: colour}
	hidden := 0

	l.armed = l.armParents(l.armed[:0], own, colour, c)
	l.enterCutLines(top, own, c.SHA)
	for _, i := range l.armed {
		l.ends = l.drawn(l.ends, i, Out, l.lanes[i].colour)
		if i >= laneCap {
			hidden++
		}
	}
	l.cutLines()

	row.Overflow = int32(hidden)
	if len(l.ends) > 0 {
		row.Ends = slices.Clone(l.ends)
	}
	row.Below = l.belowLanes()
	l.rows++
	return row
}

// drawn appends an edge of kind in lane i to ends, unless lane i is hidden.
func (l *Layout) drawn(ends []Edge, i int, kind EdgeKind, colour int32) []Edge {
	if i >= laneCap {
		return ends
	}
	return append(ends, Edge{Lane: uint8(i), Kind: kind, Colour: colour})
}

// cutLines cuts every hidden line, and the longest-running drawn lines
// while fewer than spareLanes lanes are free; a line started on this row is
// never cut. A cut drawn line ends in a Down arrow. Every cut lane is free
// below the row.
func (l *Layout) cutLines() {
	l.cuts = l.cuts[:0]
	free := laneCap
	for i, ln := range l.lanes {
		switch {
		case !ln.open:
		case i >= laneCap:
			l.cut(i)
		default:
			free--
		}
	}
	for ; free < spareLanes; free++ {
		longest := -1
		for i, ln := range l.lanes[:min(laneCap, len(l.lanes))] {
			if ln.open && ln.start < l.rows && (longest < 0 || ln.start < l.lanes[longest].start) {
				longest = i
			}
		}
		if longest < 0 {
			return
		}
		l.ends = append(l.ends, Edge{Lane: uint8(longest), Kind: Down, Colour: l.lanes[longest].colour})
		l.cut(longest)
	}
}

// cut records lane i's line as cut and frees the lane.
func (l *Layout) cut(i int) {
	ln := l.lanes[i]
	l.cuts = append(l.cuts, Cut{Colour: ln.colour, ChildRow: ln.start, Parent: ln.sha})
	if prev, ok := l.cutFor[ln.sha]; !ok || prev.start < ln.start {
		l.cutFor[ln.sha] = ln
	}
	l.free(i)
}

// enterCutLines draws one Up arrow for the lines cut on their way to sha,
// in a lane free at the row's top, so it crosses no line from above: the
// one nearest own that starts no line out of the commit; else own's, free
// at the top when only cut lines head for the commit; else one a line out
// starts in. With spareLanes kept free below every row, only a row above
// that started more lines than it had free lanes leaves none free; then the
// arrow takes own's lane.
func (l *Layout) enterCutLines(top []int32, own int, sha string) {
	nearestCut, ok := l.cutFor[sha]
	if !ok {
		return
	}
	delete(l.cutFor, sha)
	own = min(own, laneCap-1)
	freeAtTop := func(i int) bool { return i >= 0 && i < laneCap && (i >= len(top) || top[i] < 0) }
	lane, found := nearest(own, func(i int) bool {
		return i != own && freeAtTop(i) && !slices.Contains(l.armed, i)
	})
	if !found && !freeAtTop(own) {
		lane, found = nearest(own, freeAtTop)
	}
	if !found {
		lane = own
	}
	l.ends = append(l.ends, Edge{Lane: uint8(lane), Kind: Up, Colour: nearestCut.colour})
}

// nearest returns the lane closest to own, lower first, that free accepts.
func nearest(own int, free func(int) bool) (int, bool) {
	for d := range laneCap {
		for _, i := range []int{own - d, own + d} {
			if free(i) {
				return i, true
			}
		}
	}
	return 0, false
}

// belowLanes returns the drawn lanes' colours as Row.Below, up to the last
// open one, handing on the previous row's slice while they are unchanged.
func (l *Layout) belowLanes() []int32 {
	l.nextBelow = l.nextBelow[:0]
	for _, ln := range l.lanes[:min(laneCap, len(l.lanes))] {
		colour := int32(-1)
		if ln.open {
			colour = ln.colour
		}
		l.nextBelow = append(l.nextBelow, colour)
	}
	for len(l.nextBelow) > 0 && l.nextBelow[len(l.nextBelow)-1] < 0 {
		l.nextBelow = l.nextBelow[:len(l.nextBelow)-1]
	}
	if !slices.Equal(l.below, l.nextBelow) {
		l.below = slices.Clone(l.nextBelow)
	}
	return l.below
}

// closingLanes appends to dst, ascending, every open lane index waiting
// for sha.
func (l *Layout) closingLanes(dst []int, sha string) []int {
	for i, ln := range l.lanes {
		if ln.open && ln.sha == sha {
			dst = append(dst, i)
		}
	}
	return dst
}

// ownLane returns the lane index c's own dot sits in: the first closing
// lane (freeing the rest), or a freshly opened one.
func (l *Layout) ownLane(closing []int) (idx int, colour int32) {
	if len(closing) > 0 {
		idx = closing[0]
		for _, i := range closing[1:] {
			l.free(i)
		}
		return idx, l.lanes[idx].colour
	}
	idx = l.freeIndex()
	colour = l.newColour()
	l.lanes[idx] = openLane{open: true, colour: colour}
	return idx, colour
}

// armParents re-arms own for c's first parent (or frees own, a root), and
// opens a lane per further parent (a merge). Appends the lanes armed to
// dst, in parent order.
func (l *Layout) armParents(dst []int, own int, colour int32, c Commit) []int {
	if len(c.Parents) == 0 {
		l.free(own)
		return dst
	}
	l.lanes[own] = openLane{open: true, sha: c.Parents[0], start: l.rows, colour: colour, hasDots: true}
	dst = append(dst, own)
	for _, p := range c.Parents[1:] {
		idx := l.freeIndex()
		l.lanes[idx] = openLane{open: true, sha: p, start: l.rows, colour: l.newColour()}
		dst = append(dst, idx)
	}
	return dst
}

// freeIndex returns the lowest free lane index, growing lanes by one free
// slot if every existing index is taken.
func (l *Layout) freeIndex() int {
	for i, ln := range l.lanes {
		if !ln.open {
			return i
		}
	}
	l.lanes = append(l.lanes, openLane{})
	return len(l.lanes) - 1
}

func (l *Layout) free(i int) { l.lanes[i] = openLane{} }

func (l *Layout) newColour() int32 {
	c := l.colours
	l.colours++
	return c
}
