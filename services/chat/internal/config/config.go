package config

import (
	"log"
	"os"

	"github.com/joho/godotenv"
)

func InitConfig() {
	var err error
	if err = godotenv.Load(".env"); err != nil {
		if !os.IsNotExist(err) {
			log.Fatal(err)
		}
	}

	if DBPath() == "" {
		log.Fatal("не задан DATABASE_URL")
	}
}

func Port() string {
	if port := os.Getenv("PORT"); port != "" {
		return port
	}
	return "8001"
}

func AuthGRPCAddress() string {
	if address := os.Getenv("AUTH_GRPC_ADDR"); address != "" {
		return address
	}
	return "localhost:50051"
}

func GRPCPort() string {
	if port := os.Getenv("GRPC_PORT"); port != "" {
		return port
	}
	return "50052"
}

func NotificationsGRPCAddress() string {
	if address := os.Getenv("NOTIFICATIONS_GRPC_ADDR"); address != "" {
		return address
	}
	return "localhost:50053"
}

func Host() string {
	return os.Getenv("HOST")
}

func DBPath() string {
	return os.Getenv("DATABASE_URL")
}

func KafkaPort() string {
	if port := os.Getenv("KAFKA_PORT"); port != "" {
		return port
	}
	return "9092"
}

func KafkaHost() string {
	if host := os.Getenv("KAFKA_HOST"); host != "" {
		return host
	}
	return "localhost"
}

func KafkaTopic() string {
	if topic := os.Getenv("KAFKA_TOPIC"); topic != "" {
		return topic
	}
	return "notifications"
}
