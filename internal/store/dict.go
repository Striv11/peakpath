package store

// Dict maps strings to dense uint32 ids so columns store small integers
// instead of repeated strings.
type Dict struct {
	ids  map[string]uint32
	vals []string
}

// NewDict returns an empty dictionary.
func NewDict() *Dict { return &Dict{ids: map[string]uint32{}} }

// ID returns the id for s, assigning a new one if needed.
func (d *Dict) ID(s string) uint32 {
	if id, ok := d.ids[s]; ok {
		return id
	}
	id := uint32(len(d.vals))
	d.ids[s] = id
	d.vals = append(d.vals, s)
	return id
}

// Lookup returns the id for s without inserting.
func (d *Dict) Lookup(s string) (uint32, bool) {
	id, ok := d.ids[s]
	return id, ok
}

// Value returns the string for id. It panics if id is out of range.
func (d *Dict) Value(id uint32) string { return d.vals[id] }

// Len is the number of distinct strings.
func (d *Dict) Len() int { return len(d.vals) }
