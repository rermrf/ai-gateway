package lifecycle

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDrainRejectsNewRegistrationsAfterBegin(t *testing.T) {
	drain := NewDrain()
	var closed atomic.Int32
	unregister, accepted := drain.Register(func() { closed.Add(1) })
	require.True(t, accepted)
	require.False(t, drain.IsDraining())

	drain.Begin()
	require.True(t, drain.IsDraining())
	require.EqualValues(t, 1, closed.Load())
	unregister()

	var rejected atomic.Int32
	_, accepted = drain.Register(func() { rejected.Add(1) })
	require.False(t, accepted)
	require.EqualValues(t, 1, rejected.Load())
}

func TestDrainBeginIsIdempotent(t *testing.T) {
	drain := NewDrain()
	var closed atomic.Int32
	_, accepted := drain.Register(func() { closed.Add(1) })
	require.True(t, accepted)

	drain.Begin()
	drain.Begin()
	require.EqualValues(t, 1, closed.Load())
}
