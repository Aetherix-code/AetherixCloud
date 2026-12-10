package api

import (
	"context"
	"fmt"
	"math"
	"sort"

	"connectrpc.com/connect"
	v1 "github.com/aetherix/aetherixcloud/gen/aetherix/v1"
	"github.com/aetherix/aetherixcloud/internal/store"
)

// canvasPos is the stored representation of a service node position.
type canvasPos struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

const maxCanvasPositions = 2000

func canvasPositions(m map[string]canvasPos) []*v1.CanvasPosition {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*v1.CanvasPosition, 0, len(ids))
	for _, id := range ids {
		out = append(out, &v1.CanvasPosition{ServiceId: id, X: m[id].X, Y: m[id].Y})
	}
	return out
}

func (s *projectSvc) GetProjectCanvas(ctx context.Context, req *connect.Request[v1.GetProjectCanvasRequest]) (*connect.Response[v1.GetProjectCanvasResponse], error) {
	p, err := s.project(ctx, req.Msg.Project)
	if err != nil {
		return nil, err
	}
	positions, err := store.GetJSON[map[string]canvasPos](ctx, s.Store, store.TableCanvasLayouts, p.Id)
	if err != nil {
		if store.IsNotFound(err) {
			return connect.NewResponse(&v1.GetProjectCanvasResponse{ProjectId: p.Id}), nil
		}
		return nil, internalErr(err)
	}
	return connect.NewResponse(&v1.GetProjectCanvasResponse{ProjectId: p.Id, Positions: canvasPositions(*positions)}), nil
}

func (s *projectSvc) UpdateProjectCanvas(ctx context.Context, req *connect.Request[v1.UpdateProjectCanvasRequest]) (*connect.Response[v1.UpdateProjectCanvasResponse], error) {
	p, err := s.project(ctx, req.Msg.Project)
	if err != nil {
		return nil, err
	}
	if len(req.Msg.Positions) > maxCanvasPositions {
		return nil, errInvalid("too many canvas positions (max %d)", maxCanvasPositions)
	}
	positions := make(map[string]canvasPos, len(req.Msg.Positions))
	for _, pos := range req.Msg.Positions {
		if pos.GetServiceId() == "" {
			return nil, errInvalid("canvas position service_id is required")
		}
		if math.IsNaN(pos.GetX()) || math.IsNaN(pos.GetY()) || math.IsInf(pos.GetX(), 0) || math.IsInf(pos.GetY(), 0) ||
			math.Abs(pos.GetX()) > 1e6 || math.Abs(pos.GetY()) > 1e6 {
			return nil, errInvalid("invalid canvas position for %s", pos.GetServiceId())
		}
		positions[pos.GetServiceId()] = canvasPos{X: pos.GetX(), Y: pos.GetY()}
	}
	if err := store.PutJSON(ctx, s.Store, store.TableCanvasLayouts, p.Id, nil, positions); err != nil {
		return nil, internalErr(fmt.Errorf("save canvas layout: %w", err))
	}
	return connect.NewResponse(&v1.UpdateProjectCanvasResponse{ProjectId: p.Id, Positions: canvasPositions(positions)}), nil
}
