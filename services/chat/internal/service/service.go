package service

import (
	auth "chatflow/gen/auth_service/v1"
	errors1 "chatflow/services/chat/internal/app-errors"
	"chatflow/services/chat/internal/kafka"
	"chatflow/services/chat/internal/model"
	"chatflow/services/chat/internal/protocol"
	"chatflow/services/chat/internal/repository/postgres"
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const nullID = 0

type Service struct {
	users  auth.UserServiceClient
	tokens auth.TokenServiceClient
	db     *postgres.Repository
	kafka  *kafka.Client
}

func New(repo *postgres.Repository, conn grpc.ClientConnInterface, kafka *kafka.Client) *Service {
	users := auth.NewUserServiceClient(conn)
	tokens := auth.NewTokenServiceClient(conn)

	return &Service{
		db:     repo,
		users:  users,
		tokens: tokens,
		kafka:  kafka,
	}
}

func (s *Service) CheckToken(ctx context.Context, token string) (int, error) {

	resp, err := s.tokens.CheckToken(ctx, &auth.TokenRequest{Token: token})
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			return nullID, errors1.ErrInvalidToken
		}
		return nullID, err
	}

	return int(resp.UserID), nil
}

func (s *Service) CreateGroup(ctx context.Context, group GroupCreate) (*CreatedGroup, error) {

	group.Name = strings.TrimSpace(group.Name)
	if err := verifyName(group.Name); err != nil {
		return nil, err
	}

	// Себя фронт в список не кладёт, но если id всё же пришёл, это не ошибка:
	// создатель добавляется ниже в любом случае. Дубли тоже не ошибка.
	members := slices.DeleteFunc(slices.Clone(group.Members), func(id int) bool {
		return id == group.OwnerID
	})
	slices.Sort(members)
	members = slices.Compact(members)

	if len(members) == nullLength {
		return nil, errors1.ErrNoMembers
	}

	members = append(members, group.OwnerID)
	for _, memberID := range members {
		if _, err := s.FindUserByID(ctx, memberID); err != nil {
			if errors.Is(err, errors1.ErrUserDoesntExist) {
				return nil, errors1.ErrUnknownMembers
			}
			return nil, err
		}
	}

	chatID, err := s.db.CreateGroup(ctx, group.Name, members)
	if err != nil {
		return nil, err
	}

	return &CreatedGroup{ChatID: chatID, Name: group.Name, Members: members}, nil
}

// CreateChannel создаёт канал и возвращает его id и название после trim.
func (s *Service) CreateChannel(ctx context.Context, ownerID int, channel ChannelCreates) (int, string, error) {

	channel.Name = strings.TrimSpace(channel.Name)
	if err := verifyName(channel.Name); err != nil {
		return nullID, emptyName, err
	}

	if channel.Description != nil {
		description := strings.TrimSpace(*channel.Description)
		if err := verifyChannelDescription(description); err != nil {
			return nullID, emptyName, err
		}

		// Пустое описание — то же, что его отсутствие: у «нет описания» в базе
		// одно представление, NULL.
		channel.Description = &description
		if description == emptyName {
			channel.Description = nil
		}
	}

	if channel.Handle != nil {
		if err := verifyChannelHandle(*channel.Handle); err != nil {
			return nullID, emptyName, err
		}

		chatID, err := s.db.CreatePublicChannel(ctx, ownerID, channel.Name, channel.Description, *channel.Handle)
		return chatID, channel.Name, err
	}

	chatID, err := s.db.CreatePrivateChannel(ctx, ownerID, channel.Name, channel.Description)
	return chatID, channel.Name, err
}

func (s *Service) JoinChannel(ctx context.Context, join JoinChannel) (*model.ChannelFromDB, error) {

	return s.db.JoinChannel(ctx, join.UserID, join.ChannelID)
}

