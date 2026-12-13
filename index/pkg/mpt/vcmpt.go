// Package mpt — VC-MPT 完整性层,实现论文定义 2 四元组 Γ=(T_main, T_ts, M_state, root_VC)
// T_main: 叶内有序版本链的键值 trie(物理连续存放,§4.2 之 12.6x 提速来源)
// T_ts:  按 cid 分桶、按 validFrom 升序的区间索引(算法 2 的二分定位)
// M_state: 状态分离映射(状态迁移仅触及本表,主索引根可复用 —— 引理:局部性)
// root_VC = H(root_main || root_ts || root_state)
package mpt

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
)

type NodeType int

const (
	Branch NodeType = iota
	Leaf
)

// 版本叶载荷 l(F):对齐论文定义 1 十元组 F=<cid,ver,prev,attr,val,meth,state,T_eff,S_eff,prov>。
// 其中 cid 由树路径(Key)承载、S_eff(Regions)随版本进入 T_ts 区间索引、state 分离入 M_state
// (定义 2 之 4 状态分离);其余七项 —— ver / prev / attr / val / meth / T_eff / prov ——
// 全部内嵌于本叶载荷,使叶主体与定义 1 逐字段可对。
// attr 与 prov 为结构化子记录(定义 1 之 表 3、表 4),此处以链上摘要 + 链下 IPFS 锚定表示:
// 大体量原文(方法学全文、表决凭证、测量底稿)落入 IPFS,叶内仅存其内容标识与关键溯源字段。
type VersionedValue struct {
	// —— 定义 1:ver / prev ——
	Version  uint32 // ver:同一 cid 下递增版本序号
	PrevHash string // prev:版本链级联 H_leaf^(i)=H(l(F_i)||H_leaf^(i-1)),链头为 ""

	// —— 定义 1:val ——
	Value      []byte // val:因子值(定点编码)
	ValueDelta uint64 // val 附属:不确定度 δ(定义 1 之 表 4 uncertainty 的取值分量)

	// —— 定义 1:T_eff = [ValidFrom, ValidTo),0 编码 +inf(2.5 节)——
	ValidFrom int64
	ValidTo   int64

	// —— 定义 1:attr(结构化属性集,表 3)——
	// 结构化字段的规范序列化摘要;完整 attr 记录以 AttrCID 锚定于 IPFS。
	Attr    FactorAttr
	AttrCID string // attr 完整记录的 IPFS 内容标识(链下)

	// —— 定义 1:meth(方法学哈希,标识依据的方法学文件)——
	MethHash string // 方法学文档哈希(IPFS digest)

	// —— 定义 1:prov(溯源信息,表 4)——
	Prov FactorProv
}

// FactorAttr:定义 1 之 attr 结构化属性集(论文表 3)。
type FactorAttr struct {
	Category     uint32 // 源汇类别代码
	Gas          uint16 // 温室气体种类
	Sector       uint16 // 行业/部门(attr 主字段)
	Fuel         uint16 // 燃料/原料/活动对象
	Technology   uint16 // 工艺/设备/管理方式
	ActivityUnit uint16 // 活动水平数据单位
	FactorUnit   uint16 // 排放因子单位
	SourceType   uint8  // 因子来源类型
	Level        uint8  // 空间适用层级
}

// FactorProv:定义 1 之 prov 溯源信息(论文表 4)。
// 大体量凭证(来源文件、QA/QC 记录)以哈希锚定 IPFS;链上仅保留可校验摘要与关键元数据。
type FactorProv struct {
	Publisher   uint64 // 发布/提供单位标识
	SourceHash  string // 来源文件哈希(sourceDoc 锚定 IPFS)
	CollectDate int64  // 数据获取日期
	UpdateFreq  uint16 // 数据更新频率(编码)
	Uncertainty uint32 // 不确定度参数
	QARecord    string // QA/QC 记录哈希(链下)
	VoterSet    string // 表决节点集合承诺(voteRecHash)
	TxHash      string // 上链交易哈希
}

type MPTNode struct {
	Type     NodeType
	Key      []byte
	Values   []VersionedValue // 仅叶子:该 cid 的全部历史版本,按 ver 有序连续存放
	Children [16]*MPTNode
	Hash     string
}

