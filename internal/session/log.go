package session

import (
	"cmp"
	"encoding/hex"
	"slices"
	"sync"

	"github.com/brogli/gaertli/internal/core"
	"github.com/brogli/gaertli/internal/graph"
)

// chunkRows is how many rows one chunk of a log column holds. Columns grow
// by whole chunks, so a long log is never copied into a larger array as it
// streams in.
const chunkRows = 8192

// segmentRows is how many rows share one segment of text: a log keeps the
// text of a few segments and reads the others back from git by hash.
const segmentRows = 1024

// cachedSegments is how many segments of text a log keeps besides the one
// its stream is filling.
const cachedSegments = 16

// logState is one streamed log: its rows so far, whether the stream has
// finished and how, and the generation stamping the current stream. Its
// owner's mutex guards it. Row i is kept across columns: its hash and its
// lanes, which point into the ends and belows arenas. Only labels and the
// text segments hold pointers, so the garbage collector skips the rest.
type logState struct {
	hashLen int           // bytes per hash: 20 for SHA-1, 32 for SHA-256
	hashes  chunked[byte] // row i's hash at i*hashLen
	lanes   chunked[rowLanes]
	ends    chunked[graph.Edge]
	belows  chunked[int32]
	labels  map[int32]rowLabels // only the rows with refs or checkouts
	cuts    cutTable
	filling []CommitText  // the text of the segment the stream is filling; append-only
	texts   []textSegment // most recently used first
	flat    bool          // rows have no graph: an author-filtered view
	done    bool
	err     *core.Error
	gen     int
}

// CommitText is a row's text, which git gives back for its hash.
type CommitText struct {
	ShortSHA, Author, Subject string
	AuthorAt                  int64
}

// ReadText reads the text of the commits hashes names, in their order.
type ReadText func(hashes []core.SHA) ([]CommitText, error)

type textSegment struct {
	index int
	rows  []CommitText
}

// rowLanes is a row's graph.Row: its Ends and Below as offsets into the
// ends and belows arenas.
type rowLanes struct {
	ends, below   uint32
	colour        int32
	overflow      int32
	nEnds, nBelow uint8
	lane          uint8
}

type rowLabels struct {
	refs         []core.RefLabel
	checkedOutIn []string
}

// restart drops the rows and bumps the generation, so a superseded
// stream's late add and finish calls are dropped.
func (s *logState) restart() (gen int) {
	*s = logState{gen: s.gen + 1}
	return s.gen
}

// add keeps commit, whose SHA must be a valid commit hash, with g as its
// graph row. It keeps commit's strings as they are: none may be a slice of
// a larger string.
func (s *logState) add(gen int, commit core.LogCommit, g graph.Row, cuts []graph.Cut) {
	if gen != s.gen {
		return
	}
	sha := mustSHABytes(string(commit.SHA))
	if up := slices.IndexFunc(g.Ends, func(e graph.Edge) bool { return e.Kind == graph.Up }); up >= 0 {
		s.cuts.arrive(sha, g.Ends[up].Colour)
	}
	for _, cut := range cuts {
		s.cuts.add(cut)
	}
	if len(commit.Refs) > 0 || len(commit.CheckedOutIn) > 0 {
		if s.labels == nil {
			s.labels = map[int32]rowLabels{}
		}
		s.labels[int32(s.len())] = rowLabels{refs: commit.Refs, checkedOutIn: commit.CheckedOutIn}
	}
	s.addHash(sha.bytes[:sha.len])
	s.addLanes(g)
	s.filling = append(s.filling, CommitText{
		ShortSHA: commit.ShortSHA, Author: commit.Author, Subject: commit.Subject, AuthorAt: commit.AuthorAt,
	})
	if len(s.filling) == segmentRows {
		// the stream never evicts: the top of the log stays without a second read
		if len(s.texts) < cachedSegments {
			s.texts = append(s.texts, textSegment{index: s.len()/segmentRows - 1, rows: s.filling})
		}
		s.filling = nil
	}
}

