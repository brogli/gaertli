package graph

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
)

const (
	laneOpen byte = 1 << iota
	laneHasDots
)

var errMalformedCheckpoint = errors.New("graph: malformed layout checkpoint")

// Checkpoint returns l's state between two Next calls, for RestoreLayout.
// Commit SHAs must be hex object names: they are kept as binary.
func (l *Layout) Checkpoint() []byte {
	b := binary.AppendUvarint(nil, uint64(l.rows))
	b = binary.AppendUvarint(b, uint64(l.colours))
	b = binary.AppendUvarint(b, uint64(len(l.lanes)))
	for _, ln := range l.lanes {
		b = l.appendLane(b, ln)
	}
	b = binary.AppendUvarint(b, uint64(len(l.cutFor)))
	for _, ln := range l.cutFor {
		b = l.appendLane(b, ln)
	}
	return slices.Clip(b)
}

// appendLane appends ln to b, its start as the rows laid out since.
func (l *Layout) appendLane(b []byte, ln openLane) []byte {
	var flags byte
	if ln.open {
		flags |= laneOpen
	}
	if ln.hasDots {
		flags |= laneHasDots
	}
	b = append(b, flags)
	if !ln.open {
		return b
	}
	b = binary.AppendUvarint(b, uint64(len(ln.sha)/2))
	b, err := hex.AppendDecode(b, []byte(ln.sha))
	if err != nil {
		panic(fmt.Sprintf("graph: commit SHA %q is not a hex object name", ln.sha))
	}
	b = binary.AppendUvarint(b, uint64(l.rows-ln.start))
	return binary.AppendUvarint(b, uint64(ln.colour))
}

// RestoreLayout returns a Layout that lays out the commits following a
// Checkpoint as the Layout that took it would.
func RestoreLayout(checkpoint []byte) (*Layout, error) {
	d := decoder{Reader: bytes.NewReader(checkpoint)}
	l := NewLayout()
	l.rows = d.int()
	l.colours = int32(d.int())
	l.lanes = make([]openLane, d.count())
	for i := range l.lanes {
		l.lanes[i] = d.lane(l.rows)
	}
	for range d.count() {
		ln := d.lane(l.rows)
		l.cutFor[ln.sha] = ln
	}
	if d.err != nil || d.Len() > 0 {
		return nil, errMalformedCheckpoint
	}
	l.belowLanes() // rebuilds l.below, which Next hands on while the lanes stay the same
	return l, nil
}

// decoder reads a checkpoint, keeping its first error.
type decoder struct {
	*bytes.Reader
	err error
}

func (d *decoder) fail(err error) { d.err = cmp.Or(d.err, err) }

func (d *decoder) int() int {
	v, err := binary.ReadUvarint(d.Reader)
	d.fail(err)
	return int(v)
}

// count reads a number of items, each at least one byte long.
func (d *decoder) count() int {
	n := d.int()
	if n < 0 || n > d.Len() {
		d.fail(errMalformedCheckpoint)
		return 0
	}
	return n
}

func (d *decoder) lane(rows int) openLane {
	flags, err := d.ReadByte()
	d.fail(err)
	if flags&laneOpen == 0 {
		return openLane{}
	}
	sha := make([]byte, d.count())
	_, err = io.ReadFull(d, sha)
	d.fail(err)
	start := rows - d.int()
	return openLane{open: true, sha: hex.EncodeToString(sha), start: start, colour: int32(d.int()), hasDots: flags&laneHasDots != 0}
}