// ===== T_ts 区间索引项 与 M_state =====
// 区间项随版本携带其空间有效域 S_eff(Regions)与属主 Owner(可见性维所需)。
// 据此 φ 的四个合取项全部落在 T_ts 叶上,验证端 Vrfy 可仅凭披露叶复核四维。
type Interval struct {
	From, To int64
	Ver      uint32
	Regions  []uint32 // S_eff:该版本覆盖的区划码集合(集合隶属判定,无端点歧义)
	Owner    uint64   // F.owner;OwnerPublic(=0) 表示公开因子 ⊥
}

// 调用上下文域 CTX:取"调用主体"语义而非角色名,使 visible 的 ctx=F.owner 类型自洽。
// 监管 = CtxReg(保留值);匿名公开访问 = CtxPublic(=0);属主 = 其链上身份 u(u>0)。
const (
	CtxPublic   uint64 = 0          // 匿名公开访问者
	CtxReg      uint64 = ^uint64(0) // 监管机构(全 1 保留值,真实属主 id 不取此值)
	OwnerPublic uint64 = 0          // 公开因子的属主标记 ⊥
)

// 可见性谓词 visible(F, ctx):监管可见、属主可见、公开因子对所有人可见。
func visible(owner, ctx uint64) bool {
	return ctx == CtxReg || ctx == owner || owner == OwnerPublic
}

// regionHit:区划码 s 是否落入版本的空间有效域 S_eff(集合隶属)。
func regionHit(regions []uint32, s uint32) bool {
	for _, r := range regions {
		if r == s {
			return true
		}
	}
	return false
}

type State uint8

const (
	SNil State = iota
	SDraft
	SSubmitted
	SVerified
	SApproved
	SRejected
	SArchived
)

func (s State) Live() bool { return s == SApproved || s == SArchived } // S_live

type VCMPT struct {
	Root   *MPTNode
	Ts     map[string][]Interval // T_ts: cid -> 按 From 升序区间表
	MState map[string]State      // M_state: K(cid,ver) -> state
	codec  recordCodec           // fixed by constructor; zero preserves legacy
}

func NewVCMPT() *VCMPT {
	return &VCMPT{Ts: map[string][]Interval{}, MState: map[string]State{}}
}

// NewVCMPTFieldsV1 creates an empty tree with length-framed version records.
// Use VerifyMatchFieldsV1 with an independently trusted root for this format.
// Public fields remain mutable; this does not make the tree concurrency-safe.
func NewVCMPTFieldsV1() *VCMPT {
	t := NewVCMPT()
	t.codec = codecFieldsV1
	return t
}

func K(cid []byte, ver uint32) string { // 复合键 K(cid,ver)
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, ver)
	return string(cid) + "|" + hex.EncodeToString(b)
}

// cloneVersionedValue owns the only mutable reference field in the value.
// Attr/Prov contain scalars and immutable strings; nil/empty Value is preserved.
func cloneVersionedValue(v VersionedValue) VersionedValue {
	v.Value = slices.Clone(v.Value)
	return v
}

func cloneVersionedValues(values []VersionedValue) []VersionedValue {
	if values == nil {
		return nil
	}
	out := make([]VersionedValue, len(values))
	for i, v := range values {
		out[i] = cloneVersionedValue(v)
	}
	return out
}

// ===== 写路径:新增版本(更新 T_main 叶 + T_ts;状态初始为 Submitted,入 M_state)=====
// regions = 该版本空间有效域 S_eff;owner = 属主(OwnerPublic 表示公开因子)。
// 兼容旧调用:仅填 val/T_eff/S_eff/owner,attr/meth/prov 取零值。
func (t *VCMPT) PutVersion(cid, value []byte, from, to int64, regions []uint32, owner uint64) uint32 {
	return t.PutVersionFull(cid, VersionedValue{Value: value, ValidFrom: from, ValidTo: to}, regions, owner)
}

// PutVersionFull:按定义 1 十元组写入完整因子主体。
// 调用方在 tpl 中填 val/ValueDelta/T_eff/attr/AttrCID/meth/prov;
// ver 与 prev(级联)由树内部计算,cid 由 path 承载,S_eff/owner 进 T_ts,state 进 M_state。
// Legacy trees preserve the original input behavior. Fields-v1 trees delegate
// to PutVersionFullChecked and panic on its error before changing the tree;
// callers needing an ordinary error must use the checked method directly.
func (t *VCMPT) PutVersionFull(cid []byte, tpl VersionedValue, regions []uint32, owner uint64) uint32 {
	if t.codec == codecFieldsV1 {
		ver, err := t.PutVersionFullChecked(cid, tpl, regions, owner)
		if err != nil {
			panic(err)
		}
		return ver
	}
	return t.putVersionFull(cid, tpl, regions, owner)
}

