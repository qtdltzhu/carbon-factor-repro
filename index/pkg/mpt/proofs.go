// proofs.go —— 三段证明(论文算法 2 第 10–12 行)与验证算法 Vrfy(定理:匹配可验证性)
package mpt

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
)

// ===== π_main:T_main 自根至叶的路径证明 =====
type MainLevel struct {
	Key      []byte     // 该层分支的压缩前缀(本实现恒为空,保留字段)
	Children [16]string // 16 槽子哈希(空串=nil)
	ChildIdx int        // 通往下一层的槽位
}

type MainProof struct {
	LeafKey  []byte
	Versions []VersionedValue // 叶载荷(剥离状态)
	Levels   []MainLevel      // 自根向叶
}

func (t *VCMPT) ProveMain(cid []byte) (*MainProof, error) {
	if t == nil {
		return nil, fmt.Errorf("not found")
	}
	return t.proveMainPayload(cid, false)
}

func (t *VCMPT) proveMainPayload(cid []byte, tail bool) (*MainProof, error) {
	path := encodeKey(cid)
	p := &MainProof{}
	node := t.Root
	for node != nil && node.Type == Branch {
		if len(path) == 0 {
			return nil, fmt.Errorf("not found")
		}
		var lv MainLevel
		lv.Key = bytes.Clone(node.Key)
		for i := 0; i < 16; i++ {
			if node.Children[i] != nil {
				lv.Children[i] = node.Children[i].Hash
			}
		}
		lv.ChildIdx = int(path[0])
		p.Levels = append(p.Levels, lv)
		node, path = node.Children[path[0]], path[1:]
	}
	if node == nil || string(node.Key) != string(path) {
		return nil, fmt.Errorf("not found")
	}
	p.LeafKey = bytes.Clone(node.Key)
	values := node.Values
	if tail {
		if len(values) == 0 {
			return nil, fmt.Errorf("empty leaf")
		}
		values = values[len(values)-1:]
	}
	p.Versions = cloneVersionedValues(values)
	return p, nil
}

func (t *VCMPT) ProveTailMain(cid []byte) (*MainProof, error) {
	if t == nil {
		return nil, fmt.Errorf("nil tree")
	}
	return t.proveMainPayload(cid, true)
}

func VerifyTailMain(cid []byte, root string, version uint32, p *MainProof) bool {
	if version == 0 || !mainPathMatches(p, cid) || len(p.Versions) != 1 {
		return false
	}
	v := p.Versions[0]
	if v.Version != version || (version == 1 && v.PrevHash != "") || (version > 1 && !proofHash(v.PrevHash)) {
		return false
	}
	digest, err := VersionHashFieldsV1(v)
	return err == nil && verifyMainPath(root, p, digest)
}

func VerifyMain(rootMain string, p *MainProof) bool {
	return verifyMainWithCodec(rootMain, p, codecLegacy)
}

func verifyMainWithCodec(rootMain string, p *MainProof, codec recordCodec) bool {
	if p == nil || len(p.Versions) == 0 || !proofHash(rootMain) || !proofNibbles(p.LeafKey) {
		return false
	}
	for i, v := range p.Versions {
		if uint64(v.Version) != uint64(i)+1 {
			return false
		}
	}
	chain, ok := leafChainHashWithCodec(p.Versions, codec) // 重算级联并校验链接,防中段篡改
	if !ok {
		return false
	}
	return verifyMainPath(rootMain, p, chain)
}

func verifyMainPath(rootMain string, p *MainProof, chain string) bool {
	if !proofHash(rootMain) || !proofNibbles(p.LeafKey) {
		return false
	}
	pathLen := len(p.LeafKey)
	for _, lv := range p.Levels {
		if lv.ChildIdx < 0 || lv.ChildIdx >= len(lv.Children) || !proofNibbles(lv.Key) {
			return false
		}
		if len(lv.Key) > int(^uint(0)>>1)-pathLen-1 {
			return false
		}
		pathLen += len(lv.Key) + 1
		for _, child := range lv.Children {
			if child != "" && !proofHash(child) {
				return false
			}
		}
	}
	// encodeKey emits exactly two nibbles per byte, including for an empty key.
	if pathLen%2 != 0 {
		return false
	}
	h := leafSeal(p.LeafKey, chain)
	for i := len(p.Levels) - 1; i >= 0; i-- {
		lv := p.Levels[i]
		if lv.Children[lv.ChildIdx] != h { // 子哈希必须与披露槽一致
			return false
		}
		bn := sha256.New()
		bn.Write([]byte{byte(Branch)})
		bn.Write(lv.Key)
		for j := 0; j < 16; j++ {
			if lv.Children[j] != "" {
				bn.Write([]byte{byte(j)})
				bn.Write([]byte(lv.Children[j]))
			}
		}
		h = hex.EncodeToString(bn.Sum(nil))
	}
	return h == rootMain
}

