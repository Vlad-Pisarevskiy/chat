package config

import (
	"log"
	"os"
	"strings"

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

func SmtpPort() string {
	if port := os.Getenv("SMTP_PORT"); port != "" {
		return port
	}
	return "1025"
}

func GRPCPort() string {
	if port := os.Getenv("GRPC_PORT"); port != "" {
		return port
	}
	return "50053"
}

func ChatGRPCAddress() string {
	if address := os.Getenv("CHAT_GRPC_ADDR"); address != "" {
		return address
	}
	return "localhost:50052"
}

func AuthGRPCAddress() string {
	if address := os.Getenv("AUTH_GRPC_ADDR"); address != "" {
		return address
	}
	return "localhost:50051"
}

func SmtpHost() string {
	if host := os.Getenv("SMTP_HOST"); host != "" {
		return host
	}
	return "localhost"
}

func SmtpFrom() string {
	if from := os.Getenv("SMTP_FROM"); from != "" {
		return from
	}
	return "sender@example.com"
}

func KafkaTopic() string {
	if topic := os.Getenv("TOPIC"); topic != "" {
		return topic
	}
	return "notifications"
}

func KafkaBrokers() []string {
	if brokers := os.Getenv("KAFKA_BROKERS"); brokers != "" {
		return strings.Split(brokers, ",")
	}
	return []string{"localhost:9092"}
}

func DBPath() string {
	return os.Getenv("DATABASE_URL")
}