// PutVersionFullChecked rejects region-count overflow in either format and
// unrepresentable record lengths in fields-v1. These input errors return zero
// and leave records, intervals, states and roots unchanged. It does not migrate
// legacy data or enforce trie-prefix, version-overflow or public-state invariants.
// Use a constructor-created tree with exclusive access; this is not a general
// transaction/rollback API. Version and PrevHash are derived by the library.
func (t *VCMPT) PutVersionFullChecked(cid []byte, tpl VersionedValue, regions []uint32, owner uint64) (uint32, error) {
	if t == nil {
		return 0, fmt.Errorf("mpt: nil tree")
	}
	if len(regions) > maxRegions {
		return 0, ErrTooManyRegions
	}
	if t.codec == codecFieldsV1 {
		// The caller's PrevHash is not committed: insert derives empty/64-byte
		// hashes from the actual predecessor. Check only the committed payload.
		tpl.PrevHash = ""
		if err := checkVersionFields(tpl); err != nil {
			return 0, err
		}
	}
	return t.putVersionFull(cid, tpl, regions, owner), nil
}

func (t *VCMPT) putVersionFull(cid []byte, tpl VersionedValue, regions []uint32, owner uint64) uint32 {
	// The stored record and interval must not borrow caller-owned buffers.
	tpl = cloneVersionedValue(tpl)
	regions = slices.Clone(regions)
	path := encodeKey(cid)
	var ver uint32
	t.Root, ver = t.insert(t.Root, path, tpl)
	t.insertInterval(string(cid), Interval{From: tpl.ValidFrom, To: tpl.ValidTo, Ver: ver, Regions: regions, Owner: owner})
	t.MState[K(cid, ver)] = SSubmitted
	return ver
}

// insertInterval:按 From 升序维持桶内有序(算法 2 端点二分的前提,作为结构不变式强制,
// 不依赖调用顺序;支持历史补录 backdating 仍保持单调)。
func (t *VCMPT) insertInterval(bucket string, e Interval) {
	iv := t.Ts[bucket]
	pos := sort.Search(len(iv), func(j int) bool { return iv[j].From > e.From })
	iv = append(iv, Interval{})
	copy(iv[pos+1:], iv[pos:])
	iv[pos] = e
	t.Ts[bucket] = iv
}

// 状态迁移:仅写 M_state,T_main/T_ts 物理不变(引理:状态迁移局部性)
func (t *VCMPT) SetState(cid []byte, ver uint32, s State) { t.MState[K(cid, ver)] = s }

func (t *VCMPT) insert(node *MPTNode, path []byte, tpl VersionedValue) (*MPTNode, uint32) {
	if node == nil {
		v := tpl
		v.Version = 1
		v.PrevHash = ""
		n := &MPTNode{Type: Leaf, Key: path, Values: []VersionedValue{v}}
		n.Hash = computeNodeHashWithCodec(n, t.codec)
		return n, 1
	}
	if node.Type == Leaf {
		if string(node.Key) == string(path) { // 同 cid:追加版本,哈希级联(定义 2 之 2)
			up := *node
			last := up.Values[len(up.Values)-1]
			v := tpl
			v.Version = last.Version + 1
			v.PrevHash = t.versionHash(last)
			up.Values = append(node.Values, v)           // 原位追加(VC-MPT 不保留历史根,无需叶级持久化)
			up.Hash = leafSeal(up.Key, t.versionHash(v)) // H_leaf = H(type||key||链头), O(1)
			return &up, v.Version
		}
		// 路径分叉:提公共前缀分裂
		cp := 0
		for cp < len(node.Key) && cp < len(path) && node.Key[cp] == path[cp] {
			cp++
		}
		branch := &MPTNode{Type: Branch}
		if cp < len(node.Key) {
			old := *node
			oc := node.Key[cp]
			old.Key = node.Key[cp+1:]
			old.Hash = computeNodeHashWithCodec(&old, t.codec)
			branch.Children[oc] = &old
		}
		var ver uint32 = 1
		if cp < len(path) {
			nc := path[cp]
			branch.Children[nc], ver = t.insert(nil, path[cp+1:], tpl)
		}
		branch.Hash = computeNodeHashWithCodec(branch, t.codec)
		cur := branch
		for i := cp - 1; i >= 0; i-- {
			pb := &MPTNode{Type: Branch}
			pb.Children[path[i]] = cur
			pb.Hash = computeNodeHashWithCodec(pb, t.codec)
			cur = pb
		}
		return cur, ver
	}
	nn := *node
	if len(path) == 0 {
		return &nn, 0
	}
	c := path[0]
	var ver uint32
	nn.Children[c], ver = t.insert(nn.Children[c], path[1:], tpl)
	nn.Hash = computeNodeHashWithCodec(&nn, t.codec)
	return &nn, ver
}