// proofHash checks the existing lowercase SHA-256 text format without rewriting it.
func proofHash(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for i := range s {
		if !(s[i] >= '0' && s[i] <= '9' || s[i] >= 'a' && s[i] <= 'f') {
			return false
		}
	}
	return true
}

func proofNibbles(key []byte) bool {
	for _, b := range key {
		if b > 15 {
			return false
		}
	}
	return true
}

// mainPathMatches reconstructs Key || ChildIdx at every branch, then LeafKey.
// Compare as a stream to avoid allocating an attacker-sized reconstructed path.
// Each branch consumes at least one nibble, so CID length also bounds depth.
func mainPathMatches(p *MainProof, cid []byte) bool {
	if p == nil || len(cid) > int(^uint(0)>>1)/2 {
		return false
	}
	length, pos := len(cid)*2, 0
	if len(p.Levels) > length {
		return false
	}
	nibbleAt := func(i int) byte {
		if i%2 == 0 {
			return cid[i/2] >> 4
		}
		return cid[i/2] & 15
	}
	consume := func(key []byte) bool {
		if len(key) > length-pos {
			return false
		}
		for _, nibble := range key {
			if nibble != nibbleAt(pos) {
				return false
			}
			pos++
		}
		return true
	}
	for _, lv := range p.Levels {
		if lv.ChildIdx < 0 || lv.ChildIdx >= 16 || !consume(lv.Key) || pos >= length {
			return false
		}
		if byte(lv.ChildIdx) != nibbleAt(pos) {
			return false
		}
		pos++
	}
	return consume(p.LeafKey) && pos == length
}

// ===== T_ts / M_state 的有序 Merkle(叶=条目哈希,内部=H(L||R))=====
type MerkleProof struct {
	LeafIdx  int
	Siblings []string // 自底向上的兄弟哈希
	LeafData []byte   // 序列化条目
}

func merklePath(layers [][]string, idx int) []string {
	var sib []string
	for l := 0; l < len(layers)-1; l++ {
		s := idx ^ 1
		if s >= len(layers[l]) {
			s = idx
		}
		sib = append(sib, layers[l][s])
		idx /= 2
	}
	return sib
}

func verifyMerkle(root string, p *MerkleProof) bool {
	// A Go slice cannot contain more than MaxInt leaves. This bounds depth but
	// does not authenticate leafCount or distinguish a duplicated odd-tree slot.
	if p == nil || p.LeafIdx < 0 || len(p.Siblings) > strconv.IntSize-1 || !proofHash(root) {
		return false
	}
	for _, sibling := range p.Siblings {
		if !proofHash(sibling) {
			return false
		}
	}
	h := sha256.Sum256(p.LeafData)
	cur := hex.EncodeToString(h[:])
	idx := p.LeafIdx
	for _, s := range p.Siblings {
		var cat string
		if idx%2 == 0 {
			cat = cur + s
		} else {
			cat = s + cur
		}
		hh := sha256.Sum256([]byte(cat))
		cur = hex.EncodeToString(hh[:])
		idx /= 2
	}
	return idx == 0 && cur == root
}

// --- T_ts 证明 ---
func (t *VCMPT) ProveTs(cid []byte, ver uint32) (*MerkleProof, error) {
	leaves, raw := tsEntries(t.Ts)
	_, layers := buildMerkle(leaves)
	target := encTsEntry(string(cid), intervalOf(t, cid, ver))
	for i, d := range raw {
		if bytes.Equal(d, target) {
			return &MerkleProof{LeafIdx: i, Siblings: merklePath(layers, i), LeafData: d}, nil
		}
	}
	return nil, fmt.Errorf("interval not found")
}

func intervalOf(t *VCMPT, cid []byte, ver uint32) Interval {
	for _, e := range t.Ts[string(cid)] {
		if e.Ver == ver {
			return e
		}
	}
	return Interval{}
}

