package notification

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

type Email struct{ ID, To, Subject, Body string }

type EmailProvider interface {
	Send(context.Context, Email) error
}

type EmailConfig struct {
	Provider, From                          string
	SMTPAddress, SMTPUsername, SMTPPassword string
	SMTPStartTLS                            bool
	ResendKey, ResendURL                    string
}

func NewProvider(config EmailConfig, log *slog.Logger) (EmailProvider, error) {
	if config.Provider == "console" {
		return consoleEmail{log}, nil
	}
	if !validEmail(config.From) {
		return nil, errors.New("NOTIFICATION_EMAIL_FROM must contain one email address")
	}
	switch config.Provider {
	case "smtp":
		host, _, err := net.SplitHostPort(config.SMTPAddress)
		if err != nil || host == "" || (config.SMTPUsername == "") != (config.SMTPPassword == "") ||
			(config.SMTPUsername != "" && !config.SMTPStartTLS) {
			return nil, errors.New("invalid SMTP notification configuration")
		}
		return smtpEmail{config, host}, nil
	case "resend":
		endpoint, err := url.Parse(config.ResendURL)
		if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || config.ResendKey == "" {
			return nil, errors.New("invalid Resend notification configuration")
		}
		return resendEmail{config, &http.Client{
			Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}, nil
	default:
		return nil, errors.New("NOTIFICATION_EMAIL_PROVIDER must be console, smtp, or resend")
	}
}

type consoleEmail struct{ log *slog.Logger }

func (provider consoleEmail) Send(_ context.Context, email Email) error {
	provider.log.Info("email notification accepted by console provider", "notification_id", email.ID, "subject", email.Subject)
	return nil
}

type smtpEmail struct {
	config EmailConfig
	host   string
}

func (provider smtpEmail) Send(ctx context.Context, message Email) error {
	if !validEmail(message.To) {
		return errors.New("invalid notification recipient")
	}
	dialer := net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", provider.config.SMTPAddress)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(8 * time.Second)
	if stop, ok := ctx.Deadline(); ok && stop.Before(deadline) {
		deadline = stop
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, provider.host)
	if err != nil {
		return err
	}
	defer client.Close()
	if provider.config.SMTPStartTLS {
		if err := client.StartTLS(&tls.Config{ServerName: provider.host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if provider.config.SMTPUsername != "" {
		if err := client.Auth(smtp.PlainAuth("", provider.config.SMTPUsername, provider.config.SMTPPassword, provider.host)); err != nil {
			return err
		}
	}
	if err = client.Mail(provider.config.From); err != nil {
		return err
	}
	if err = client.Rcpt(message.To); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	_, domain, _ := strings.Cut(provider.config.From, "@")
	header := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMessage-ID: <%s@%s>\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n",
		provider.config.From, message.To, mime.QEncoding.Encode("UTF-8", singleLine(message.Subject)), message.ID, domain, time.Now().Format(time.RFC1123Z))
	var buffer bytes.Buffer
	buffer.WriteString(header)
	buffer.WriteString(strings.ReplaceAll(strings.ReplaceAll(message.Body, "\r\n", "\n"), "\n", "\r\n"))
	_, writeErr := writer.Write(buffer.Bytes())
	if err = errors.Join(writeErr, writer.Close()); err != nil {
		return err
	}
	_ = client.Quit()
	return nil
}

type resendEmail struct {
	config EmailConfig
	client *http.Client
}

func (provider resendEmail) Send(ctx context.Context, message Email) error {
	if !validEmail(message.To) {
		return errors.New("invalid notification recipient")
	}
	body, err := json.Marshal(map[string]any{"from": provider.config.From, "to": []string{message.To}, "subject": singleLine(message.Subject), "text": message.Body})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.config.ResendURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+provider.config.ResendKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "jobpilot/"+message.ID)
	response, err := provider.client.Do(request)
	if err != nil {
		return errors.New("notification provider connection failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("notification provider HTTP %d", response.StatusCode)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
	return nil
}

func singleLine(value string) string { return strings.Join(strings.Fields(value), " ") }

func validEmail(value string) bool {
	email, err := mail.ParseAddress(value)
	return err == nil && email.Address == value && email.Name == "" && !strings.ContainsAny(value, "\r\n")
}