// ===== 读路径 =====
func (t *VCMPT) searchNode(node *MPTNode, path []byte) *MPTNode {
	for node != nil {
		if node.Type == Leaf {
			if string(node.Key) == string(path) {
				return node
			}
			return nil
		}
		if len(path) == 0 {
			return nil
		}
		node, path = node.Children[path[0]], path[1:]
	}
	return nil
}

// 第 k 新版本:一次寻址 + 叶内自尾部 k-1 步(定理:结构界 O(log n + k))
// k must be positive. The returned record and Value are owned by the caller;
// copying adds time and space proportional to the returned Value byte length.
func (t *VCMPT) GetKthNewest(cid []byte, k int) (*VersionedValue, error) {
	if k <= 0 {
		return nil, fmt.Errorf("k must be positive")
	}
	if t == nil {
		return nil, fmt.Errorf("not found")
	}
	n := t.searchNode(t.Root, encodeKey(cid))
	if n == nil || len(n.Values) < k {
		return nil, fmt.Errorf("not found")
	}
	v := cloneVersionedValue(n.Values[len(n.Values)-k])
	return &v, nil
}

// 回溯最近 k 个版本(对照实验口径:取末 k 条连续记录)
// k must be positive and available in full. Results keep ascending version order
// and own their nested Value buffers; mutating them is not a tree update API.
// Copying costs O(k + returned Value bytes), in addition to locating the leaf.
func (t *VCMPT) GetLastK(cid []byte, k int) ([]VersionedValue, error) {
	if k <= 0 {
		return nil, fmt.Errorf("k must be positive")
	}
	if t == nil {
		return nil, fmt.Errorf("not found")
	}
	n := t.searchNode(t.Root, encodeKey(cid))
	if n == nil || len(n.Values) < k {
		return nil, fmt.Errorf("not found")
	}
	return cloneVersionedValues(n.Values[len(n.Values)-k:]), nil
}

// ===== 算法 2:本地确定性匹配(定位→校验,四维 φ)=====
// 定位:时间二分得候选集 C(同 cid 跨区划的版本时间可重叠,故 C 可能 >1),
//
//	再以区划码 s 在 C 内空间过滤;由 3.2 时空互斥不变式,过滤后至多一个 F。
//
// 校验:对唯一 F 施加状态(S_live)与可见性(visible)两项可用性约束。
// 拒绝码:no_factor / no_epoch / no_region / not_live / unauth —— 与论文算法 2 一一对应。
func (t *VCMPT) Match(cid []byte, ts int64, s uint32, ctx uint64) (*VersionedValue, uint32, error) {
	iv := t.Ts[string(cid)]
	if len(iv) == 0 {
		return nil, 0, fmt.Errorf("no_factor")
	}
	// 端点二分:From <= ts 的版本必在前缀 [0,pos) 内(O(log n_I))。
	pos := sort.Search(len(iv), func(j int) bool { return iv[j].From > ts })
	// 时间过滤:前缀内收集覆盖 ts 的候选集 C。
	var C []Interval
	for j := 0; j < pos; j++ {
		e := iv[j]
		if ts >= e.From && (e.To == 0 || ts < e.To) {
			C = append(C, e)
		}
	}
	if len(C) == 0 {
		return nil, 0, fmt.Errorf("no_epoch")
	}
	// V1 合约从 latestVer 沿 prevVer 逆向回溯，并跳过非 Live 或不可见版本。
	// Submitted/Verified/Rejected 版本不受 Approved 区间互斥约束，可能与 Live
	// 版本重叠，因此不能先任取一个时间候选再立即返回 not_live/unauth。
	sort.SliceStable(C, func(i, j int) bool { return C[i].Ver > C[j].Ver })
	hasRegion := false
	hasUnauthorizedLive := false
	for _, candidate := range C {
		if !regionHit(candidate.Regions, s) {
			continue
		}
		hasRegion = true
		if !t.MState[K(cid, candidate.Ver)].Live() {
			continue
		}
		if !visible(candidate.Owner, ctx) {
			hasUnauthorizedLive = true
			continue
		}
		v, err := t.GetKthNewest(cid, leafIndexFromVer(t, cid, candidate.Ver))
		if err != nil {
			return nil, 0, err
		}
		return v, candidate.Ver, nil
	}
	if !hasRegion {
		return nil, 0, fmt.Errorf("no_region")
	}
	if hasUnauthorizedLive {
		return nil, 0, fmt.Errorf("unauth")
	}
	return nil, 0, fmt.Errorf("not_live")
}