// --- M_state 证明 ---
func (t *VCMPT) ProveState(cid []byte, ver uint32) (*MerkleProof, error) {
	leaves, raw := stateEntries(t.MState)
	_, layers := buildMerkle(leaves)
	target := encStateEntry(K(cid, ver), t.MState[K(cid, ver)])
	for i, d := range raw {
		if bytes.Equal(d, target) {
			return &MerkleProof{LeafIdx: i, Siblings: merklePath(layers, i), LeafData: d}, nil
		}
	}
	return nil, fmt.Errorf("state not found")
}

// ===== 组合:匹配输出与验证算法 Vrfy =====
type MatchProof struct {
	Cid    []byte
	Ver    uint32
	Main   *MainProof
	Ts     *MerkleProof
	State_ *MerkleProof
}

func (p *MatchProof) SizeBytes() int {
	n := len(p.Cid) + 4
	n += len(p.Main.LeafKey)
	for _, v := range p.Main.Versions {
		// ver(4)+T_eff(16)+ValueDelta(8) + val + prev
		n += 4 + 16 + 8 + len(v.Value) + len(v.PrevHash)
		// attr(定长编码)+ AttrCID + meth + prov(定长头+四段变长哈希)
		n += len(encAttr(v.Attr)) + len(v.AttrCID) + len(v.MethHash)
		n += len(encProv(v.Prov))
	}
	for _, lv := range p.Main.Levels {
		n += len(lv.Key) + 4
		for _, c := range lv.Children {
			n += len(c) / 2 // hex -> bytes
		}
	}
	n += len(p.Ts.LeafData) + 4
	for _, s := range p.Ts.Siblings {
		n += len(s) / 2
	}
	n += len(p.State_.LeafData) + 4
	for _, s := range p.State_.Siblings {
		n += len(s) / 2
	}
	return n
}

// ProveMatch:执行 Match 并生成三段证明(算法 2 第 10–13 行)
func (t *VCMPT) ProveMatch(cid []byte, ts int64, s uint32, ctx uint64) (*VersionedValue, *MatchProof, error) {
	v, ver, err := t.Match(cid, ts, s, ctx)
	if err != nil {
		return nil, nil, err
	}
	pm, err := t.ProveMain(cid)
	if err != nil {
		return nil, nil, err
	}
	pt, err := t.ProveTs(cid, ver)
	if err != nil {
		return nil, nil, err
	}
	ps, err := t.ProveState(cid, ver)
	if err != nil {
		return nil, nil, err
	}
	return v, &MatchProof{Cid: bytes.Clone(cid), Ver: ver, Main: pm, Ts: pt, State_: ps}, nil
}

// parseTsLeaf:按 encTsEntry 的头部对齐布局解析披露的 T_ts 叶。
//
//	from(8) | to(8) | ver(4) | owner(8) | nReg(2) | regions(4*nReg) | cid
func parseTsLeaf(d []byte) (from, to int64, ver uint32, owner uint64, regions []uint32, ok bool) {
	e, _, ok := decodeTsLeaf(d)
	return e.From, e.To, e.Ver, e.Owner, e.Regions, ok
}

// decodeTsLeaf returns the entire CID suffix. The caller must compare it with
// the expected CID; a successful header parse alone does not bind an object.
func decodeTsLeaf(d []byte) (e Interval, cid []byte, ok bool) {
	const head = 8 + 8 + 4 + 8 + 2
	if len(d) < head {
		return Interval{}, nil, false
	}
	nReg := int(binary.BigEndian.Uint16(d[28:30]))
	if len(d) < head+4*nReg {
		return Interval{}, nil, false
	}
	e.From = int64(binary.BigEndian.Uint64(d[0:8]))
	e.To = int64(binary.BigEndian.Uint64(d[8:16]))
	e.Ver = binary.BigEndian.Uint32(d[16:20])
	e.Owner = binary.BigEndian.Uint64(d[20:28])
	e.Regions = make([]uint32, nReg)
	off := head
	for i := 0; i < nReg; i++ {
		e.Regions[i] = binary.BigEndian.Uint32(d[off : off+4])
		off += 4
	}
	return e, d[off:], true
}

// ProofRoots contains the three component commitments in the existing format.
// These components are authenticated against an independent expectedRootVC by
// VerifyMatch; merely copying roots from a proof is not a source of trust.
type ProofRoots struct {
	Main  string
	Ts    string
	State string
}

