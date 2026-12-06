// Requirements: FR-LOG-02, FR-LOG-22, FR-LOG-32

package graph

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
)

func TestLinearHistoryDrawsOneLaneIntoAndOutOfEachDot(t *testing.T) {
	l := NewLayout()

	c := l.Next(Commit{SHA: "C", Parents: []string{"B"}})
	b := l.Next(Commit{SHA: "B", Parents: []string{"A"}})
	a := l.Next(Commit{SHA: "A"})

	want := [][]Edge{
		{{Lane: 0, Kind: Out}},
		{{Lane: 0, Kind: In}, {Lane: 0, Kind: Out}},
		{{Lane: 0, Kind: In}},
	}
	for i, row := range []Row{c, b, a} {
		if row.Lane != 0 || !slices.Equal(row.Edges(), want[i]) {
			t.Errorf("row %d = lane %d %+v, want lane 0 %+v", i, row.Lane, row.Edges(), want[i])
		}
	}
}

// feature's D and C sit on main's B, the tip of a local branch.
func TestLaneTakesANewColourAtALocalBranchTip(t *testing.T) {
	l := NewLayout()

	d := l.Next(Commit{SHA: "D", Parents: []string{"C"}, BranchTip: true})
	c := l.Next(Commit{SHA: "C", Parents: []string{"B"}})
	b := l.Next(Commit{SHA: "B", Parents: []string{"A"}, BranchTip: true})
	a := l.Next(Commit{SHA: "A"})

	if d.Colour != 0 || c.Colour != 0 || b.Colour != 1 || a.Colour != 1 {
		t.Errorf("colours D %d C %d B %d A %d, want 0 0 1 1", d.Colour, c.Colour, b.Colour, a.Colour)
	}
	want := []Edge{{Lane: 0, Kind: In, Colour: 0}, {Lane: 0, Kind: Out, Colour: 1}}
	if !slices.Equal(b.Edges(), want) {
		t.Errorf("B edges = %+v, want %+v", b.Edges(), want)
	}
}

// M merges feature's F, which feature still points at, into main's B.
func TestMergedBranchKeepsItsLinesColourAtItsTip(t *testing.T) {
	l := NewLayout()

	m := l.Next(Commit{SHA: "M", Parents: []string{"B", "F"}, BranchTip: true})
	l.Next(Commit{SHA: "B", Parents: []string{"A"}})
	f := l.Next(Commit{SHA: "F", Parents: []string{"A"}, BranchTip: true})

	if into := m.Edges()[1]; into.Lane != f.Lane || f.Colour != into.Colour {
		t.Errorf("F colour %d, want %d of the line from M into its lane %+v", f.Colour, into.Colour, into)
	}
}

// B and C, both off A, merge into M. Topo order (newest first) feeds M, B, C, A.
func TestMergeDrawsALineToEachParentsLane(t *testing.T) {
	l := NewLayout()

	m := l.Next(Commit{SHA: "M", Parents: []string{"B", "C"}})
	b := l.Next(Commit{SHA: "B", Parents: []string{"A"}})
	c := l.Next(Commit{SHA: "C", Parents: []string{"A"}})

	wantM := []Edge{{Lane: 0, Kind: Out, Colour: 0}, {Lane: 1, Kind: Out, Colour: 1}}
	if !slices.Equal(m.Edges(), wantM) {
		t.Errorf("M edges = %+v, want %+v", m.Edges(), wantM)
	}
	if b.Lane != 0 || c.Lane != 1 || c.Colour != 1 {
		t.Errorf("B lane %d, C lane %d colour %d; want B on 0, C on 1 in colour 1", b.Lane, c.Lane, c.Colour)
	}
	if !slices.Contains(b.Edges(), Edge{Lane: 1, Kind: Through, Colour: 1}) {
		t.Errorf("B edges = %+v, want C's lane 1 passing through", b.Edges())
	}
}