func leafIndexFromVer(t *VCMPT, cid []byte, ver uint32) int {
	n := t.searchNode(t.Root, encodeKey(cid))
	return len(n.Values) - int(ver) + 1 // ver 自 1 严格递增 ⇒ 第 (N-ver+1) 新
}

// ===== 全局根 root_VC 与三棵树各自的根 =====
func (t *VCMPT) RootMain() string {
	if t.Root == nil {
		return ""
	}
	return t.Root.Hash
}

func (t *VCMPT) RootTs() string    { r, _ := merkleTs(t.Ts); return r }
func (t *VCMPT) RootState() string { r, _ := merkleState(t.MState); return r }

func (t *VCMPT) RootVC() string {
	h := sha256.New()
	h.Write([]byte(t.RootMain()))
	h.Write([]byte(t.RootTs()))
	h.Write([]byte(t.RootState()))
	return hex.EncodeToString(h.Sum(nil))
}

// ===== T_ts / M_state 的序列化与有序 Merkle 根 =====
// 叶 = 条目哈希,内部 = H(L||R);奇数节点复制自身。证明侧(proofs.go)复用这些函数。

func buildMerkle(leaves []string) (string, [][]string) {
	if len(leaves) == 0 {
		return "", nil
	}
	layers := [][]string{leaves}
	cur := leaves
	for len(cur) > 1 {
		var nxt []string
		for i := 0; i < len(cur); i += 2 {
			j := i + 1
			if j == len(cur) {
				j = i // 奇数复制
			}
			h := sha256.Sum256([]byte(cur[i] + cur[j]))
			nxt = append(nxt, hex.EncodeToString(h[:]))
		}
		layers = append(layers, nxt)
		cur = nxt
	}
	return cur[0], layers
}

// --- T_ts 区间索引:序列化与建树 ---
// 叶布局(便于验证端按固定偏移解析,变长 cid 置尾):
//
//	from(8) | to(8) | ver(4) | owner(8) | nReg(2) | regions(4*nReg) | cid
func encTsEntry(cid string, e Interval) []byte {
	head := 8 + 8 + 4 + 8 + 2
	b := make([]byte, head+4*len(e.Regions)+len(cid))
	binary.BigEndian.PutUint64(b[0:8], uint64(e.From))
	binary.BigEndian.PutUint64(b[8:16], uint64(e.To))
	binary.BigEndian.PutUint32(b[16:20], e.Ver)
	binary.BigEndian.PutUint64(b[20:28], e.Owner)
	binary.BigEndian.PutUint16(b[28:30], uint16(len(e.Regions)))
	off := head
	for _, r := range e.Regions {
		binary.BigEndian.PutUint32(b[off:off+4], r)
		off += 4
	}
	copy(b[off:], cid)
	return b
}

func tsEntries(ts map[string][]Interval) ([]string, [][]byte) {
	keys := make([]string, 0, len(ts))
	for k := range ts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var leaves []string
	var raw [][]byte
	for _, k := range keys {
		for _, e := range ts[k] {
			d := encTsEntry(k, e)
			h := sha256.Sum256(d)
			leaves = append(leaves, hex.EncodeToString(h[:]))
			raw = append(raw, d)
		}
	}
	return leaves, raw
}

func merkleTs(ts map[string][]Interval) (string, [][]string) {
	l, _ := tsEntries(ts)
	return buildMerkle(l)
}

// --- M_state 状态映射:序列化与建树 ---
func encStateEntry(k string, s State) []byte { return append([]byte(k), byte(s)) }

func stateEntries(m map[string]State) ([]string, [][]byte) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var leaves []string
	var raw [][]byte
	for _, k := range keys {
		d := encStateEntry(k, m[k])
		h := sha256.Sum256(d)
		leaves = append(leaves, hex.EncodeToString(h[:]))
		raw = append(raw, d)
	}
	return leaves, raw
}

func merkleState(m map[string]State) (string, [][]string) {
	l, _ := stateEntries(m)
	return buildMerkle(l)
}

