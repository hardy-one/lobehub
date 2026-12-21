package api

import (
	"database/sql"
	"net/http"

	"connectrpc.com/connect"

	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
)

// ConversationHandler composes the Topic, Message, Thread, TopicShare,
// TopicComment and TopicDocument RPC
// surfaces into the generated ConversationService handler. Each half owns its
// own per-request store construction and actor resolution; this type only
// promotes their methods onto one ConnectRPC service.
type ConversationHandler struct {
	*TopicHandler
	*MessageHandler
	*ThreadHandler
	*TopicShareHandler
	*TopicCommentHandler
	*TopicDocumentHandler
}

var _ conversationv1connect.ConversationServiceHandler = (*ConversationHandler)(nil)

// NewConversationHandler builds a combined handler over the PostgreSQL pool.
func NewConversationHandler(db *sql.DB) *ConversationHandler {
	return &ConversationHandler{
		TopicHandler:         NewTopicHandler(db),
		MessageHandler:       NewMessageHandler(db),
		ThreadHandler:        NewThreadHandler(db),
		TopicShareHandler:    NewTopicShareHandler(db),
		TopicCommentHandler:  NewTopicCommentHandler(db),
		TopicDocumentHandler: NewTopicDocumentHandler(db),
	}
}

// Handler returns the ConnectRPC mount path and HTTP handler for this service.
func (h *ConversationHandler) Handler(opts ...connect.HandlerOption) (string, http.Handler) {
	return conversationv1connect.NewConversationServiceHandler(h, opts...)
}

// Mount registers the service on mux at the generated ConnectRPC path.
func (h *ConversationHandler) Mount(mux *http.ServeMux, opts ...connect.HandlerOption) {
	if h == nil || mux == nil {
		return
	}
	path, handler := h.Handler(opts...)
	mux.Handle(path, handler)
}