// The same history: A is where B's and C's lanes meet.
func TestForkDrawsEachBranchIntoTheSharedCommit(t *testing.T) {
	l := NewLayout()
	l.Next(Commit{SHA: "M", Parents: []string{"B", "C"}})
	l.Next(Commit{SHA: "B", Parents: []string{"A"}})
	l.Next(Commit{SHA: "C", Parents: []string{"A"}})

	a := l.Next(Commit{SHA: "A"})

	want := []Edge{{Lane: 0, Kind: In, Colour: 0}, {Lane: 1, Kind: In, Colour: 1}}
	if a.Lane != 0 || !slices.Equal(a.Edges(), want) {
		t.Errorf("A = lane %d %+v, want lane 0 %+v", a.Lane, a.Edges(), want)
	}
}

func TestOctopusMergeDrawsALineToEveryParent(t *testing.T) {
	l := NewLayout()

	o := l.Next(Commit{SHA: "O", Parents: []string{"P1", "P2", "P3"}})

	want := []Edge{{Lane: 0, Kind: Out, Colour: 0}, {Lane: 1, Kind: Out, Colour: 1}, {Lane: 2, Kind: Out, Colour: 2}}
	if !slices.Equal(o.Edges(), want) {
		t.Errorf("O edges = %+v, want %+v", o.Edges(), want)
	}
}

// On a random history wider than laneCap, the lanes leaving a row at its
// bottom (through, out) are exactly the lanes entering the next row at its
// top (through, in, down), each in the same colour. Every arrow belongs to
// a cut line, and a commit that cut lines head for has exactly one up
// arrow, on a lane free at its row's top.
func TestLinesMeetAtRowBoundaries(t *testing.T) {
	l := NewLayout()
	var above map[uint8]int32
	cuts := map[int32]bool{}
	cutToward := map[string]bool{}
	downs := 0
	for i, c := range randomHistory(1000, 100, strconv.Itoa) {
		row := l.Next(c)
		ups := 0
		for _, e := range row.Ends {
			if e.Kind == Up {
				ups++
			}
		}
		if want := cutToward[c.SHA]; ups != map[bool]int{true: 1}[want] {
			t.Fatalf("row %d (%s) has %d up arrows; cut lines head for it: %v", i, c.SHA, ups, want)
		}
		delete(cutToward, c.SHA)
		for _, cut := range l.Cuts() {
			cuts[cut.Colour] = true
			cutToward[cut.Parent] = true
		}
		top, bottom := rowEnds(row)
		if i > 0 && !maps.Equal(above, top) {
			t.Fatalf("row %d (%s) top lanes %v, want the row above's bottom lanes %v", i, c.SHA, top, above)
		}
		for _, e := range row.Ends {
			if e.Kind == Up {
				if _, taken := above[e.Lane]; taken {
					t.Fatalf("row %d (%s) up arrow on lane %d, which a line above still holds", i, c.SHA, e.Lane)
				}
			}
			if (e.Kind == Up || e.Kind == Down) && !cuts[e.Colour] {
				t.Fatalf("row %d (%s) arrow %+v belongs to no cut line", i, c.SHA, e)
			}
			if e.Kind == Down {
				downs++
			}
		}
		above = bottom
	}
	if len(above) != 0 {
		t.Errorf("lanes left open below the last row: %v", above)
	}
	if downs == 0 {
		t.Error("no line was cut")
	}
}

// X's line to P passes 200 commits of one other chain: two lanes, no arrow.
func TestNarrowHistoryDrawsNoArrowsHoweverLongItsLines(t *testing.T) {
	l := NewLayout()
	commits := []Commit{{SHA: "X", Parents: []string{"P"}}}
	for i := range 200 {
		commits = append(commits, Commit{SHA: "a" + strconv.Itoa(i), Parents: []string{"a" + strconv.Itoa(i+1)}})
	}
	commits = append(commits, Commit{SHA: "P"})
	for _, c := range commits {
		row := l.Next(c)
		if slices.ContainsFunc(row.Ends, func(e Edge) bool { return e.Kind == Up || e.Kind == Down }) {
			t.Fatalf("%s has an arrow: %+v", c.SHA, row.Ends)
		}
	}
}

