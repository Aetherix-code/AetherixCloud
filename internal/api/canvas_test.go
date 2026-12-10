package api

import (
	"context"
	"math"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
	"github.com/stretchr/testify/require"
)

func TestProjectCanvasRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	require.NoError(t, store.PutProject(ctx, st, &v1.Project{Id: "p1", Name: "shop"}))
	s := &projectSvc{&server{Deps: Deps{Store: st}}}

	got, err := s.GetProjectCanvas(ctx, connect.NewRequest(&v1.GetProjectCanvasRequest{Project: "p1"}))
	require.NoError(t, err)
	require.Empty(t, got.Msg.Positions)

	_, err = s.UpdateProjectCanvas(ctx, connect.NewRequest(&v1.UpdateProjectCanvasRequest{
		Project: "p1",
		Positions: []*v1.CanvasPosition{
			{ServiceId: "s2", X: 200, Y: 50},
			{ServiceId: "s1", X: 10, Y: 20},
		},
	}))
	require.NoError(t, err)

	got, err = s.GetProjectCanvas(ctx, connect.NewRequest(&v1.GetProjectCanvasRequest{Project: "p1"}))
	require.NoError(t, err)
	require.Len(t, got.Msg.Positions, 2)
	require.Equal(t, "s1", got.Msg.Positions[0].ServiceId)
	require.Equal(t, 10.0, got.Msg.Positions[0].X)
	require.Equal(t, "s2", got.Msg.Positions[1].ServiceId)
	require.Equal(t, 50.0, got.Msg.Positions[1].Y)

	_, err = s.UpdateProjectCanvas(ctx, connect.NewRequest(&v1.UpdateProjectCanvasRequest{
		Project: "p1", Positions: []*v1.CanvasPosition{{ServiceId: "s1", X: math.NaN(), Y: 0}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