// VerifyMatch binds a match to the caller's expected object, version and snapshot
// commitment. expectedCID/expectedVersion must come from the request or an
// independently checked record; expectedRootVC must come from the independently
// selected, trusted snapshot. Obtaining/authenticating that snapshot (including
// deployment identity and freshness) is the caller's responsibility. This does
// not prove that the supplied version is the latest/unique matching version.
func VerifyMatch(expectedCID []byte, expectedVersion uint32, expectedRootVC string, roots ProofRoots, ts int64, s uint32, ctx uint64, p *MatchProof) bool {
	return verifyMatchWithCodec(expectedCID, expectedVersion, expectedRootVC, roots, ts, s, ctx, p, codecLegacy)
}

// VerifyMatchFieldsV1 verifies only the fields-v1 record encoding, without
// falling back to legacy. The caller must select this entry point from the
// trusted snapshot context, not from untrusted proof metadata. It retains the
// same external-root/object binding and limits documented by VerifyMatch;
// it does not authenticate Merkle leaf counts or prove latest-match selection.
func VerifyMatchFieldsV1(expectedCID []byte, expectedVersion uint32, expectedRootVC string, roots ProofRoots, ts int64, s uint32, ctx uint64, p *MatchProof) bool {
	return verifyMatchWithCodec(expectedCID, expectedVersion, expectedRootVC, roots, ts, s, ctx, p, codecFieldsV1)
}

func verifyMatchWithCodec(expectedCID []byte, expectedVersion uint32, expectedRootVC string, roots ProofRoots, ts int64, s uint32, ctx uint64, p *MatchProof, codec recordCodec) bool {
	if p == nil || p.Ver != expectedVersion || !bytes.Equal(p.Cid, expectedCID) || !proofHash(expectedRootVC) {
		return false
	}
	if !proofHash(roots.Main) || !proofHash(roots.Ts) || !proofHash(roots.State) {
		return false
	}
	aggregate := sha256.Sum256([]byte(roots.Main + roots.Ts + roots.State))
	if hex.EncodeToString(aggregate[:]) != expectedRootVC {
		return false
	}
	return vrfyWithCodec(roots.Main, roots.Ts, roots.State, ts, s, ctx, p, codec)
}

// Vrfy is the compatible entry point for callers that already trust all three
// roots. It binds Main/Ts/State to p.Cid and p.Ver and checks the four-dimensional
// predicate. It has no independent expected object/version or aggregate-root
// parameter; use VerifyMatch when those must be checked by the library.
func Vrfy(rootMain, rootTs, rootState string, ts int64, s uint32, ctx uint64, p *MatchProof) bool {
	return vrfyWithCodec(rootMain, rootTs, rootState, ts, s, ctx, p, codecLegacy)
}

func vrfyWithCodec(rootMain, rootTs, rootState string, ts int64, s uint32, ctx uint64, p *MatchProof, codec recordCodec) bool {
	if p == nil || p.Main == nil || p.Ts == nil || p.State_ == nil || p.Ver == 0 || !mainPathMatches(p.Main, p.Cid) {
		return false
	}
	e, cid, ok := decodeTsLeaf(p.Ts.LeafData)
	if !ok || e.Ver != p.Ver || !bytes.Equal(cid, p.Cid) {
		return false
	}
	stateKey := K(p.Cid, p.Ver)
	if len(p.State_.LeafData) != len(stateKey)+1 || !bytes.Equal(p.State_.LeafData[:len(stateKey)], []byte(stateKey)) {
		return false
	}
	if !verifyMainWithCodec(rootMain, p.Main, codec) { // (a)
		return false
	}
	if !verifyMerkle(rootTs, p.Ts) { // (b)
		return false
	}
	if !verifyMerkle(rootState, p.State_) { // (c)
		return false
	}
	// (d) 顶层聚合由调用方以 H(rootMain||rootTs||rootState) 比对 root_VC 完成
	// (e) 本地复核四维 φ:state ∈ S_live ∧ t ∈ T_eff ∧ s ∈ S_eff ∧ visible(owner,ctx)
	st := State(p.State_.LeafData[len(p.State_.LeafData)-1])
	if !st.Live() { // 状态维
		return false
	}
	if ts < e.From || (e.To != 0 && ts >= e.To) { // 时间维
		return false
	}
	if !regionHit(e.Regions, s) { // 空间维
		return false
	}
	if !visible(e.Owner, ctx) { // 可见性维
		return false
	}
	// 披露的版本必须存在于叶载荷中且区间一致
	for _, v := range p.Main.Versions {
		if v.Version == p.Ver {
			return v.ValidFrom == e.From && v.ValidTo == e.To
		}
	}
	return false
}