// DeleteChat удаляет личный чат у обоих и возвращает id его участников.
func (s *Service) DeleteChat(ctx context.Context, delete ChatDelete) ([]int, error) {

	return s.db.DeleteChat(ctx, delete.ChatID, delete.UserID)
}

// DeleteMessage удаляет сообщение и возвращает id участников чата: им сервер
// разошлёт message_deleted.
func (s *Service) DeleteMessage(ctx context.Context, delete MessageDelete) ([]int, error) {

	if delete.MessageID <= nullID {
		return nil, errors1.ErrBadMessageID
	}

	return s.db.DeleteMessage(ctx, delete.UserID, delete.MessageID, delete.ChatID)
}

func (s *Service) GetGroups(ctx context.Context, userID int) ([]model.GroupFromDB, error) {

	return s.db.GetGroups(ctx, userID)
}

func (s *Service) GetChannels(ctx context.Context, userID int) ([]model.ChannelFromDB, error) {

	return s.db.GetChannels(ctx, userID)
}

func (s *Service) FindUserByID(ctx context.Context, id int) (*auth.UserByIDResponse, error) {

	user, err := s.users.UserByID(ctx, &auth.UserByIDRequest{Id: int64(id)})
	if status.Code(err) == codes.NotFound {
		return nil, errors1.ErrUserDoesntExist
	}
	return user, err
}

func (s *Service) GetUsersExcept(ctx context.Context, id int) ([]*model.UserFromAuth, error) {

	rpcUsers, err := s.users.UsersExcept(ctx, &auth.UserIDRequest{Id: int32(id)})
	if err != nil {
		return nil, err
	}

	users := make([]*model.UserFromAuth, 0, len(rpcUsers.Users))

	for _, user := range rpcUsers.Users {

		u := model.UserFromAuth{
			ID:    int(user.Id),
			Name:  user.Name,
			Login: user.Login,
		}

		users = append(users, &u)
	}

	return users, nil
}

func (s *Service) ClearChat(ctx context.Context, chatID, userID int) (int, error) {

	return s.db.ClearChat(ctx, chatID, userID)
}

// GetOrCreateChat возвращает личный чат пары и сообщает, создан ли он сейчас.
func (s *Service) GetOrCreateChat(ctx context.Context, peerID, sender int) (int, bool, error) {

	if _, err := s.FindUserByID(ctx, peerID); err != nil {
		return nullID, false, err
	}
	return s.db.GetOrCreateDirect(ctx, sender, peerID)
}

func (s *Service) FindChat(ctx context.Context, userID, peerID int) (int, bool, error) {

	return s.db.FindDirect(ctx, userID, peerID)
}

// PrepareSend проверяет кадр send целиком до того, как что-то создано: личный
// чат по peer_id не должен появляться ради сообщения, которое не сохранится.
// Возвращает кадр с обрезанным body и client_msg_id в каноническом виде.
func (s *Service) PrepareSend(send protocol.Send, senderID int) (protocol.Send, error) {

	send, err := prepareTarget(send, senderID)
	if err != nil {
		return send, err
	}

	send.Body = strings.TrimSpace(send.Body)
	if send.Body == emptyBody {
		return send, errors1.ErrEmptyBody
	}

	if err = verifyBodyLength(send.Body); err != nil {
		return send, err
	}

	return send, nil
}

// prepareTarget проверяет client_msg_id и адресата: ровно одно из chat_id и
// peer_id, не я сам. Общее для текста и картинок.
func prepareTarget(send protocol.Send, senderID int) (protocol.Send, error) {

	id, err := uuid.Parse(send.ClientMsgID)
	if err != nil {
		return send, errors1.ErrInvalidClientMsgID
	}
	send.ClientMsgID = id.String()

	if (send.ChatID == nullID) == (send.PeerID == nullID) {
		return send, errors1.ErrChatOrPeer
	}

	if send.PeerID == senderID {
		return send, errors1.ErrPeerIsSelf
	}

	return send, nil
}

