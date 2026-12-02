package worker

import (
	"context"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
)

type Mail struct {
	addr string
	from string
}

func NewMail(addr, from string) *Mail {
	return &Mail{addr: addr, from: from}
}

func (s *Mail) Send(ctx context.Context, recipient, title, preview string) error {
	host, _, err := net.SplitHostPort(s.addr)
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return err
		}
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	if err := client.Mail(s.from); err != nil {
		return err
	}
	if err := client.Rcpt(recipient); err != nil {
		return err
	}
	data, err := client.Data()
	if err != nil {
		return err
	}

	preview = strings.ReplaceAll(preview, "\r\n", "\n")
	preview = strings.ReplaceAll(preview, "\n", "\r\n")
	subject := mime.BEncoding.Encode("UTF-8", "Новое сообщение в Chatflow")
	if _, err := fmt.Fprintf(data, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n%s\r\n", s.from, recipient, subject, title, preview); err != nil {
		return err
	}
	return data.Close()
}