func (s *logState) addHash(hash []byte) {
	if s.len() == 0 {
		s.hashLen = len(hash)
		s.hashes.size = chunkRows * len(hash)
	}
	if len(hash) != s.hashLen {
		panic("session: a log mixes SHA-1 and SHA-256 hashes")
	}
	s.hashes.add(hash...)
}

// addLanes keeps g, its Below stored once while consecutive rows share it.
func (s *logState) addLanes(g graph.Row) {
	row := rowLanes{
		ends:     uint32(s.ends.add(g.Ends...)),
		colour:   g.Colour,
		overflow: g.Overflow,
		nEnds:    uint8(len(g.Ends)),
		nBelow:   uint8(len(g.Below)),
		lane:     g.Lane,
	}
	if n := s.len(); n > 0 && slices.Equal(s.graph(n-1).Below, g.Below) {
		row.below = s.lanes.at(n - 1).below
	} else {
		row.below = uint32(s.belows.add(g.Below...))
	}
	s.lanes.add(row)
}

func (s *logState) len() int { return s.lanes.len() }

// finish marks the stream done, reporting false if gen is stale.
func (s *logState) finish(gen int, err *core.Error) bool {
	if gen != s.gen {
		return false
	}
	s.done, s.err = true, err
	return true
}

// withText fills in the text of view's rows, segs as s.view gave them:
// what s keeps, else what read reads by hash, called without mu held and
// kept in s. Every row stays of view's generation: text read for a
// generation since replaced still describes the rows it was read for, and
// is not kept.
func withText(mu *sync.Mutex, s *logState, view LogView, segs []viewSegment, read ReadText) (LogView, error) {
	for _, seg := range segs {
		if seg.text == nil {
			var err error
			if seg.text, err = read(seg.hashes); err != nil {
				return LogView{}, err
			}
			mu.Lock()
			s.keepText(view.Generation, seg.index, seg.text)
			mu.Unlock()
		}
		for i := range seg.rows {
			t := seg.text[seg.from+i]
			seg.rows[i].ShortSHA, seg.rows[i].Author, seg.rows[i].Subject, seg.rows[i].AuthorAt = t.ShortSHA, t.Author, t.Subject, t.AuthorAt
		}
	}
	return view, nil
}

// viewSegment is the part of a view's rows in one segment, from the
// segment's row from on, and the segment's text, or its hashes to read the
// text with if s does not keep it.
type viewSegment struct {
	index, from int
	rows        []core.LogCommit
	text        []CommitText
	hashes      []core.SHA
}

// view is the stream's state with rows [from, to), clamped to [0,
// s.len()), their text left out, and the segments those rows span.
func (s *logState) view(from, to int) (LogView, []viewSegment) {
	loaded := s.len()
	from = min(max(from, 0), loaded)
	to = min(max(to, from), loaded)
	rows := make([]core.LogCommit, to-from)
	for i := range rows {
		rows[i] = s.commit(from + i)
	}
	var segs []viewSegment
	for start := from; start < to; {
		seg := viewSegment{index: start / segmentRows, from: start % segmentRows}
		end := min((seg.index+1)*segmentRows, to)
		seg.rows = rows[start-from : end-from]
		if seg.text = s.text(seg.index); seg.text == nil {
			seg.hashes = s.shas(seg.index*segmentRows, min((seg.index+1)*segmentRows, loaded))
		}
		segs = append(segs, seg)
		start = end
	}
	return LogView{Rows: rows, Loaded: loaded, Done: s.done, Generation: s.gen, Err: s.err}, segs
}

// text is segment index's text if s keeps it, nil if not.
func (s *logState) text(index int) []CommitText {
	if index == s.len()/segmentRows {
		return s.filling
	}
	i := slices.IndexFunc(s.texts, func(t textSegment) bool { return t.index == index })
	if i < 0 {
		return nil
	}
	seg := s.texts[i]
	copy(s.texts[1:i+1], s.texts[:i]) // most recently used first
	s.texts[0] = seg
	return seg.rows
}

// keepText keeps text as segment index's, evicting the least recently used
// segment if s keeps cachedSegments already; a no-op if gen is stale.
func (s *logState) keepText(gen, index int, text []CommitText) {
	if gen != s.gen || slices.ContainsFunc(s.texts, func(t textSegment) bool { return t.index == index }) {
		return
	}
	s.texts = slices.Insert(s.texts[:min(len(s.texts), cachedSegments-1)], 0, textSegment{index: index, rows: text})
}

