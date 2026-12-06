package session

import (
	"encoding/hex"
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
	flat   bool       // rows have no graph: an author-filtered view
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

func (s *logState) add(gen int, commit core.LogCommit, g graph.Row) {
	if gen != s.gen {
		return
	}
	switch n := len(s.chunks); {
	case n == 0:
		s.chunks = [][]logRow{nil} // grows like a slice: a short log stays small
	case len(s.chunks[n-1]) == chunkRows:
		s.chunks = append(s.chunks, make([]logRow, 0, chunkRows))
	}
	last := &s.chunks[len(s.chunks)-1]
	*last = append(*last, newLogRow(commit, g))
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
		rows = append(rows, s.row(i).commit(s.flat))
	}
	return LogView{Rows: rows, Loaded: loaded, Done: s.done, Generation: s.gen, Err: s.err}
}

// indexOf returns sha's row index.
func (s *logState) indexOf(sha core.SHA) (index int, found bool) {
	key, ok := shaBytes(sha)
	if !ok {
		return 0, false
	}
	for i := range s.len() {
		if s.row(i).sha == key {
			return i, true
		}
	}
	return 0, false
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
	sha, ok := shaBytes(commit.SHA)
	if !ok {
		panic("session: log row with a malformed commit hash " + string(commit.SHA))
	}
	row.sha = sha
	if len(commit.Refs) > 0 || len(commit.CheckedOutIn) > 0 {
		row.labels = &rowLabels{refs: commit.Refs, checkedOutIn: commit.CheckedOutIn}
	}
	return row
}

// commit expands r; a flat view's rows get no graph.
func (r *logRow) commit(flat bool) core.LogCommit {
	sha := hex.EncodeToString(r.sha.bytes[:r.sha.len])
	c := core.LogCommit{
		SHA:      core.SHA(sha),
		ShortSHA: sha[:r.shortLen],
		Author:   r.author.Value(),
		AuthorAt: r.authorAt,
		Subject:  r.subject,
	}
	if !flat {
		c.Graph = graphRow(r.graph)
	}
	if r.labels != nil {
		c.Refs, c.CheckedOutIn = r.labels.refs, r.labels.checkedOutIn
	}
	return c
}

var edgeKinds = [...]core.EdgeKind{graph.Through: core.ThroughEdge, graph.In: core.InEdge, graph.Out: core.OutEdge}

// graphRow converts graph's leaf type to core's JSON DTO; the leaf package
// never imports core.
func graphRow(row graph.Row) core.GraphRow {
	edges := row.Edges()
	out := make([]core.GraphEdge, len(edges))
	for i, e := range edges {
		out[i] = core.GraphEdge{Lane: int(e.Lane), Kind: edgeKinds[e.Kind], Colour: int(e.Colour)}
	}
	return core.GraphRow{Lane: int(row.Lane), Colour: int(row.Colour), Edges: out, Overflow: int(row.Overflow)}
}

// binarySHA is a commit hash in binary: a SHA-1 fills the first 20 bytes.
type binarySHA struct {
	bytes [32]byte
	len   uint8 // 20 or 32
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
