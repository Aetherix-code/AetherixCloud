package build

import (
	"testing"

	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestResolveImageRetain(t *testing.T) {
	st := store.NewMemory()
	retain, err := ResolveImageRetain(t.Context(), st, 0)
	require.NoError(t, err)
	require.Equal(t, DefaultImageRetain, retain)

	require.NoError(t, PutImageRetainConfig(t.Context(), st, ImageRetainConfig{Retain: 3}))
	retain, err = ResolveImageRetain(t.Context(), st, 0)
	require.NoError(t, err)
	require.Equal(t, 3, retain)

	retain, err = ResolveImageRetain(t.Context(), st, 9)
	require.NoError(t, err)
	require.Equal(t, 9, retain)
}