// shas is the hashes of rows [from, to) in hex.
func (s *logState) shas(from, to int) []core.SHA {
	shas := make([]core.SHA, 0, to-from)
	for i := from; i < to; i++ {
		shas = append(shas, s.sha(i))
	}
	return shas
}

// indicesOf returns, in row order, the indices of every row whose SHA is in
// shas, and the stream's current generation; no row is copied. An empty
// shas skips the scan.
func (s *logState) indicesOf(shas map[core.SHA]bool) (indices []int, generation int) {
	keys := make(map[string]bool, len(shas))
	for sha := range shas {
		if key, ok := shaBytes(sha); ok {
			keys[string(key.bytes[:key.len])] = true
		}
	}
	if len(keys) > 0 {
		for i := range s.len() {
			if keys[string(s.hash(i))] {
				indices = append(indices, i)
			}
		}
	}
	return indices, s.gen
}

// commit expands row i but its text, its arrows named by arrowEnd; a flat
// view's rows get no graph.
func (s *logState) commit(i int) core.LogCommit {
	c := core.LogCommit{SHA: s.sha(i)}
	if !s.flat {
		c.Graph = graphRow(s.graph(i), s.arrowEnd)
	}
	if l, ok := s.labels[int32(i)]; ok {
		c.Refs, c.CheckedOutIn = l.refs, l.checkedOutIn
	}
	return c
}

// sha is row i's hash in hex.
func (s *logState) sha(i int) core.SHA { return core.SHA(hex.EncodeToString(s.hash(i))) }

func (s *logState) hash(i int) []byte { return s.hashes.slice(i*s.hashLen, s.hashLen) }

// graph is row i's graph.Row; its slices alias the arenas: never modify
// them.
func (s *logState) graph(i int) graph.Row {
	l := s.lanes.at(i)
	return graph.Row{
		Ends:     s.ends.slice(int(l.ends), int(l.nEnds)),
		Below:    s.belows.slice(int(l.below), int(l.nBelow)),
		Colour:   l.colour,
		Overflow: l.overflow,
		Lane:     l.lane,
	}
}

// chunked is a column grown by whole chunks of size elements (chunkRows if
// 0), so a long log is never copied into a larger array.
type chunked[T any] struct {
	chunks [][]T
	size   int
}

// add appends vs within one chunk and returns the index of the first.
func (c *chunked[T]) add(vs ...T) int {
	size := cmp.Or(c.size, chunkRows)
	switch n := len(c.chunks); {
	case n == 0:
		c.chunks = [][]T{nil} // grows like a slice: a short log stays small
	case len(c.chunks[n-1])+len(vs) > size:
		last := &c.chunks[n-1]
		*last = append(*last, make([]T, size-len(*last))...) // padded, so index i sits in chunk i/size
		c.chunks = append(c.chunks, make([]T, 0, size))
	}
	at := c.len()
	last := &c.chunks[len(c.chunks)-1]
	*last = append(*last, vs...)
	return at
}

func (c *chunked[T]) len() int {
	n := len(c.chunks)
	if n == 0 {
		return 0
	}
	return (n-1)*cmp.Or(c.size, chunkRows) + len(c.chunks[n-1])
}

func (c *chunked[T]) at(i int) T { return c.slice(i, 1)[0] }

// slice is the n elements from index i that one add appended.
func (c *chunked[T]) slice(i, n int) []T {
	if n == 0 {
		return nil
	}
	size := cmp.Or(c.size, chunkRows)
	at := i % size
	return c.chunks[i/size][at : at+n : at+n]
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
	return s.sha(int(line.childRow)), int(line.count)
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

// shaBytes is sha in binary; ok is false for a
// malformed sha.
func shaBytes(sha core.SHA) (key binarySHA, ok bool) {
	if sha.Validate() != nil {
		return key, false
	}
	n, _ := hex.Decode(key.bytes[:], []byte(sha))
	key.len = uint8(n)
	return key, true
}