// Tips b0, b1, … each start a line to R. Once their lines would leave fewer
// than spareLanes lanes free, the longest-running line ends in a down arrow;
// the lines cut toward R enter it through one shared up arrow.
func TestLongestRunningLineIsCutWhenLanesRunOut(t *testing.T) {
	l := NewLayout()
	limit := laneCap - spareLanes
	var first, second Row
	for i := range limit + 2 {
		row := l.Next(Commit{SHA: "b" + strconv.Itoa(i), Parents: []string{"R"}})
		switch i {
		case 0:
			first = row
		case 1:
			second = row
		}
		hasDown := slices.ContainsFunc(row.Ends, func(e Edge) bool { return e.Kind == Down })
		if i < limit && hasDown {
			t.Fatalf("b%d: a line cut with lanes still free: %+v", i, row.Ends)
		}
		if i == limit {
			down := Edge{Lane: first.Lane, Kind: Down, Colour: first.Colour}
			if !slices.Contains(row.Ends, down) || !slices.Equal(l.Cuts(), []Cut{{Colour: first.Colour, ChildRow: 0, Parent: "R"}}) {
				t.Errorf("b%d: edges %+v, cuts %+v; want b0's line cut by %+v", i, row.Ends, l.Cuts(), down)
			}
		}
	}

	root := l.Next(Commit{SHA: "R"})
	var ups []Edge
	for _, e := range root.Ends {
		if e.Kind == Up {
			ups = append(ups, e)
		}
	}
	if len(ups) != 1 || ups[0].Colour != second.Colour || root.Overflow != 0 {
		t.Errorf("R up arrows %+v, Overflow %d; want one shared up arrow in b1's colour %d, the nearer cut line's, and no +k",
			ups, root.Overflow, second.Colour)
	}
}

// cutFirstLine streams tips b0 … b30, each with a line to its own parent
// p0 … p30, until the layout cuts b0's line to p0.
func cutFirstLine(t *testing.T, l *Layout) {
	t.Helper()
	for i := range laneCap - spareLanes + 1 {
		l.Next(Commit{SHA: "b" + strconv.Itoa(i), Parents: []string{"p" + strconv.Itoa(i)}})
	}
	if len(l.Cuts()) != 1 || l.Cuts()[0].Parent != "p0" {
		t.Fatalf("cuts = %+v, want b0's line to p0", l.Cuts())
	}
}

// upArrow returns row's up arrow.
func upArrow(t *testing.T, row Row) Edge {
	t.Helper()
	i := slices.IndexFunc(row.Ends, func(e Edge) bool { return e.Kind == Up })
	if i < 0 {
		t.Fatalf("edges %+v, want an up arrow", row.Ends)
	}
	return row.Ends[i]
}

// p0, which only b0's cut line heads for, opens its own lane: the up arrow
// takes another free lane, leaving the dot's clear.
func TestUpArrowKeepsOutOfTheCommitsOwnLaneWhileAnotherIsFree(t *testing.T) {
	l := NewLayout()
	cutFirstLine(t, l)

	p0 := l.Next(Commit{SHA: "p0", Parents: []string{"q"}})

	if up := upArrow(t, p0); up.Lane == p0.Lane {
		t.Errorf("up arrow %+v in p0's own lane %d, want another free lane", up, p0.Lane)
	}
}

