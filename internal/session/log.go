package session

import (
	"encoding/hex"
	"slices"
	"unique"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/graph"
)

// chunkRows is how many rows one chunk of a log holds. Rows grow by whole
// chunks, so a long log is never copied into a larger array as it streams
// in.
const chunkRows = 8192

// logState is one streamed log: its rows so far, whether the stream has
// finished and how, and the generation stamping the current stream. Its
// owner's mutex guards it.
type logState struct {
	chunks [][]logRow // every chunk but the last holds chunkRows rows
	cuts   cutTable
	flat   bool // rows have no graph: an author-filtered view
	done   bool
	err    *core.Error
	gen    int
}

// restart drops the rows and bumps the generation, so a superseded
// stream's late add and finish calls are dropped.
func (s *logState) restart() (gen int) {
	*s = logState{gen: s.gen + 1}
	return s.gen
}

func (s *logState) add(gen int, commit core.LogCommit, g graph.Row, cuts []graph.Cut) {
	if gen != s.gen {
		return
	}
	row := newLogRow(commit, g)
	if up := slices.IndexFunc(g.Ends, func(e graph.Edge) bool { return e.Kind == graph.Up }); up >= 0 {
		s.cuts.arrive(row.sha, g.Ends[up].Colour)
	}
	for _, cut := range cuts {
		s.cuts.add(cut)
	}
	switch n := len(s.chunks); {
	case n == 0:
		s.chunks = [][]logRow{nil} // grows like a slice: a short log stays small
	case len(s.chunks[n-1]) == chunkRows:
		s.chunks = append(s.chunks, make([]logRow, 0, chunkRows))
	}
	last := &s.chunks[len(s.chunks)-1]
	*last = append(*last, row)
}

func (s *logState) len() int {
	n := len(s.chunks)
	if n == 0 {
		return 0
	}
	return (n-1)*chunkRows + len(s.chunks[n-1])
}

func (s *logState) row(i int) *logRow { return &s.chunks[i/chunkRows][i%chunkRows] }

// finish marks the stream done, reporting false if gen is stale.
func (s *logState) finish(gen int, err *core.Error) bool {
	if gen != s.gen {
		return false
	}
	s.done, s.err = true, err
	return true
}

// view is the stream's state with rows [from, to), clamped to
// [0, s.len()).
func (s *logState) view(from, to int) LogView {
	loaded := s.len()
	from = min(max(from, 0), loaded)
	to = min(max(to, from), loaded)
	rows := make([]core.LogCommit, 0, to-from)
	for i := from; i < to; i++ {
		rows = append(rows, s.row(i).commit(s.flat, s.arrowEnd))
	}
	return LogView{Rows: rows, Loaded: loaded, Done: s.done, Generation: s.gen, Err: s.err}
}

// indicesOf returns, in row order, the indices of every row whose SHA is in
// shas, and the stream's current generation; no row is copied. An empty
// shas skips the scan.
func (s *logState) indicesOf(shas map[core.SHA]bool) (indices []int, generation int) {
	keys := make(map[binarySHA]bool, len(shas))
	for sha := range shas {
		if key, ok := shaBytes(sha); ok {
			keys[key] = true
		}
	}
	if len(keys) > 0 {
		for i := range s.len() {
			if keys[s.row(i).sha] {
				indices = append(indices, i)
			}
		}
	}
	return indices, s.gen
}

// logRow is one commit as a log keeps it: a LogCommit in a fraction of
// the memory, expanded to one only for the rows a caller reads. It keeps no
// substring of git's output, which would keep the whole record alive.
type logRow struct {
	sha      binarySHA
	shortLen uint8 // ShortSHA's length in hex digits
	authorAt int64
	author   unique.Handle[string] // one copy per distinct author
	subject  string
	graph    graph.Row
	labels   *rowLabels // nil for the many rows without any
}

type rowLabels struct {
	refs         []core.RefLabel
	checkedOutIn []string
}

// newLogRow keeps commit, whose SHA must be a valid commit hash, with g as
// its graph row. It keeps commit's strings as they are: none may be a slice
// of a larger string.
func newLogRow(commit core.LogCommit, g graph.Row) logRow {
	row := logRow{
		shortLen: uint8(min(len(commit.ShortSHA), len(commit.SHA))),
		authorAt: commit.AuthorAt,
		author:   unique.Make(commit.Author),
		subject:  commit.Subject,
		graph:    g,
	}
	row.sha = mustSHABytes(string(commit.SHA))
	if len(commit.Refs) > 0 || len(commit.CheckedOutIn) > 0 {
		row.labels = &rowLabels{refs: commit.Refs, checkedOutIn: commit.CheckedOutIn}
	}
	return row
}

