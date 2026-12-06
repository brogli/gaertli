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
)

// Edge is one line on a row.
type Edge struct {
	Lane   uint8
	Kind   EdgeKind
	Colour int32 // the lane's own colour
}

// Row is one commit's lane data. The lanes at a row's bottom (Through and
// Out) are the lanes at the next row's top (Through and In).
type Row struct {
	Ends []Edge // the lines that end at or start from the commit: Ins, then Outs
	// Below is each lane's colour at the row's bottom, -1 for a free lane.
	// Rows share it while their lanes stay the same: never modify it.
	Below    []int32
	Colour   int32 // 0-based colour number, stable for Lane's lifetime, never reused
	Overflow int32 // lanes beyond laneCap collapsed into a "+k" marker at this row; 0 = none
	Lane     uint8 // the lane this row's own commit sits in
}

// Edges returns every line on the row: Ins, then Outs, then Throughs. A
// Through is a lane open at the row's bottom that the commit has no line to.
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

// laneCap is how many lanes a Layout draws before overflow.
const laneCap = 32

// openLane is one lane's state: whether it is open, the SHA it is waiting
// for next, its colour, and whether a commit sits on it already (not so for
// a lane a merge opened for its further parent).
type openLane struct {
	open    bool
	sha     string
	colour  int32
	hasDots bool
}

// Layout assigns lanes to a streamed commit sequence, ported from
// lazygit's getNextPipes (MIT; its notice is in
// tools/licensecheck/adapted/lazygit.LICENSE). Stateful, one per repo load,
// not for concurrent use.
type Layout struct {
	lanes    []openLane     // index = lane number
	overflow map[string]int // sha -> count of hidden waiters for it
	colours  int32          // next colour to assign
	below    []int32        // the last row's Below, handed on while the lanes stay the same

	// scratch, reused by every Next
	closing, armed []int
	ends           []Edge
	nextBelow      []int32
}

// NewLayout returns a Layout ready for the first commit of a load.
func NewLayout() *Layout {
	return &Layout{}
}

// Next consumes only l's own state from previous calls and c — never the
// whole history. Every open lane waiting for c's SHA ends in c (Kind In):
// c takes the first of them, and more than one is a fork. If no lane was
// waiting, c opens a new lane at the lowest free index, real if one
// remains under laneCap, otherwise a cosmetic-only slot folded into
// Row.Overflow at the row where its target is eventually reached. c's
// first parent re-arms c's own lane to wait for it next; each further
// parent (a merge) opens a fresh lane waiting for that parent, subject to
// the same cap; each is a line out of c (Kind Out). Every other open lane
// passes the row (Kind Through). A colour is assigned when its lane opens,
// and anew where a lane that holds commits reaches a local branch tip, so a
// branch's own commits stand apart from the branch it was started on; a
// colour is never reused. Lane indices are not compacted once assigned.
func (l *Layout) Next(c Commit) Row {
	if l.overflow == nil {
		l.overflow = map[string]int{}
	}

	l.closingLanes(c.SHA)
	row := Row{Overflow: int32(l.overflow[c.SHA])}
	delete(l.overflow, c.SHA)
	l.ends = l.ends[:0]
	for _, i := range l.closing {
		l.ends = append(l.ends, Edge{Lane: uint8(i), Kind: In, Colour: l.lanes[i].colour})
	}

	recolour := c.BranchTip && len(l.closing) > 0 && l.lanes[l.closing[0]].hasDots
	own, colour, ownReal := l.ownLane()
	if recolour {
		colour = l.newColour()
	}
	row.Lane, row.Colour = uint8(own), colour

	l.armParents(own, colour, ownReal, c.Parents)
	for _, i := range l.armed {
		l.ends = append(l.ends, Edge{Lane: uint8(i), Kind: Out, Colour: l.lanes[i].colour})
	}
	if len(l.ends) > 0 {
		row.Ends = slices.Clone(l.ends)
	}
	row.Below = l.belowLanes()
	return row
}

// belowLanes returns the lanes' colours as Row.Below, handing on the
// previous row's slice while they are unchanged.
func (l *Layout) belowLanes() []int32 {
	l.nextBelow = l.nextBelow[:0]
	for i := range l.lanes {
		l.nextBelow = append(l.nextBelow, l.laneColour(i))
	}
	if !slices.Equal(l.below, l.nextBelow) {
		l.below = slices.Clone(l.nextBelow)
	}
	return l.below
}

func (l *Layout) laneColour(i int) int32 {
	if !l.lanes[i].open {
		return -1
	}
	return l.lanes[i].colour
}

// closingLanes sets l.closing to every open lane index waiting for sha,
// ascending.
func (l *Layout) closingLanes(sha string) {
	l.closing = l.closing[:0]
	for i, ln := range l.lanes {
		if ln.open && ln.sha == sha {
			l.closing = append(l.closing, i)
		}
	}
}

// ownLane returns the lane index c's own dot sits in: the first closing
// lane (freeing the rest), or a freshly opened one — real if a slot
// remains under laneCap, cosmetic-only otherwise.
func (l *Layout) ownLane() (idx int, colour int32, ownReal bool) {
	if len(l.closing) > 0 {
		idx = l.closing[0]
		colour = l.lanes[idx].colour
		for _, i := range l.closing[1:] {
			l.free(i)
		}
		return idx, colour, true
	}
	if idx, ok := l.freeIndex(); ok {
		colour = l.newColour()
		l.lanes[idx] = openLane{open: true, colour: colour}
		return idx, colour, true
	}
	return laneCap - 1, l.newColour(), false
}

// armParents re-arms own for c's first parent (or frees own, a root), and
// opens a lane per further parent (a merge). A target with no room under
// laneCap becomes an overflow wait instead of a lane. Sets l.armed to the
// lanes armed, in parent order.
func (l *Layout) armParents(own int, colour int32, ownReal bool, parents []string) {
	l.armed = l.armed[:0]
	if len(parents) == 0 {
		if ownReal {
			l.free(own)
		}
		return
	}

	if ownReal {
		l.lanes[own] = openLane{open: true, sha: parents[0], colour: colour, hasDots: true}
		l.armed = append(l.armed, own)
	} else {
		l.overflow[parents[0]]++
	}

	for _, p := range parents[1:] {
		if idx, ok := l.freeIndex(); ok {
			l.lanes[idx] = openLane{open: true, sha: p, colour: l.newColour()}
			l.armed = append(l.armed, idx)
		} else {
			l.overflow[p]++
		}
	}
}

// freeIndex returns the lowest free lane index under laneCap, growing lanes
// by one free slot if every existing index is taken. ok is false once
// laneCap is reached.
func (l *Layout) freeIndex() (int, bool) {
	for i, ln := range l.lanes {
		if !ln.open {
			return i, true
		}
	}
	if len(l.lanes) < laneCap {
		l.lanes = append(l.lanes, openLane{})
		return len(l.lanes) - 1, true
	}
	return 0, false
}

func (l *Layout) free(i int) { l.lanes[i] = openLane{} }

func (l *Layout) newColour() int32 {
	c := l.colours
	l.colours++
	return c
}
