package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

const (
	// DefaultTopicTranscriptLimit mirrors the baseline zod default.
	DefaultTopicTranscriptLimit = 50
	// MaxTopicTranscriptLimit mirrors the baseline zod maximum.
	MaxTopicTranscriptLimit = 500
	// TopicContextMessageLimit is the baseline "last 30 non-empty messages".
	TopicContextMessageLimit = 30
)

// TopicReadOptions configures a TopicReadService scope.
type TopicReadOptions struct {
	UserID      string
	WorkspaceID *string
	// AccessGuard applies workspace resource permissions and restricted
	// knowledge base guards. Nil keeps the legacy scoped-store-only behavior
	// (used by unit tests and personal-only callers).
	AccessGuard TopicAccessGuard
}

// TopicTranscriptInput mirrors topicTranscriptInput in the baseline router.
type TopicTranscriptInput struct {
	IncludeMessages bool
	Limit           int
	Offset          int
}

// TopicTranscriptResult is a topic and one page of its transcript.
type TopicTranscriptResult struct {
	Topic *store.TopicRecord
	Items []store.TranscriptMessage
	Total *int64
}

// TopicContextResult mirrors TopicReferenceService.getTopicContext output.
type TopicContextResult struct {
	Content string
	Success bool
}

// TopicReadService owns the topic transcript, topic context and
// operation-token transcript reads.
type TopicReadService struct {
	repo        TopicReadRepository
	userID      string
	workspaceID string
	accessGuard TopicAccessGuard
}

// NewTopicReadService builds a service over the injected repository.
func NewTopicReadService(repo TopicReadRepository, opts TopicReadOptions) *TopicReadService {
	workspaceID := ""
	if opts.WorkspaceID != nil {
		workspaceID = strings.TrimSpace(*opts.WorkspaceID)
	}
	return &TopicReadService{
		repo:        repo,
		userID:      opts.UserID,
		workspaceID: workspaceID,
		accessGuard: opts.AccessGuard,
	}
}

func (s *TopicReadService) repository() (TopicReadRepository, error) {
	if s == nil || s.repo == nil {
		return nil, store.ErrNilDB
	}
	return s.repo, nil
}

// ValidateTopicTranscriptInput applies the baseline zod defaults and bounds.
func ValidateTopicTranscriptInput(input TopicTranscriptInput) (TopicTranscriptInput, error) {
	if input.Limit == 0 {
		input.Limit = DefaultTopicTranscriptLimit
	}
	if input.Limit < 1 || input.Limit > MaxTopicTranscriptLimit {
		return input, &invalidTopicInputError{detail: "limit must be between 1 and 500"}
	}
	if input.Offset < 0 {
		return input, &invalidTopicInputError{detail: "offset must be non-negative"}
	}
	return input, nil
}

// GetTopicTranscript mirrors readTopicTranscript for an authenticated caller.
func (s *TopicReadService) GetTopicTranscript(
	ctx context.Context,
	topicID string,
	input TopicTranscriptInput,
) (*TopicTranscriptResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	input, err = ValidateTopicTranscriptInput(input)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidTopicInput("topic id is required")
	}
	topic, err := repo.FindViewableTopic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if topic == nil {
		return nil, ErrTopicNotFound
	}
	if !input.IncludeMessages {
		return &TopicTranscriptResult{
			Topic: topic,
			Items: []store.TranscriptMessage{},
		}, nil
	}
	transcript, err := repo.QueryTopicTranscript(ctx, topicID, input.Limit, input.Offset)
	if err != nil {
		return nil, err
	}
	total := transcript.Total
	items := transcript.Items
	if items == nil {
		items = []store.TranscriptMessage{}
	}
	return &TopicTranscriptResult{Topic: topic, Items: items, Total: &total}, nil
}

