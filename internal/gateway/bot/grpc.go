package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	gatewayv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/gateway/v1"
)

// GRPCInboundSink delivers parsed inbound messages to lobe-core over the
// internal gRPC BotInboundService contract.
type GRPCInboundSink struct {
	Client gatewayv1.BotInboundServiceClient
}

// DeliverInbound implements InboundSink.
func (s *GRPCInboundSink) DeliverInbound(ctx context.Context, msg InboundMessage) (string, error) {
	if s == nil || s.Client == nil {
		return "", fmt.Errorf("%w: bot inbound gRPC client is not configured", ErrSendFailed)
	}
	req := &gatewayv1.DeliverInboundRequest{
		Platform:        msg.Platform,
		ApplicationId:   msg.ApplicationID,
		TenantId:        msg.TenantID,
		MessageId:       msg.MessageID,
		ChatId:          msg.ChatID,
		ThreadId:        msg.ThreadID,
		UserId:          msg.UserID,
		UserName:        msg.UserName,
		Text:            msg.Text,
		IsDirect:        msg.IsDirect,
		MentionsBot:     msg.MentionsBot,
		TimestampUnixMs: msg.Timestamp.UnixMilli(),
		RawJson:         string(msg.Raw),
	}
	if len(msg.Attachments) > 0 {
		req.Attachments = make([]*gatewayv1.BotAttachment, 0, len(msg.Attachments))
		for _, attachment := range msg.Attachments {
			req.Attachments = append(req.Attachments, &gatewayv1.BotAttachment{
				Type:       attachment.Type,
				Name:       attachment.Name,
				MimeType:   attachment.MIMEType,
				DataBase64: attachment.DataBase64,
				FetchUrl:   attachment.FetchURL,
				Size:       attachment.Size,
			})
		}
	}
	resp, err := s.Client.DeliverInbound(ctx, req)
	if err != nil {
		return "", err
	}
	if resp == nil || !resp.GetAccepted() {
		return "", fmt.Errorf("%w: lobe-core rejected the inbound message", ErrSendFailed)
	}
	return resp.GetOperationId(), nil
}

// GRPCService implements Gatewayv1.BotGatewayServiceServer so lobe-core can
// route replies and stream updates through the owning adapter.
type GRPCService struct {
	gatewayv1.UnimplementedBotGatewayServiceServer
	Manager *Manager
}

// NewGRPCService creates the bot gateway gRPC service.
func NewGRPCService(manager *Manager) *GRPCService {
	return &GRPCService{Manager: manager}
}

func (s *GRPCService) adapter(platform, applicationID string) (Adapter, error) {
	if s == nil || s.Manager == nil {
		return nil, status.Error(codes.Unavailable, "bot gateway is not configured")
	}
	adapter, err := s.Manager.Adapter(platform, applicationID)
	if err != nil {
		if strings.TrimSpace(applicationID) == "" && s.Manager.resolver != nil {
			// Without an explicit application id there is nothing safe to
			// resolve; fail closed.
			return nil, status.Error(codes.NotFound, "bot is not registered")
		}
		return nil, status.Error(codes.NotFound, "bot is not registered")
	}
	return adapter, nil
}

func replyTargetFromProto(target *gatewayv1.BotReplyTarget) ReplyTarget {
	if target == nil {
		return ReplyTarget{}
	}
	return ReplyTarget{
		ChatID:         target.GetChatId(),
		ThreadID:       target.GetThreadId(),
		MessageID:      target.GetMessageId(),
		SessionWebhook: target.GetSessionWebhook(),
	}
}

// SendReply implements BotGatewayService.SendReply.
func (s *GRPCService) SendReply(
	ctx context.Context,
	req *gatewayv1.SendReplyRequest,
) (*gatewayv1.SendReplyResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request is required")
	}
	adapter, err := s.adapter(req.GetPlatform(), req.GetApplicationId())
	if err != nil {
		return nil, err
	}
	reply := Reply{
		Target:  replyTargetFromProto(req.GetTarget()),
		Content: req.GetContent(),
	}
	for _, attachment := range req.GetAttachments() {
		if attachment == nil {
			continue
		}
		reply.Attachments = append(reply.Attachments, Attachment{
			Type:       attachment.GetType(),
			Name:       attachment.GetName(),
			MIMEType:   attachment.GetMimeType(),
			DataBase64: attachment.GetDataBase64(),
			FetchURL:   attachment.GetFetchUrl(),
			Size:       attachment.GetSize(),
		})
	}
	result, err := adapter.SendReply(ctx, reply)
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Unavailable, sanitizeBotError(err))
	}
	if result == nil {
		return nil, status.Error(codes.Internal, "adapter returned an empty result")
	}
	return &gatewayv1.SendReplyResponse{
		MessageId: result.MessageID,
		ChatId:    result.ChatID,
		ThreadId:  result.ThreadID,
		Updated:   result.Updated,
		RawJson:   string(result.Raw),
	}, nil
}

// StreamUpdate implements BotGatewayService.StreamUpdate.
func (s *GRPCService) StreamUpdate(
	ctx context.Context,
	req *gatewayv1.StreamUpdateRequest,
) (*gatewayv1.StreamUpdateResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request is required")
	}
	adapter, err := s.adapter(req.GetPlatform(), req.GetApplicationId())
	if err != nil {
		return nil, err
	}
	result, err := adapter.StreamUpdate(ctx, StreamUpdate{
		Target:    replyTargetFromProto(req.GetTarget()),
		MessageID: req.GetMessageId(),
		Content:   req.GetContent(),
		Delta:     req.GetDelta(),
		Final:     req.GetFinal(),
	})
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
		return nil, status.Error(codes.Unavailable, sanitizeBotError(err))
	}
	if result == nil {
		return nil, status.Error(codes.Internal, "adapter returned an empty result")
	}
	return &gatewayv1.StreamUpdateResponse{
		MessageId: result.MessageID,
		Updated:   result.Updated,
		RawJson:   string(result.Raw),
	}, nil
}

func sanitizeBotError(err error) string {
	if err == nil {
		return ""
	}
	// Platform errors never include secrets in their messages; still bound the
	// string so a noisy upstream payload cannot leak through gRPC status.
	text := err.Error()
	if len(text) > 240 {
		text = text[:240]
	}
	return text
}

var _ = json.Valid
