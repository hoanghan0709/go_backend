package account

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strconv"
	"time"
)

type SMTPMailer struct {
	host, port, from, username, password string
}

func SMTPFromEnv() (Mailer, error) {
	host := os.Getenv("SMTP_HOST")
	if host == "" {
		return nil, nil
	}
	m := &SMTPMailer{host: host, port: os.Getenv("SMTP_PORT"), from: os.Getenv("SMTP_FROM"),
		username: os.Getenv("SMTP_USERNAME"), password: os.Getenv("SMTP_PASSWORD")}
	if m.port == "" {
		m.port = "587"
	}
	port, err := strconv.Atoi(m.port)
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid SMTP_PORT")
	}
	from, err := mail.ParseAddress(m.from)
	if err != nil {
		return nil, errors.New("SMTP_FROM must be a valid email address")
	}
	if (m.username == "") != (m.password == "") {
		return nil, errors.New("configure both SMTP_USERNAME and SMTP_PASSWORD")
	}
	m.from = from.Address
	return m, nil
}

func (m *SMTPMailer) Send(ctx context.Context, email, purpose, code string) error {
	recipient, err := mail.ParseAddress(email)
	if err != nil {
		return errMailUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(m.host, m.port))
	if err != nil {
		return errMailUnavailable
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return errMailUnavailable
	}
	tlsConfig := &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}
	if m.port == "465" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return errMailUnavailable
	}
	defer client.Close()
	if m.port != "465" {
		if err := client.StartTLS(tlsConfig); err != nil {
			return errMailUnavailable
		}
	}
	if m.username != "" {
		if err := client.Auth(smtp.PlainAuth("", m.username, m.password, m.host)); err != nil {
			return errMailUnavailable
		}
	}
	if err := client.Mail(m.from); err != nil {
		return errMailUnavailable
	}
	if err := client.Rcpt(recipient.Address); err != nil {
		return errMailUnavailable
	}
	writer, err := client.Data()
	if err != nil {
		return errMailUnavailable
	}
	subject := "Driving License - email verification"
	if purpose == resetPassword {
		subject = "Driving License - password reset"
	}
	_, err = fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\nMo ung dung va nhap ma sau (het han sau 30 phut):\r\n\r\n%s\r\n", m.from, recipient.Address, subject, code)
	if err != nil {
		return errMailUnavailable
	}
	if err := writer.Close(); err != nil {
		return errMailUnavailable
	}
	return nil
}