// p0 gets b0's cut line and x's whole line, and merges r: the up arrow
// takes no lane the merge's line to r starts in.
func TestUpArrowKeepsOutOfALaneAMergeLineStartsIn(t *testing.T) {
	l := NewLayout()
	cutFirstLine(t, l)
	l.Next(Commit{SHA: "x", Parents: []string{"p0"}})

	p0 := l.Next(Commit{SHA: "p0", Parents: []string{"q", "r"}})

	up := upArrow(t, p0)
	if slices.ContainsFunc(p0.Ends, func(e Edge) bool { return e.Kind == Out && e.Lane == up.Lane }) {
		t.Errorf("up arrow %+v shares its lane with a line out of p0: %+v", up, p0.Ends)
	}
}

func TestFreedLaneIsReusedBelowTheFork(t *testing.T) {
	l := NewLayout()
	l.Next(Commit{SHA: "X", Parents: []string{"R"}})
	l.Next(Commit{SHA: "Y", Parents: []string{"R"}})
	r := l.Next(Commit{SHA: "R", Parents: []string{"Q"}})
	z := l.Next(Commit{SHA: "Z", Parents: []string{"Q"}})

	if !slices.Contains(r.Edges(), Edge{Lane: 1, Kind: In, Colour: 1}) {
		t.Fatalf("R edges = %+v, want Y's lane 1 ending in R", r.Edges())
	}
	if z.Lane != 1 || slices.ContainsFunc(z.Edges(), func(e Edge) bool { return e.Kind == In }) {
		t.Errorf("Z = lane %d %+v, want the freed lane 1 with no line from above", z.Lane, z.Edges())
	}
}

// O merges 40 parents, more lines than lanes: the lines past the cap are
// hidden and counted as "+k" on O's row only, and each enters its parent
// by an up arrow.
func TestOctopusPastTheCapCountsItsHiddenLinesOnItsOwnRow(t *testing.T) {
	l := NewLayout()
	const parents = 40
	var ps []string
	for i := range parents {
		ps = append(ps, "p"+strconv.Itoa(i))
	}

	o := l.Next(Commit{SHA: "O", Parents: ps})
	next := l.Next(Commit{SHA: ps[0]})
	last := l.Next(Commit{SHA: ps[parents-1]})

	if o.Overflow != parents-laneCap || next.Overflow != 0 {
		t.Errorf("Overflow O %d, next row %d; want %d, 0", o.Overflow, next.Overflow, parents-laneCap)
	}
	if !slices.ContainsFunc(last.Ends, func(e Edge) bool { return e.Kind == Up }) || last.Overflow != 0 {
		t.Errorf("last parent's edges = %+v, Overflow %d; want an up arrow from O's hidden line, no +k", last.Ends, last.Overflow)
	}
}

// randomHistory returns n commits named by sha, newest first, each with 0
// to 3 parents, or 8 (an octopus), among the reach commits before it:
// branch tips, local branch tips, forks, merges and roots in one
// topologically ordered stream.
func randomHistory(n, reach int, sha func(int) string) []Commit {
	rng := rand.New(rand.NewPCG(1, 2))
	commits := make([]Commit, n) // oldest first
	for i := range commits {
		c := Commit{SHA: sha(i), BranchTip: rng.IntN(20) == 0}
		for range []int{0, 1, 1, 1, 1, 1, 2, 3, 8}[rng.IntN(9)] {
			if i == 0 {
				break
			}
			p := sha(i - 1 - rng.IntN(min(i, reach)))
			if !slices.Contains(c.Parents, p) {
				c.Parents = append(c.Parents, p)
			}
		}
		commits[i] = c
	}
	slices.Reverse(commits)
	return commits
}

// rowEnds maps the lanes a row's lines cross its top and bottom edges on
// to their colours. An up arrow starts inside its row.
func rowEnds(row Row) (top, bottom map[uint8]int32) {
	top, bottom = map[uint8]int32{}, map[uint8]int32{}
	for _, e := range row.Edges() {
		if e.Kind == In || e.Kind == Through || e.Kind == Down {
			top[e.Lane] = e.Colour
		}
		if e.Kind == Out || e.Kind == Through {
			bottom[e.Lane] = e.Colour
		}
	}
	return top, bottom
}