// ===== 哈希 =====
func computeVersionHash(v VersionedValue) string {
	h := sha256.New()
	// ver / T_eff / val-δ 定长头部
	b := make([]byte, 4+8+8+8)
	binary.BigEndian.PutUint32(b[0:4], v.Version)
	binary.BigEndian.PutUint64(b[4:12], uint64(v.ValidFrom))
	binary.BigEndian.PutUint64(b[12:20], uint64(v.ValidTo))
	binary.BigEndian.PutUint64(b[20:28], v.ValueDelta)
	h.Write(b)
	// val
	h.Write(v.Value)
	// attr:结构化属性集(表 3)按固定序编码,连同 AttrCID 锚定一并入哈希
	h.Write(encAttr(v.Attr))
	h.Write([]byte(v.AttrCID))
	// meth
	h.Write([]byte(v.MethHash))
	// prov:溯源信息(表 4)
	h.Write(encProv(v.Prov))
	// prev 级联
	h.Write([]byte(v.PrevHash))
	return hex.EncodeToString(h.Sum(nil))
}

// encAttr:attr 结构化属性集的规范定长序列化(表 3),用于哈希与证明披露。
func encAttr(a FactorAttr) []byte {
	b := make([]byte, 4+2+2+2+2+2+2+1+1)
	binary.BigEndian.PutUint32(b[0:4], a.Category)
	binary.BigEndian.PutUint16(b[4:6], a.Gas)
	binary.BigEndian.PutUint16(b[6:8], a.Sector)
	binary.BigEndian.PutUint16(b[8:10], a.Fuel)
	binary.BigEndian.PutUint16(b[10:12], a.Technology)
	binary.BigEndian.PutUint16(b[12:14], a.ActivityUnit)
	binary.BigEndian.PutUint16(b[14:16], a.FactorUnit)
	b[16] = a.SourceType
	b[17] = a.Level
	return b
}

// encProv:prov 溯源信息的规范序列化(表 4),变长哈希串以长度前缀分隔避免歧义。
func encProv(p FactorProv) []byte {
	h := sha256.New()
	head := make([]byte, 8+8+2+4)
	binary.BigEndian.PutUint64(head[0:8], p.Publisher)
	binary.BigEndian.PutUint64(head[8:16], uint64(p.CollectDate))
	binary.BigEndian.PutUint16(head[16:18], p.UpdateFreq)
	binary.BigEndian.PutUint32(head[18:22], p.Uncertainty)
	h.Write(head)
	for _, s := range []string{p.SourceHash, p.QARecord, p.VoterSet, p.TxHash} {
		var l [4]byte
		binary.BigEndian.PutUint32(l[:], uint32(len(s)))
		h.Write(l[:])
		h.Write([]byte(s))
	}
	return h.Sum(nil)
}

// leafSeal:叶承诺 = H(type || key || 版本链头哈希)
func leafSeal(key []byte, chainHead string) string {
	h := sha256.New()
	h.Write([]byte{byte(Leaf)})
	h.Write(key)
	h.Write([]byte(chainHead))
	return hex.EncodeToString(h.Sum(nil))
}

// leafChainHash:自首版本重算级联并校验 PrevHash 链接(定义 2 之 2;验证端防中段篡改)
func leafChainHash(vs []VersionedValue) (string, bool) {
	return leafChainHashWithCodec(vs, codecLegacy)
}

func leafChainHashWithCodec(vs []VersionedValue, codec recordCodec) (string, bool) {
	prev := ""
	for _, v := range vs {
		if v.PrevHash != prev {
			return "", false
		}
		var ok bool
		prev, ok = computeVersionHashWithCodec(v, codec)
		if !ok {
			return "", false
		}
	}
	return prev, true
}

func computeNodeHash(n *MPTNode) string {
	return computeNodeHashWithCodec(n, codecLegacy)
}

func computeNodeHashWithCodec(n *MPTNode, codec recordCodec) string {
	if n == nil {
		return ""
	}
	if n.Type == Leaf {
		chain, _ := leafChainHashWithCodec(n.Values, codec) // 构建路径上链接恒成立
		return leafSeal(n.Key, chain)
	}
	h := sha256.New()
	h.Write([]byte{byte(n.Type)})
	h.Write(n.Key)
	for i := 0; i < 16; i++ {
		if n.Children[i] != nil {
			h.Write([]byte{byte(i)})
			h.Write([]byte(n.Children[i].Hash))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func encodeKey(key []byte) []byte {
	e := make([]byte, len(key)*2)
	for i, b := range key {
		e[i*2] = b >> 4
		e[i*2+1] = b & 0x0f
	}
	return e
}
