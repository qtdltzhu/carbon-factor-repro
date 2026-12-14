package a06dmt

// Retention experiment; every request calls the existing prove routine. The
// read transaction pins the queried position; repeated immutable objects are cached in that transaction only.
func (s *Store) V12ProofBatch(pos int64) (func([]byte, uint32) (*Proof, error), func() error, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, err
	}
	snap, err := atPosition(tx, pos)
	if err != nil {
		tx.Rollback()
		return nil, nil, err
	}
	cached := map[string][]byte{}
	read := readObject(tx)
	get := func(id string) ([]byte, error) {
		if b, ok := cached[id]; ok {
			return b, nil
		}
		b, e := read(id)
		if e == nil {
			cached[id] = b
		}
		return b, e
	}
	return func(cid []byte, v uint32) (*Proof, error) { return prove(snap.Root, get, cid, v) }, tx.Rollback, nil
}