// GetTopicContext mirrors TopicReferenceService.getTopicContext.
func (s *TopicReadService) GetTopicContext(
	ctx context.Context,
	topicID string,
) (TopicContextResult, error) {
	repo, err := s.repository()
	if err != nil {
		return TopicContextResult{}, err
	}
	if strings.TrimSpace(topicID) == "" {
		return TopicContextResult{Content: "topicId is required", Success: false}, nil
	}
	topic, err := repo.FindViewableTopic(ctx, topicID)
	if err != nil {
		return TopicContextResult{}, err
	}
	if topic != nil && s.accessGuard != nil {
		allowed, guardErr := s.accessGuard.CanViewTopic(ctx, topic)
		if guardErr != nil {
			return TopicContextResult{}, guardErr
		}
		if !allowed {
			topic = nil
		}
	}
	if topic == nil {
		return TopicContextResult{
			Content: "Topic not found: " + topicID,
			Success: false,
		}, nil
	}
	if s.accessGuard != nil {
		if reader, ok := repo.(TopicContentIDReader); ok {
			ids, idsErr := reader.QueryTopicContentIDs(ctx, topicID)
			if idsErr != nil {
				return TopicContextResult{}, idsErr
			}
			if len(ids) > 0 {
				if contentErr := s.accessGuard.AssertContentsAllowed(ctx, ids); contentErr != nil {
					return TopicContextResult{}, contentErr
				}
			}
		}
	}
	title := "Untitled"
	if topic.Title != nil && *topic.Title != "" {
		title = *topic.Title
	}
	if topic.HistorySummary != nil && *topic.HistorySummary != "" {
		return TopicContextResult{
			Content: "# Topic: " + title + "\n\n## Summary\n" + *topic.HistorySummary,
			Success: true,
		}, nil
	}
	messages, err := repo.QueryTopicMessagesForContext(ctx, topicID)
	if err != nil {
		return TopicContextResult{}, err
	}
	lines := []string{"# Topic: " + title, "", "## Recent Messages", ""}
	if len(messages) > TopicContextMessageLimit {
		messages = messages[len(messages)-TopicContextMessageLimit:]
	}
	for _, message := range messages {
		role := message.Role
		switch role {
		case "user":
			role = "User"
		case "assistant":
			role = "Assistant"
		}
		content := ""
		if message.Content != nil {
			content = strings.TrimSpace(*message.Content)
		}
		if content == "" {
			continue
		}
		lines = append(lines, "**"+role+"**: "+content, "")
	}
	return TopicContextResult{Content: strings.Join(lines, "\n"), Success: true}, nil
}

// GetTopicTranscriptOperation mirrors topic.getTopicTranscriptOperation: the
// verified internal operation token may read its own conversation and topic
// ids named in its user messages; every other id is refused before lookup.
func (s *TopicReadService) GetTopicTranscriptOperation(
	ctx context.Context,
	operationID string,
	topicID string,
	input TopicTranscriptInput,
) (*TopicTranscriptResult, error) {
	repo, err := s.repository()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(operationID) == "" {
		return nil, ErrOperationNotFound
	}
	if strings.TrimSpace(topicID) == "" {
		return nil, invalidTopicInput("topic id is required")
	}
	operation, err := repo.FindAgentOperation(ctx, operationID)
	if err != nil {
		return nil, err
	}
	if operation == nil {
		return nil, ErrOperationNotFound
	}
	operationWorkspace := ""
	if operation.WorkspaceID != nil {
		operationWorkspace = strings.TrimSpace(*operation.WorkspaceID)
	}
	if operation.UserID != s.userID || operationWorkspace != s.workspaceID {
		return nil, ErrOperationNotOwner
	}
	if operation.Status != "running" {
		return nil, ErrOperationInactive
	}
	conversationTopicID := ""
	if operation.TopicID != nil {
		conversationTopicID = *operation.TopicID
	}
	if conversationTopicID == "" {
		return nil, ErrOperationForbidden
	}
	if conversationTopicID != topicID {
		named, err := repo.IsNamedInConversation(ctx, conversationTopicID, topicID)
		if err != nil {
			return nil, err
		}
		if !named {
			return nil, ErrOperationForbidden
		}
	}
	return s.GetTopicTranscript(ctx, topicID, input)
}

// ParseTopicTranscriptInput converts proto-style optional request fields,
// applying baseline defaults (includeMessages=true, limit=50, offset=0).
func ParseTopicTranscriptInput(
	includeMessages *bool,
	limit *int32,
	offset *int32,
) (TopicTranscriptInput, error) {
	input := TopicTranscriptInput{
		IncludeMessages: true,
		Limit:           DefaultTopicTranscriptLimit,
		Offset:          0,
	}
	if includeMessages != nil {
		input.IncludeMessages = *includeMessages
	}
	if limit != nil {
		if *limit < 1 || *limit > MaxTopicTranscriptLimit {
			return input, &invalidTopicInputError{
				detail: "limit must be between 1 and " + strconv.Itoa(MaxTopicTranscriptLimit),
			}
		}
		input.Limit = int(*limit)
	}
	if offset != nil {
		if *offset < 0 {
			return input, &invalidTopicInputError{detail: "offset must be non-negative"}
		}
		input.Offset = int(*offset)
	}
	return input, nil
}
