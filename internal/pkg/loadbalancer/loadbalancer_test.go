package loadbalancer

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type mockNode struct {
	id string
}

func (n *mockNode) ID() string {
	return n.id
}

func TestRoundRobin(t *testing.T) {
	nodes := []Node{&mockNode{"1"}, &mockNode{"2"}, &mockNode{"3"}}
	lb := NewRoundRobin[Node](nodes)

	// Should cycle through 1 -> 2 -> 3 -> 1
	n1, _ := lb.Select()
	assert.Equal(t, "1", n1.ID())

	n2, _ := lb.Select()
	assert.Equal(t, "2", n2.ID())

	n3, _ := lb.Select()
	assert.Equal(t, "3", n3.ID())

	n4, _ := lb.Select()
	assert.Equal(t, "1", n4.ID())
}

func TestRoundRobin_Empty(t *testing.T) {
	lb := NewRoundRobin[Node](nil)
	n, err := lb.Select()
	assert.Error(t, err)
	assert.Nil(t, n)
}

func TestRandom(t *testing.T) {
	nodes := []Node{&mockNode{"1"}, &mockNode{"2"}}
	lb := NewRandom[Node](nodes)

	// Just checking it returns a valid node
	n, err := lb.Select()
	assert.NoError(t, err)
	assert.Contains(t, []string{"1", "2"}, n.ID())
}

func TestWeighted(t *testing.T) {
	nodes := []Node{&mockNode{"A"}, &mockNode{"B"}}
	weights := []int{1, 0} // B should never be selected
	lb := NewWeighted[Node](nodes, weights)

	for i := 0; i < 10; i++ {
		n, err := lb.Select()
		assert.NoError(t, err)
		assert.Equal(t, "A", n.ID())
	}
}

func TestFailover(t *testing.T) {
	nodes := []Node{&mockNode{"Primary"}, &mockNode{"Backup"}}
	lb := NewFailover[Node](nodes)

	// Should always return Primary
	n1, _ := lb.Select()
	assert.Equal(t, "Primary", n1.ID())

	n2, _ := lb.Select()
	assert.Equal(t, "Primary", n2.ID())
}

func TestSelectIfSkipsUnhealthyNodes(t *testing.T) {
	nA := &mockNode{"A"}
	nB := &mockNode{"B"}
	nC := &mockNode{"C"}

	t.Run("RoundRobin", func(t *testing.T) {
		rr := NewRoundRobin[Node]([]Node{nA, nB, nC})
		allow := func(n Node) bool { return n.ID() != "B" }
		got1, err := rr.SelectIf(allow)
		assert.NoError(t, err)
		assert.Equal(t, "A", got1.ID())
		got2, err := rr.SelectIf(allow)
		assert.NoError(t, err)
		assert.Equal(t, "C", got2.ID())
		got3, err := rr.SelectIf(allow)
		assert.NoError(t, err)
		assert.Equal(t, "C", got3.ID())
		got4, err := rr.SelectIf(allow)
		assert.NoError(t, err)
		assert.Equal(t, "A", got4.ID())

		_, err = rr.SelectIf(func(Node) bool { return false })
		assert.ErrorIs(t, err, ErrNoAvailableNode)
	})

	t.Run("Weighted", func(t *testing.T) {
		w := NewWeighted[Node]([]Node{nA, nB, nC}, []int{10, 50, 10})
		allow := func(n Node) bool { return n.ID() != "B" }
		for range 20 {
			got, err := w.SelectIf(allow)
			assert.NoError(t, err)
			assert.NotEqual(t, "B", got.ID())
		}
		_, err := w.SelectIf(func(Node) bool { return false })
		assert.ErrorIs(t, err, ErrNoAvailableNode)
	})

	t.Run("Random", func(t *testing.T) {
		r := NewRandom[Node]([]Node{nA, nB})
		for range 15 {
			got, err := r.SelectIf(func(n Node) bool { return n.ID() == "B" })
			assert.NoError(t, err)
			assert.Equal(t, "B", got.ID())
		}
		_, err := r.SelectIf(func(Node) bool { return false })
		assert.ErrorIs(t, err, ErrNoAvailableNode)
	})

	t.Run("Failover", func(t *testing.T) {
		f := NewFailover[Node]([]Node{nA, nB, nC})
		f.ReportFailure(nA)
		got, err := f.SelectIf(func(n Node) bool { return n.ID() != "B" })
		assert.NoError(t, err)
		assert.Equal(t, "C", got.ID())

		// 仅剩已标记 failed 的 nA 满足 allow 时仍可回退尝试
		got, err = f.SelectIf(func(n Node) bool { return n.ID() == "A" })
		assert.NoError(t, err)
		assert.Equal(t, "A", got.ID())

		_, err = f.SelectIf(func(Node) bool { return false })
		assert.ErrorIs(t, err, ErrNoAvailableNode)
	})
}
