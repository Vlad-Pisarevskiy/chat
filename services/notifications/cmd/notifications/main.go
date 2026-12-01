package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	authserv "chatflow/gen/auth_service/v1"
	notifyserv "chatflow/gen/notify_service/v1"
	conf "chatflow/services/notifications/internal/config"
	"chatflow/services/notifications/internal/repository"
	"chatflow/services/notifications/internal/server"
	"chatflow/services/notifications/internal/service"
	"chatflow/services/notifications/internal/worker"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	conf.InitConfig()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, conf.DBPath())
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	kafkaClient, err := kgo.NewClient(
		kgo.SeedBrokers(conf.KafkaBrokers()...),
		kgo.ConsumeTopics(conf.KafkaTopic()),
		kgo.ConsumerGroup("chatflow-notifications"),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer kafkaClient.CloseAllowingRebalance()

	authConn, err := grpc.NewClient(conf.AuthGRPCAddress(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer authConn.Close()
	chatConn, err := grpc.NewClient(conf.ChatGRPCAddress(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer chatConn.Close()

	outbox := repository.NewOutboxRepo(pool)
	notifications := server.NewServer(service.NewService(repository.NewUnitOfWork(pool)), kafkaClient, outbox)
	mail := worker.NewMail(net.JoinHostPort(conf.SmtpHost(), conf.SmtpPort()), conf.SmtpFrom())
	outboxWorker := worker.NewWorker(outbox, mail, authserv.NewUserServiceClient(authConn), notifyserv.NewNotifyDeliveryServiceClient(chatConn))

	listener, err := net.Listen("tcp", ":"+conf.GRPCPort())
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	grpcServer := grpc.NewServer()
	notifyserv.RegisterNotifyServiceServer(grpcServer, notifications)

	group, runCtx := errgroup.WithContext(ctx)
	stopRPC := context.AfterFunc(runCtx, grpcServer.Stop)
	defer stopRPC()
	group.Go(func() error { return grpcServer.Serve(listener) })
	group.Go(func() error { return notifications.Run(runCtx) })
	group.Go(func() error { return outboxWorker.Run(runCtx) })
	if err := group.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}
