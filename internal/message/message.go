package message

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/raulaguila/opcode/internal/db"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/logging"
	"github.com/raulaguila/opcode/internal/pubsub"
)

type CreateMessageParams struct {
	Role  MessageRole
	Parts []ContentPart
	Model models.ModelID
}

type Service interface {
	pubsub.Subscriber[Message]
	Create(ctx context.Context, sessionID string, params CreateMessageParams) (Message, error)
	Update(ctx context.Context, message Message) error
	Get(ctx context.Context, id string) (Message, error)
	List(ctx context.Context, sessionID string) ([]Message, error)
	Delete(ctx context.Context, id string) error
}

type service struct {
	*pubsub.Broker[Message]
	q          db.Querier
	index      *SearchIndexer
	generation atomic.Uint64
	streamMu   sync.RWMutex
	streams    map[string]Message
}

func NewService(q db.Querier, options ...func(*service)) Service {
	s := &service{
		Broker: pubsub.NewBroker[Message](),
		q:      q,
	}
	for _, option := range options {
		option(s)
	}
	return s
}

func (s *service) Delete(ctx context.Context, id string) error {
	message, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	err = s.q.DeleteMessage(ctx, message.ID)
	if err != nil {
		return err
	}
	s.forgetStream(message.ID)
	if s.index != nil {
		if err := s.index.store.Remove(ctx, "message:"+id); err != nil {
			logging.Warn("Deleted message search projection could not be removed", "error_kind", fmt.Sprintf("%T", err))
		}
	}
	s.Publish(pubsub.DeletedEvent, snapshotMessage(message))
	return nil
}

func (s *service) Create(ctx context.Context, sessionID string, params CreateMessageParams) (Message, error) {
	if params.Role != Assistant {
		params.Parts = append(params.Parts, Finish{
			Reason: "stop",
		})
	}
	partsJSON, err := marshallParts(params.Parts)
	if err != nil {
		return Message{}, err
	}
	dbMessage, err := s.q.CreateMessage(ctx, db.CreateMessageParams{
		ID:        uuid.New().String(),
		SessionID: sessionID,
		Role:      string(params.Role),
		Parts:     string(partsJSON),
		Model:     sql.NullString{String: string(params.Model), Valid: true},
	})
	if err != nil {
		return Message{}, err
	}
	s.generation.Add(1)
	message, err := s.fromDBItem(dbMessage)
	if err != nil {
		return Message{}, err
	}
	s.projectMessage(ctx, message)
	s.Publish(pubsub.CreatedEvent, snapshotMessage(message))
	return message, nil
}

func (s *service) Update(ctx context.Context, message Message) error {
	parts, err := marshallParts(message.Parts)
	if err != nil {
		return err
	}
	finishedAt := sql.NullInt64{}
	if f := message.FinishPart(); f != nil {
		finishedAt.Int64 = f.Time
		finishedAt.Valid = true
	}
	err = s.q.UpdateMessage(ctx, db.UpdateMessageParams{
		ID:         message.ID,
		Parts:      string(parts),
		FinishedAt: finishedAt,
	})
	if err != nil {
		return err
	}
	s.forgetStream(message.ID)
	message.UpdatedAt = time.Now().Unix()
	s.projectMessage(ctx, message)
	s.Publish(pubsub.UpdatedEvent, snapshotMessage(message))
	return nil
}

// Published messages outlive the call: the streaming worker continues mutating
// its own parts while the UI consumes earlier events on another goroutine.
func snapshotMessage(msg Message) Message {
	msg.Parts = slices.Clone(msg.Parts)
	for i, part := range msg.Parts {
		switch value := part.(type) {
		case BinaryContent:
			value.Data = slices.Clone(value.Data)
			msg.Parts[i] = value
		case Finish:
			if value.ProviderState != nil {
				state := *value.ProviderState
				state.Data = slices.Clone(state.Data)
				value.ProviderState = &state
			}
			msg.Parts[i] = value
		}
	}
	return msg
}

func (s *service) Get(ctx context.Context, id string) (Message, error) {
	dbMessage, err := s.q.GetMessage(ctx, id)
	if err != nil {
		return Message{}, err
	}
	msg, err := s.fromDBItem(dbMessage)
	if err != nil {
		return Message{}, err
	}
	return s.liveMessage(msg), nil
}

