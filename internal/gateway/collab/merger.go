package collab

import (
	"context"
	"fmt"

	internalv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/internalv1"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

// CollabRPC is the subset of the WorkerService gRPC client used by the room
// proxy. *workerclient.Client satisfies it.
type CollabRPC interface {
	CreateCollabDocument(ctx context.Context, req *internalv1.CreateCollabDocumentRequest, opts ...workerclient.CallOption) (*internalv1.CreateCollabDocumentResponse, error)
	ApplyCollabUpdates(ctx context.Context, req *internalv1.ApplyCollabUpdatesRequest, opts ...workerclient.CallOption) (*internalv1.ApplyCollabUpdatesResponse, error)
	CompressCollabUpdates(ctx context.Context, req *internalv1.CompressCollabUpdatesRequest, opts ...workerclient.CallOption) (*internalv1.CompressCollabUpdatesResponse, error)
}

// WorkerMerger adapts the internal gRPC WorkerService collab RPCs to the
// Merger port. It performs no yrs/CRDT merging locally.
type WorkerMerger struct {
	rpc CollabRPC
}

// NewWorkerMerger creates the gRPC-backed merger.
func NewWorkerMerger(rpc CollabRPC) (*WorkerMerger, error) {
	if rpc == nil {
		return nil, fmt.Errorf("%w: collab gRPC client is required", ErrMergeFailed)
	}
	return &WorkerMerger{rpc: rpc}, nil
}

// Merge forwards the incremental updates to lobe-collab. An empty room is
// materialized first with CreateCollabDocument (empty Markdown) so the next
// ApplyCollabUpdates call has a valid base document.
func (m *WorkerMerger) Merge(ctx context.Context, req MergeRequest) (MergeResult, error) {
	if m == nil || m.rpc == nil {
		return MergeResult{}, fmt.Errorf("%w: merger is not configured", ErrMergeFailed)
	}
	if len(req.Updates) == 0 {
		return MergeResult{}, fmt.Errorf("%w: no updates supplied", ErrMergeFailed)
	}
	baseSnapshot := req.BaseSnapshot
	baseUpdate := req.BaseUpdate
	baseVector := []byte(nil)
	if len(baseSnapshot) == 0 && len(baseUpdate) == 0 {
		created, err := m.rpc.CreateCollabDocument(ctx, &internalv1.CreateCollabDocumentRequest{
			Source: &internalv1.CreateCollabDocumentRequest_Markdown{Markdown: []byte{}},
		})
		if err != nil {
			return MergeResult{}, fmt.Errorf("%w: bootstrap: %v", ErrMergeFailed, err)
		}
		baseSnapshot = created.GetSnapshot()
		baseUpdate = created.GetStateUpdate()
		baseVector = created.GetStateVector()
	}
	applyReq := &internalv1.ApplyCollabUpdatesRequest{Updates: req.Updates}
	if len(baseSnapshot) > 0 {
		applyReq.Snapshot = baseSnapshot
	} else {
		applyReq.StateUpdate = baseUpdate
	}
	resp, err := m.rpc.ApplyCollabUpdates(ctx, applyReq)
	if err != nil {
		return MergeResult{}, fmt.Errorf("%w: apply updates: %v", ErrMergeFailed, err)
	}
	stateUpdate := resp.GetStateUpdate()
	if len(stateUpdate) == 0 {
		stateUpdate = baseUpdate
	}
	stateVector := resp.GetStateVector()
	if len(stateVector) == 0 {
		stateVector = baseVector
	}
	snapshot := resp.GetSnapshot()
	if len(snapshot) == 0 {
		snapshot = baseSnapshot
	}
	return MergeResult{
		Snapshot:    append([]byte(nil), snapshot...),
		StateUpdate: append([]byte(nil), stateUpdate...),
		StateVector: append([]byte(nil), stateVector...),
		Changed:     resp.GetChanged(),
	}, nil
}