// PrepareImage проверяет запрос на отправку картинки до того, как что-то
// создано, как PrepareSend. Подпись может быть пустой, лимит длины у неё общий
// с текстом. Возвращает запрос с обрезанной подписью и картинку с форматом,
// который определён по содержимому файла.
func (s *Service) PrepareImage(send protocol.Send, senderID int, data []byte) (protocol.Send, model.Image, error) {

	send, err := prepareTarget(send, senderID)
	if err != nil {
		return send, model.Image{}, err
	}

	send.Body = strings.TrimSpace(send.Body)
	if err = verifyBodyLength(send.Body); err != nil {
		return send, model.Image{}, err
	}

	image, err := checkImage(data)

	return send, image, err
}

func (s *Service) SendMessage(ctx context.Context, message protocol.Send, from int) (*SentMessage, error) {

	msg, recipients, duplicate, err := s.db.SendMessage(ctx, message, from)
	if err != nil {
		return nil, err
	}

	if !duplicate {
		s.publishNotification(ctx, msg, recipients)
	}
	return &SentMessage{Message: msg, Recipients: recipients, Duplicate: duplicate}, nil
}

func (s *Service) publishNotification(ctx context.Context, msg *protocol.Message, recipients []int) {
	if s.kafka == nil {
		return
	}
	notifyRecipients := make([]int, 0, len(recipients))
	for _, recipient := range recipients {
		if recipient != msg.SenderID {
			notifyRecipients = append(notifyRecipients, recipient)
		}
	}
	if len(notifyRecipients) == 0 {
		return
	}

	ctx = context.WithoutCancel(ctx)
	userCtx, cancel := context.WithTimeout(ctx, time.Second)
	resp, err := s.users.UserByID(userCtx, &auth.UserByIDRequest{Id: int64(msg.SenderID)})
	cancel()
	title := resp.GetName()
	if err != nil || title == "" {
		title = "Новое сообщение"
	}
	preview := []rune(msg.Body)
	if len(preview) > maxCharsPerNotify {
		preview = preview[:maxCharsPerNotify]
	}
	if len(preview) == 0 && msg.ImageID != 0 {
		preview = []rune("Изображение")
	}
	notify := kafka.Notification{
		MessageID:     msg.Id,
		ChatID:        msg.ChatID,
		SenderID:      msg.SenderID,
		RecipientsIDs: notifyRecipients,
		Title:         title,
		Preview:       string(preview),
	}

	if err = s.kafka.Send(ctx, notify); err != nil {
		log.Println(err)
	}
}

// SendImage сохраняет сообщение с картинкой. Результат устроен как у SendMessage.
func (s *Service) SendImage(ctx context.Context, message protocol.Send, image model.Image, from int) (*SentMessage, error) {

	msg, recipients, duplicate, err := s.db.SendImage(ctx, message, image, from)
	if err != nil {
		return nil, err
	}

	if !duplicate {
		s.publishNotification(ctx, msg, recipients)
	}
	return &SentMessage{Message: msg, Recipients: recipients, Duplicate: duplicate}, nil
}

// GetImage отдаёт картинку, если пользователь вправе её смотреть.
func (s *Service) GetImage(ctx context.Context, imageID, userID int) (*model.Image, error) {

	return s.db.GetImage(ctx, imageID, userID)
}

func (s *Service) GetChannel(ctx context.Context, handle string) (*model.ChannelFromDB, error) {

	return s.db.GetChannel(ctx, handle)
}

// LoadMessages отдаёт пачку истории: limit сообщений с id меньше before,
// ближайших к нему. before == nil — самые свежие.
func (s *Service) LoadMessages(ctx context.Context, chatID, from, limit int, before *int) ([]protocol.Message, error) {

	if err := verifyHistoryLimit(limit); err != nil {
		return nil, err
	}

	return s.db.LoadMessages(ctx, chatID, from, limit, before)
}
