package mpt

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
)

// These formats are fixed by the constructor, never selected by a proof.
type recordCodec uint8

const (
	codecLegacy recordCodec = iota
	codecFieldsV1
	fieldsV1Tag = "VCMPT:VER:MIN1\x00"
	maxRegions  = 1<<16 - 1
	maxLPBytes  = uint64(1<<32 - 1)
)

// ErrTooManyRegions identifies a checked write rejected before any mutation.
var ErrTooManyRegions = errors.New("mpt: region count exceeds 65535")

// ErrFieldTooLong identifies a byte length that cannot fit a u32 length prefix.
var ErrFieldTooLong = errors.New("mpt: field length exceeds uint32")

func checkFieldsLength(field string, length uint64) error {
	if length > maxLPBytes {
		return fmt.Errorf("%w: %s (%d bytes)", ErrFieldTooLong, field, length)
	}
	return nil
}

// Strings are raw Go bytes, including NUL and non-UTF-8 bytes. No numeric,
// text or CID normalization is part of this library-only encoding contract.
func checkVersionFields(v VersionedValue) error {
	for _, field := range []struct {
		name   string
		length int
	}{
		{"Value", len(v.Value)},
		{"AttrCID", len(v.AttrCID)},
		{"MethHash", len(v.MethHash)},
		{"PrevHash", len(v.PrevHash)},
		{"Prov.SourceHash", len(v.Prov.SourceHash)},
		{"Prov.QARecord", len(v.Prov.QARecord)},
		{"Prov.VoterSet", len(v.Prov.VoterSet)},
		{"Prov.TxHash", len(v.Prov.TxHash)},
	} {
		if err := checkFieldsLength(field.name, uint64(field.length)); err != nil {
			return err
		}
	}
	return nil
}

// hashFieldsLP is used only after checking every length, including the four
// existing length prefixes inside encProv. Streaming avoids a whole-frame copy.
func hashFieldsLP(h hash.Hash, data []byte) {
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(data)))
	h.Write(size[:])
	h.Write(data)
}

func computeVersionHashFieldsV1(v VersionedValue) (string, error) {
	if err := checkVersionFields(v); err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(fieldsV1Tag))
	var head [28]byte
	binary.BigEndian.PutUint32(head[0:4], v.Version)
	binary.BigEndian.PutUint64(head[4:12], uint64(v.ValidFrom))
	binary.BigEndian.PutUint64(head[12:20], uint64(v.ValidTo))
	binary.BigEndian.PutUint64(head[20:28], v.ValueDelta)
	h.Write(head[:])
	hashFieldsLP(h, v.Value)
	h.Write(encAttr(v.Attr))
	hashFieldsLP(h, []byte(v.AttrCID))
	hashFieldsLP(h, []byte(v.MethHash))
	h.Write(encProv(v.Prov))
	hashFieldsLP(h, []byte(v.PrevHash))
	return hex.EncodeToString(h.Sum(nil)), nil
}

func computeVersionHashWithCodec(v VersionedValue, codec recordCodec) (string, bool) {
	switch codec {
	case codecLegacy:
		return computeVersionHash(v), true
	case codecFieldsV1:
		digest, err := computeVersionHashFieldsV1(v)
		return digest, err == nil
	default:
		return "", false
	}
}

// Writes preflight new payloads before entering insert. Existing records must
// still be library-owned and valid; public-field corruption is not transactional.
func (t *VCMPT) versionHash(v VersionedValue) string {
	digest, ok := computeVersionHashWithCodec(v, t.codec)
	if !ok {
		panic("mpt: invalid record or codec in stored tree")
	}
	return digest
}
