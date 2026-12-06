package session

import (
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

// segmentRows is how many rows share one segment: a log keeps the text of a
// few segments and reads the others back from git by hash.
const segmentRows = 1024

// cachedSegments is how many segments a log keeps besides the one
// its stream is filling.
const cachedSegments = 16

// logState is one streamed log: its rows so far, whether the stream has
// finished and how, and the generation stamping the current stream. Its
// owner's mutex guards it. Row i is kept across columns: its hash and, in a
// view that keeps lanes, its lanes, which point into the ends and belows
// arenas. Only labels, checkpoints and the segments hold pointers, so the
// garbage collector skips the rest.
type logState struct {
	hashLen     int           // bytes per hash: 20 for SHA-1, 32 for SHA-256
	hashes      chunked[byte] // row i's hash at i*hashLen
	kind        GraphKind
	layout      *graph.Layout // while the stream runs
	checkpoints [][]byte      // ReplayedGraph: the layout before each segment's first row
	lanes       chunked[rowLanes]
	ends        chunked[graph.Edge]
	belows      chunked[int32]
	labels      map[int32]rowLabels // only the rows with refs or checkouts
	cuts        cutTable
	abbrev      int       // shortest ShortSHA the stream gave: the length text is read back at
	filling     segment   // the one the stream is filling; append-only
	segments    []segment // most recently used first
	done        bool
	err         *core.Error
	gen         int
}

// GraphKind is how a log keeps its graph.
type GraphKind uint8

const (
	NoGraph       GraphKind = iota // rows have no graph
	ReplayedGraph                  // a layout checkpoint per segment, its rows replayed from it
	KeptLanes                      // every row's lanes
)

func (k GraphKind) replays() bool    { return k == ReplayedGraph }
func (k GraphKind) keepsLanes() bool { return k == KeptLanes }

// CommitText is a row's text, which git gives back for its hash.
type CommitText struct {
	ShortSHA, Author, Subject string
	AuthorAt                  int64
}

func (t CommitText) applyTo(c *core.LogCommit) {
	c.ShortSHA, c.Author, c.Subject, c.AuthorAt = t.ShortSHA, t.Author, t.Subject, t.AuthorAt
}

// segment is the text of the rows from row index*segmentRows on, at most
// segmentRows, and in a ReplayedGraph log their graph rows.
type segment struct {
	index int
	text  []CommitText
	graph []graph.Row
}

// apply sets rows' text, and their graph if seg has it, from seg's rows
// from from on.
func (seg segment) apply(rows []core.LogCommit, from int, arrowEnd func(graph.Edge) (core.SHA, int)) {
	for i := range rows {
		seg.text[from+i].applyTo(&rows[i])
	}
	if seg.graph == nil {
		return
	}
	for i := range rows {
		rows[i].Graph = graphRow(seg.graph[from+i], arrowEnd)
	}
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
// stream's late add and finish calls are dropped, and begins a log of kind.
func (s *logState) restart(kind GraphKind) (gen int) {
	*s = logState{gen: s.gen + 1}
	s.begin(kind)
	return s.gen
}

// begin readies the empty s for a stream of kind.
func (s *logState) begin(kind GraphKind) {
	s.kind = kind
	if kind != NoGraph {
		s.layout = graph.NewLayout()
	}
}

// add keeps commit, whose SHA must be a valid commit hash, laid out with
// parents. It keeps commit's strings as they are: none may be a slice of a
// larger string.
func (s *logState) add(gen int, commit core.LogCommit, parents []string) {
	if gen != s.gen {
		return
	}
	row := s.len()
	if s.kind.replays() && row%segmentRows == 0 {
		s.checkpoints = append(s.checkpoints, s.layout.Checkpoint())
	}
	sha := mustSHABytes(string(commit.SHA))
	var g graph.Row
	if s.layout != nil {
		g = s.layout.Next(graph.Commit{SHA: string(commit.SHA), Parents: parents, BranchTip: branchTip(commit.Refs)})
		s.addCuts(sha, g, s.layout.Cuts())
	}
	if len(commit.Refs) > 0 || len(commit.CheckedOutIn) > 0 {
		if s.labels == nil {
			s.labels = map[int32]rowLabels{}
		}
		s.labels[int32(row)] = rowLabels{refs: commit.Refs, checkedOutIn: commit.CheckedOutIn}
	}
	s.addHash(sha.bytes[:sha.len])
	if s.kind.keepsLanes() {
		s.addLanes(g)
	}
	if s.abbrev == 0 || len(commit.ShortSHA) < s.abbrev {
		s.abbrev = len(commit.ShortSHA)
	}
	s.filling.text = append(s.filling.text, CommitText{
		ShortSHA: commit.ShortSHA, Author: commit.Author, Subject: commit.Subject, AuthorAt: commit.AuthorAt,
	})
	if s.kind.replays() {
		s.filling.graph = append(s.filling.graph, g)
	}
	if len(s.filling.text) == segmentRows {
		// the stream never evicts: the top of the log stays without a second read
		if len(s.segments) < cachedSegments {
			s.segments = append(s.segments, s.filling)
		}
		s.filling = segment{index: s.filling.index + 1, text: make([]CommitText, 0, segmentRows)}
		if s.kind.replays() {
			s.filling.graph = make([]graph.Row, 0, segmentRows)
		}
	}
}

// addCuts records the cut lines g, sha's row, enters and the ones it cuts.
func (s *logState) addCuts(sha binarySHA, g graph.Row, cuts []graph.Cut) {
	if up := slices.IndexFunc(g.Ends, func(e graph.Edge) bool { return e.Kind == graph.Up }); up >= 0 {
		s.cuts.arrive(sha, g.Ends[up].Colour)
	}
	for _, cut := range cuts {
		s.cuts.add(cut)
	}
}

// replay lays out the commits hashes names, with parents and tips, from
// checkpoint, as the stream laid them out.
func replay(checkpoint []byte, hashes []string, parents [][]string, tips []bool) []graph.Row {
	layout, err := graph.RestoreLayout(checkpoint)
	if err != nil {
		panic(err) // the stream took it
	}
	rows := make([]graph.Row, len(hashes))
	for i, sha := range hashes {
		rows[i] = layout.Next(graph.Commit{SHA: sha, Parents: parents[i], BranchTip: tips[i]})
	}
	return rows
}

// branchTip reports whether refs name a local branch.
func branchTip(refs []core.RefLabel) bool {
	return slices.ContainsFunc(refs, func(r core.RefLabel) bool { return r.Kind == core.BranchRef })
}

func (s *logState) addHash(hash []byte) {
	if s.hashLen == 0 { // the first row sizes the columns
		s.hashLen = len(hash)
		s.hashes.size = chunkRows * len(hash)
		s.lanes.size, s.ends.size, s.belows.size = chunkRows, chunkRows, chunkRows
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
	if n := s.lanes.len(); n > 0 && slices.Equal(s.below(s.lanes.at(n-1)), g.Below) {
		row.below = s.lanes.at(n - 1).below
	} else {
		row.below = uint32(s.belows.add(g.Below...))
	}
	s.lanes.add(row)
}

// len is how many rows s keeps.
func (s *logState) len() int { return s.hashes.len() / max(s.hashLen, 1) }

// finish marks the stream done, reporting false if gen is stale.
func (s *logState) finish(gen int, err *core.Error) bool {
	if gen != s.gen {
		return false
	}
	s.done, s.err, s.layout = true, err, nil
	return true
}

// TextGap is a segment a view lacks: Hashes, the segment's commits in row
// order, name the text and parents Fill takes; Abbrev is the short hash
// length the log's stream gave.
type TextGap struct {
	Hashes     []string
	Abbrev     int
	rows       []core.LogCommit // the view's rows in the segment
	from       int              // rows[0]'s index in Hashes
	index      int
	gen        int
	checkpoint []byte // the layout before the segment; nil unless the log replays its graph
	tips       []bool // whether each of Hashes is a branch tip
	// resolves arrows in the view's generation, under mu: a restart replaces
	// the log's state, so the cut table and hashes it reads stay as they were
	arrowEnd func(graph.Edge) (core.SHA, int)
	mu       *sync.Mutex // guards log
	log      *logState
}

// Fill sets the view's rows' text from text, the text of Hashes, and in a
// ReplayedGraph log their graph, laid out from parents, the parents of
// Hashes. It keeps the segment in the log unless the log has restarted
// since the view: the view's rows stay of its generation either way.
func (g TextGap) Fill(text []CommitText, parents [][]string) {
	seg := segment{index: g.index, text: text}
	if g.checkpoint != nil {
		seg.graph = replay(g.checkpoint, g.Hashes, parents, g.tips)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	seg.apply(g.rows, g.from, g.arrowEnd)
	g.log.keep(g.gen, seg)
}

// view is the stream's state with rows [from, to), clamped to [0,
// s.len()), their text and graph filled in where s keeps them, and the gaps
// where it does not; mu is the owner's mutex.
func (s *logState) view(mu *sync.Mutex, from, to int) (LogView, []TextGap) {
	loaded := s.len()
	from = min(max(from, 0), loaded)
	to = min(max(to, from), loaded)
	rows := make([]core.LogCommit, to-from)
	for i := range rows {
		rows[i] = s.commit(from + i)
	}
	var gaps []TextGap
	for start := from; start < to; {
		index := start / segmentRows
		segStart, segEnd := index*segmentRows, (index+1)*segmentRows
		end := min(segEnd, to)
		segRows := rows[start-from : end-from]
		if seg, ok := s.segment(index); ok {
			seg.apply(segRows, start-segStart, s.arrowEnd)
		} else {
			gaps = append(gaps, s.gap(mu, index, segRows, start-segStart))
		}
		start = end
	}
	return LogView{Rows: rows, Loaded: loaded, Done: s.done, Generation: s.gen, Err: s.err}, gaps
}

// gap is segment index, which s does not keep, for the view's rows in it
// from from on.
func (s *logState) gap(mu *sync.Mutex, index int, rows []core.LogCommit, from int) TextGap {
	segStart := index * segmentRows
	hashes := s.shas(segStart, min(segStart+segmentRows, s.len()))
	arrows := &logState{hashLen: s.hashLen, hashes: s.hashes, cuts: s.cuts}
	g := TextGap{
		Hashes: hashes, Abbrev: s.abbrev, rows: rows, from: from,
		index: index, gen: s.gen, arrowEnd: arrows.arrowEnd, mu: mu, log: s,
	}
	if s.kind.replays() {
		g.checkpoint = s.checkpoints[index]
		g.tips = make([]bool, len(hashes))
		for i := range hashes {
			g.tips[i] = branchTip(s.labels[int32(segStart+i)].refs)
		}
	}
	return g
}

// segment is segment index if s keeps it.
func (s *logState) segment(index int) (segment, bool) {
	if index == s.filling.index {
		return s.filling, true
	}
	i := slices.IndexFunc(s.segments, func(seg segment) bool { return seg.index == index })
	if i < 0 {
		return segment{}, false
	}
	seg := s.segments[i]
	copy(s.segments[1:i+1], s.segments[:i]) // most recently used first
	s.segments[0] = seg
	return seg, true
}

// keep keeps seg, evicting the least recently used segment if s keeps
// cachedSegments already; a no-op if gen is stale.
func (s *logState) keep(gen int, seg segment) {
	if gen != s.gen || slices.ContainsFunc(s.segments, func(kept segment) bool { return kept.index == seg.index }) {
		return
	}
	s.segments = slices.Insert(s.segments[:min(len(s.segments), cachedSegments-1)], 0, seg)
}

// shas is the hashes of rows [from, to) in hex.
func (s *logState) shas(from, to int) []string {
	shas := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		shas = append(shas, string(s.sha(i)))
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

// commit expands row i but its text; its graph only if s keeps lanes, its
// arrows named by arrowEnd.
func (s *logState) commit(i int) core.LogCommit {
	c := core.LogCommit{SHA: s.sha(i)}
	if s.kind.keepsLanes() {
		c.Graph = graphRow(s.graph(i), s.arrowEnd)
	}
	if l, ok := s.labels[int32(i)]; ok {
		c.Refs, c.CheckedOutIn = l.refs, l.checkedOutIn
	}
	return c
}

// sha is row i's hash in hex.
func (s *logState) sha(i int) core.SHA { return hexSHA(s.hash(i)) }

func (s *logState) hash(i int) []byte { return s.hashes.slice(i*s.hashLen, s.hashLen) }

// graph is row i's graph.Row; its slices alias the arenas: never modify
// them.
func (s *logState) graph(i int) graph.Row {
	l := s.lanes.at(i)
	return graph.Row{
		Ends:     s.ends.slice(int(l.ends), int(l.nEnds)),
		Below:    s.below(l),
		Colour:   l.colour,
		Overflow: l.overflow,
		Lane:     l.lane,
	}
}

// below is l's Below; it aliases the belows arena: never modify it.
func (s *logState) below(l rowLanes) []int32 { return s.belows.slice(int(l.below), int(l.nBelow)) }

// chunked is a column grown by whole chunks of size elements, so a long log
// is never copied into a larger array.
type chunked[T any] struct {
	chunks [][]T
	size   int
}

// add appends vs within one chunk and returns the index of the first.
func (c *chunked[T]) add(vs ...T) int {
	switch n := len(c.chunks); {
	case n == 0:
		c.chunks = [][]T{nil} // grows like a slice: a short log stays small
	case len(c.chunks[n-1])+len(vs) > c.size:
		last := &c.chunks[n-1]
		*last = append(*last, make([]T, c.size-len(*last))...) // padded, so index i sits in chunk i/size
		c.chunks = append(c.chunks, make([]T, 0, c.size))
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
	return (n-1)*c.size + len(c.chunks[n-1])
}

func (c *chunked[T]) at(i int) T { return c.slice(i, 1)[0] }

// slice is the n elements from index i that one add appended.
func (c *chunked[T]) slice(i, n int) []T {
	if n == 0 {
		return nil
	}
	at := i % c.size
	return c.chunks[i/c.size][at : at+n : at+n]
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
	line, ok := s.cuts.lines[e.Colour]
	if !ok { // parents read back by hash laid out a line the stream did not
		return "", 0
	}
	if e.Kind == graph.Down {
		p := s.cuts.parents[line.parent]
		return hexSHA(p.bytes[:p.len]), 0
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

func hexSHA(hash []byte) core.SHA { return core.SHA(hex.EncodeToString(hash)) }

// mustSHABytes is shaBytes for a hash git gave: a malformed one is a bug.
func mustSHABytes(sha string) binarySHA {
	key, ok := shaBytes(core.SHA(sha))
	if !ok {
		panic("session: malformed commit hash " + sha)
	}
	return key
}

// shaBytes is sha in binary; ok is false for a malformed sha.
func shaBytes(sha core.SHA) (key binarySHA, ok bool) {
	if sha.Validate() != nil {
		return key, false
	}
	n, _ := hex.Decode(key.bytes[:], []byte(sha))
	key.len = uint8(n)
	return key, true
}
