// traditional.go —— 对照基线:标准 MPT(单值叶 + 路径拷贝持久化)
// 每次版本写入 Commit 一个全局根快照;回溯第 k 个历史版本须切换至第 k 个历史根
// 重新自根寻路 —— 即论文 §4.2 所述"跨区块的状态根切换"开销来源。
package mpt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
)

type TNode struct {
	Type     NodeType
	Key      []byte
	Value    []byte
	Children [16]*TNode
	Hash     string
}

type TraditionalMPT struct {
	Root  *TNode
	Roots []*TNode // 逐版本根快照(模拟跨区块历史状态)
}

func NewTraditional() *TraditionalMPT { return &TraditionalMPT{} }

// Put + Commit:写入并固化一个版本根
func (t *TraditionalMPT) PutCommit(key, value []byte) {
	t.Root = t.insert(t.Root, encodeKey(key), bytes.Clone(value))
	t.Roots = append(t.Roots, t.Root)
}

func (t *TraditionalMPT) insert(n *TNode, path, value []byte) *TNode {
	if n == nil {
		nn := &TNode{Type: Leaf, Key: path, Value: value}
		nn.Hash = tHash(nn)
		return nn
	}
	if n.Type == Leaf {
		if string(n.Key) == string(path) {
			up := *n
			up.Value = value
			up.Hash = tHash(&up)
			return &up
		}
		cp := 0
		for cp < len(n.Key) && cp < len(path) && n.Key[cp] == path[cp] {
			cp++
		}
		br := &TNode{Type: Branch}
		if cp < len(n.Key) {
			old := *n
			oc := n.Key[cp]
			old.Key = n.Key[cp+1:]
			old.Hash = tHash(&old)
			br.Children[oc] = &old
		}
		if cp < len(path) {
			br.Children[path[cp]] = t.insert(nil, path[cp+1:], value)
		}
		br.Hash = tHash(br)
		cur := br
		for i := cp - 1; i >= 0; i-- {
			pb := &TNode{Type: Branch}
			pb.Children[path[i]] = cur
			pb.Hash = tHash(pb)
			cur = pb
		}
		return cur
	}
	nn := *n
	if len(path) == 0 {
		return &nn
	}
	c := path[0]
	nn.Children[c] = t.insert(nn.Children[c], path[1:], value)
	nn.Hash = tHash(&nn)
	return &nn
}

func (t *TraditionalMPT) searchFrom(root *TNode, path []byte) *TNode {
	n := root
	for n != nil {
		if n.Type == Leaf {
			if string(n.Key) == string(path) {
				return n
			}
			return nil
		}
		if len(path) == 0 {
			return nil
		}
		n, path = n.Children[path[0]], path[1:]
	}
	return nil
}

// 回溯最近 k 个历史版本:对每个历史根各做一次自根寻路(k 次 O(log n))
// Invalid k (nonpositive or beyond the available snapshots) returns nil. A valid
// query keeps newest-snapshot-first order and returns independently owned values.
// In addition to the searches, copying costs the total returned Value bytes.
func (t *TraditionalMPT) GetLastK(key []byte, k int) [][]byte {
	if t == nil || k <= 0 || k > len(t.Roots) {
		return nil
	}
	out := make([][]byte, 0, k)
	p := encodeKey(key)
	for i := 0; i < k; i++ {
		root := t.Roots[len(t.Roots)-1-i]
		if n := t.searchFrom(root, p); n != nil {
			out = append(out, bytes.Clone(n.Value))
		}
	}
	return out
}

func tHash(n *TNode) string {
	h := sha256.New()
	h.Write([]byte{byte(n.Type)})
	h.Write(n.Key)
	h.Write(n.Value)
	if n.Type == Branch {
		for i := 0; i < 16; i++ {
			if n.Children[i] != nil {
				h.Write([]byte{byte(i)})
				h.Write([]byte(n.Children[i].Hash))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