func (s *service) List(ctx context.Context, sessionID string) ([]Message, error) {
	return s.decodeHistory(s.q.ListMessagesBySession(ctx, sessionID))
}

// ListFrom includes the summary itself and preserves attachments and provider state.
func (s *service) ListFrom(ctx context.Context, sessionID, summary string) ([]Message, error) {
	q, ok := s.q.(interface {
		ListMessagesFrom(context.Context, string, string) ([]db.Message, error)
	})
	if !ok || summary == "" {
		return s.List(ctx, sessionID)
	}
	return s.decodeHistory(q.ListMessagesFrom(ctx, sessionID, summary))
}
func (s *service) decodeHistory(dbMessages []db.Message, err error) ([]Message, error) {
	if err != nil {
		return nil, err
	}
	messages := make([]Message, len(dbMessages))
	for i, dbMessage := range dbMessages {
		messages[i], err = s.fromDBItem(dbMessage)
		if err != nil {
			return nil, err
		}
		messages[i] = s.liveMessage(messages[i])
	}
	return messages, nil
}

func (s *service) fromDBItem(item db.Message) (Message, error) {
	parts, err := unmarshallParts([]byte(item.Parts))
	if err != nil {
		return Message{}, err
	}
	return Message{
		ID:        item.ID,
		SessionID: item.SessionID,
		Role:      MessageRole(item.Role),
		Parts:     parts,
		Model:     models.ModelID(item.Model.String),
		CreatedAt: item.CreatedAt,
		UpdatedAt: item.UpdatedAt,
	}, nil
}

type partType string

const (
	reasoningType  partType = "reasoning"
	textType       partType = "text"
	imageURLType   partType = "image_url"
	binaryType     partType = "binary"
	toolCallType   partType = "tool_call"
	toolResultType partType = "tool_result"
	finishType     partType = "finish"
)

type partWrapper struct {
	Type partType    `json:"type"`
	Data ContentPart `json:"data"`
}

func marshallParts(parts []ContentPart) ([]byte, error) {
	wrappedParts := make([]partWrapper, len(parts))

	for i, part := range parts {
		var typ partType

		switch part.(type) {
		case ReasoningContent:
			typ = reasoningType
		case TextContent:
			typ = textType
		case ImageURLContent:
			typ = imageURLType
		case BinaryContent:
			typ = binaryType
		case ToolCall:
			typ = toolCallType
		case ToolResult:
			typ = toolResultType
		case Finish:
			typ = finishType
		default:
			return nil, fmt.Errorf("unknown part type: %T", part)
		}

		wrappedParts[i] = partWrapper{
			Type: typ,
			Data: part,
		}
	}
	return json.Marshal(wrappedParts)
}

func unmarshallParts(data []byte) ([]ContentPart, error) {
	// Decode the envelopes together so each data field is copied only once.
	var wrappers []struct {
		Type partType        `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &wrappers); err != nil {
		return nil, err
	}
	parts := make([]ContentPart, 0, len(wrappers))
	for _, wrapper := range wrappers {
		part, err := unmarshalPart(wrapper.Type, wrapper.Data)
		if err != nil {
			return nil, err
		}
		if part != nil {
			parts = append(parts, part)
		}
	}

	return parts, nil
}

func unmarshalPart(kind partType, data json.RawMessage) (ContentPart, error) {
	switch kind {
	case reasoningType:
		return decodePart[ReasoningContent](data)
	case textType:
		return decodePart[TextContent](data)
	case imageURLType:
		// Preserve historical image-URL decoding without adding it to stored parts.
		_, err := decodePart[ImageURLContent](data)
		return nil, err
	case binaryType:
		return decodePart[BinaryContent](data)
	case toolCallType:
		return decodePart[ToolCall](data)
	case toolResultType:
		return decodePart[ToolResult](data)
	case finishType:
		return decodePart[Finish](data)
	default:
		return nil, fmt.Errorf("unknown part type: %s", kind)
	}
}

func decodePart[T ContentPart](data json.RawMessage) (ContentPart, error) {
	var part T
	if err := json.Unmarshal(data, &part); err != nil {
		return nil, err
	}
	return part, nil
}