// commit expands r, its arrows named by arrowEnd; a flat view's rows get
// no graph.
func (r *logRow) commit(flat bool, arrowEnd func(graph.Edge) (core.SHA, int)) core.LogCommit {
	sha := string(r.sha.hex())
	c := core.LogCommit{
		SHA:      core.SHA(sha),
		ShortSHA: sha[:r.shortLen],
		Author:   r.author.Value(),
		AuthorAt: r.authorAt,
		Subject:  r.subject,
	}
	if !flat {
		c.Graph = graphRow(r.graph, arrowEnd)
	}
	if r.labels != nil {
		c.Refs, c.CheckedOutIn = r.labels.refs, r.labels.checkedOutIn
	}
	return c
}

var edgeKinds = [...]core.EdgeKind{
	graph.Through: core.ThroughEdge, graph.In: core.InEdge, graph.Out: core.OutEdge,
	graph.Down: core.DownEdge, graph.Up: core.UpEdge,
}

// graphRow converts graph's leaf type to core's JSON DTO, each arrow
// naming the commit at its line's other end; the leaf package never
// imports core.
func graphRow(row graph.Row, arrowEnd func(graph.Edge) (core.SHA, int)) core.GraphRow {
	edges := row.Edges()
	out := make([]core.GraphEdge, len(edges))
	for i, e := range edges {
		out[i] = core.GraphEdge{Lane: int(e.Lane), Kind: edgeKinds[e.Kind], Colour: int(e.Colour)}
		if e.Kind == graph.Down || e.Kind == graph.Up {
			out[i].Target, out[i].Lines = arrowEnd(e)
		}
	}
	return core.GraphRow{Lane: int(row.Lane), Colour: int(row.Colour), Edges: out, Overflow: int(row.Overflow)}
}

// arrowEnd is the commit at the other end of arrow e: a Down arrow's
// parent, or for an Up arrow the nearest child its cut lines leave and how
// many they are.
func (s *logState) arrowEnd(e graph.Edge) (target core.SHA, lines int) {
	line := s.cuts.lines[e.Colour]
	if e.Kind == graph.Down {
		return s.cuts.parents[line.parent].hex(), 0
	}
	return s.row(int(line.childRow)).sha.hex(), int(line.count)
}

// cutTable is a log's cut lines, kept compact: a commit many of them head
// for is stored once.
type cutTable struct {
	lines   map[int32]cutLine         // a cut line's colour -> its ends
	parents []binarySHA               // the commits cut lines head for
	pending map[binarySHA]pendingCuts // those not streamed in yet
}

// cutLine is a cut line's parent (an index into parents) and child row,
// and for the line whose colour its parent's up arrow takes, how many cut
// lines that arrow stands for.
type cutLine struct{ parent, childRow, count int32 }

// pendingCuts is a parent's index into parents and how many cut lines head
// for it so far.
type pendingCuts struct{ parent, count int32 }

func (t *cutTable) add(cut graph.Cut) {
	if t.lines == nil {
		t.lines, t.pending = map[int32]cutLine{}, map[binarySHA]pendingCuts{}
	}
	sha := mustSHABytes(cut.Parent)
	p, ok := t.pending[sha]
	if !ok {
		p.parent = int32(len(t.parents))
		t.parents = append(t.parents, sha)
	}
	p.count++
	t.pending[sha] = p
	t.lines[cut.Colour] = cutLine{parent: p.parent, childRow: int32(cut.ChildRow)}
}

// arrive records that sha, which cut lines head for, has streamed in, its
// up arrow in colour upColour.
func (t *cutTable) arrive(sha binarySHA, upColour int32) {
	line := t.lines[upColour]
	line.count = t.pending[sha].count
	t.lines[upColour] = line
	delete(t.pending, sha)
}

// binarySHA is a commit hash in binary: a SHA-1 fills the first 20 bytes.
type binarySHA struct {
	bytes [32]byte
	len   uint8 // 20 or 32
}

// hex is b as a hex SHA.
func (b binarySHA) hex() core.SHA { return core.SHA(hex.EncodeToString(b.bytes[:b.len])) }

// mustSHABytes is shaBytes for a hash git gave: a malformed one is a bug.
func mustSHABytes(sha string) binarySHA {
	key, ok := shaBytes(core.SHA(sha))
	if !ok {
		panic("session: malformed commit hash " + sha)
	}
	return key
}

// shaBytes is sha in binary, as logRow keeps it; ok is false for a
// malformed sha.
func shaBytes(sha core.SHA) (key binarySHA, ok bool) {
	if sha.Validate() != nil {
		return key, false
	}
	n, _ := hex.Decode(key.bytes[:], []byte(sha))
	key.len = uint8(n)
	return key, true
}
